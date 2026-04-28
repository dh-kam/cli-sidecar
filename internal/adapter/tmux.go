package adapter

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"os/exec"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/Bhattisahb121/cli-sidecar/internal/ansi"
	"github.com/Bhattisahb121/cli-sidecar/internal/config"
)

var ansiPattern = regexp.MustCompile(`\x1b\[[0-?]*[ -/]*[@-~]`)
var oscPattern = regexp.MustCompile(`\x1b\][^\a]*(?:\a|\x1b\\)`)
var sidecarDonePattern = regexp.MustCompile(`<<CLI_SIDECAR_DONE:[^>]+>>`)

// TmuxAdapter sends prompts to an existing tmux pane and captures its screen.
type TmuxAdapter struct {
	cfg    config.ToolConfig
	target string
	mu     sync.Mutex
}

func NewTmuxAdapter(cfg config.ToolConfig) *TmuxAdapter {
	target := cfg.TmuxTarget
	if target == "" {
		target = cfg.Name
	}
	return &TmuxAdapter{cfg: cfg, target: target}
}

func (a *TmuxAdapter) Name() string {
	return a.cfg.Name
}

func (a *TmuxAdapter) Available() bool {
	if _, err := exec.LookPath("tmux"); err != nil {
		return false
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	return a.tmux(ctx, "has-session", "-t", a.target) == nil
}

func (a *TmuxAdapter) Execute(ctx context.Context, prompt string) (*Response, error) {
	ch, err := a.run(ctx, prompt)
	if err != nil {
		return nil, err
	}

	var output strings.Builder
	for chunk := range ch {
		if chunk.Text != "" {
			output.WriteString(chunk.Text)
		}
		if chunk.Error != "" {
			return &Response{Output: output.String(), Error: chunk.Error}, nil
		}
	}
	return &Response{Output: strings.TrimSpace(output.String())}, nil
}

func (a *TmuxAdapter) Stream(ctx context.Context, prompt string) (<-chan StreamChunk, error) {
	return a.run(ctx, prompt)
}

func (a *TmuxAdapter) run(ctx context.Context, prompt string) (<-chan StreamChunk, error) {
	if !a.tryLock() {
		return nil, errors.New("tmux target is busy")
	}

	ctx, cancel := a.withTimeout(ctx)
	ch := make(chan StreamChunk, 16)

	go func() {
		defer a.mu.Unlock()
		defer cancel()
		defer close(ch)

		if err := a.tmux(ctx, "has-session", "-t", a.target); err != nil {
			sendChunk(ctx, ch, StreamChunk{Error: "tmux target missing: " + err.Error(), Done: true})
			return
		}

		baseline, err := a.capture(ctx)
		if err != nil {
			sendChunk(ctx, ch, StreamChunk{Error: "tmux capture failed: " + err.Error(), Done: true})
			return
		}

		nonce := randomNonce()
		doneMarker := "<<CLI_SIDECAR_DONE:" + nonce + ">>"
		if err := a.sendPrompt(ctx, prompt, doneMarker); err != nil {
			sendChunk(ctx, ch, StreamChunk{Error: "tmux send failed: " + err.Error(), Done: true})
			return
		}

		out, err := a.waitForOutput(ctx, baseline, prompt, doneMarker)
		if err != nil {
			_ = a.tmux(context.Background(), "send-keys", "-t", a.target, "C-c")
			sendChunk(ctx, ch, StreamChunk{Error: err.Error(), Done: true})
			return
		}
		if out != "" {
			sendChunk(ctx, ch, StreamChunk{Text: out})
		}
		sendChunk(ctx, ch, StreamChunk{Done: true})
	}()

	return ch, nil
}

func (a *TmuxAdapter) tryLock() bool {
	return a.mu.TryLock()
}

func (a *TmuxAdapter) withTimeout(ctx context.Context) (context.Context, context.CancelFunc) {
	seconds := a.cfg.RequestTimeoutSeconds
	if seconds <= 0 {
		seconds = config.DefaultRequestTimeout
	}
	return context.WithTimeout(ctx, time.Duration(seconds)*time.Second)
}

func (a *TmuxAdapter) sendPrompt(ctx context.Context, prompt, doneMarker string) error {
	text := prompt + "\n\nWhen the answer is complete, print exactly: " + doneMarker
	if err := a.tmuxWithInput(ctx, text, "load-buffer", "-b", doneMarker, "-"); err != nil {
		return err
	}
	if err := a.tmux(ctx, "paste-buffer", "-d", "-b", doneMarker, "-t", a.target); err != nil {
		return err
	}
	time.Sleep(100 * time.Millisecond)
	return a.tmux(ctx, "send-keys", "-t", a.target, "C-m")
}

func (a *TmuxAdapter) waitForOutput(ctx context.Context, baseline, prompt, doneMarker string) (string, error) {
	settle := time.Duration(a.cfg.SettleMS) * time.Millisecond
	if settle <= 0 {
		settle = time.Duration(config.DefaultSettleMS) * time.Millisecond
	}

	ticker := time.NewTicker(150 * time.Millisecond)
	defer ticker.Stop()

	var last string
	var lastChange time.Time
	for {
		select {
		case <-ctx.Done():
			return "", fmt.Errorf("tmux request cancelled: %w", ctx.Err())
		case <-ticker.C:
			current, err := a.capture(ctx)
			if err != nil {
				return "", fmt.Errorf("tmux capture failed: %w", err)
			}
			delta := extractDelta(baseline, current)
			if delta == "" && markerCompleted(current, doneMarker) {
				delta = current
			}
			clean := cleanTmuxOutput(delta, prompt, doneMarker)
			if a.cfg.MaxOutputBytes > 0 && int64(len(clean)) > a.cfg.MaxOutputBytes {
				return clean[:int(a.cfg.MaxOutputBytes)], errOutputTooLarge
			}
			if markerCompleted(current, doneMarker) {
				clean = cleanTmuxOutput(current, prompt, doneMarker)
				if a.cfg.MaxOutputBytes > 0 && int64(len(clean)) > a.cfg.MaxOutputBytes {
					return clean[:int(a.cfg.MaxOutputBytes)], errOutputTooLarge
				}
				return clean, nil
			}
			if clean != last {
				last = clean
				lastChange = time.Now()
				continue
			}
			if clean != "" && looksIdle(current) && !lastChange.IsZero() && time.Since(lastChange) >= settle {
				return clean, nil
			}
		}
	}
}

func (a *TmuxAdapter) capture(ctx context.Context) (string, error) {
	mode := ansi.OutputMode(a.cfg.OutputMode)
	args := []string{"capture-pane", "-p"}
	if mode == ansi.ModeANSI || mode == ansi.ModeMarkdown {
		args = append(args, "-e")
	}
	args = append(args, "-J", "-t", a.target, "-S", fmt.Sprintf("-%d", captureLines(a.cfg.CaptureLines)))

	var stdout, stderr bytes.Buffer
	cmd := exec.CommandContext(ctx, "tmux", args...)
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return "", fmt.Errorf("%w: %s", err, strings.TrimSpace(stderr.String()))
	}
	out := stdout.String()
	switch mode {
	case ansi.ModeANSI:
		// preserve raw ANSI
	case ansi.ModeMarkdown:
		out = ansi.ConvertString(out)
	default:
		out = ansi.Strip(out)
	}
	return normalizeTerminalText(out), nil
}

func (a *TmuxAdapter) tmux(ctx context.Context, args ...string) error {
	return a.tmuxWithInput(ctx, "", args...)
}

func (a *TmuxAdapter) tmuxWithInput(ctx context.Context, input string, args ...string) error {
	var stderr bytes.Buffer
	cmd := exec.CommandContext(ctx, "tmux", args...)
	cmd.Stderr = &stderr
	if input != "" {
		cmd.Stdin = strings.NewReader(input)
	}
	if err := cmd.Run(); err != nil {
		msg := strings.TrimSpace(stderr.String())
		if msg == "" {
			msg = err.Error()
		}
		return errors.New(msg)
	}
	return nil
}

func captureLines(lines int) int {
	if lines <= 0 {
		return config.DefaultCaptureLines
	}
	return lines
}

func randomNonce() string {
	var b [8]byte
	if _, err := rand.Read(b[:]); err != nil {
		return fmt.Sprintf("%d", time.Now().UnixNano())
	}
	return hex.EncodeToString(b[:])
}

func extractDelta(before, after string) string {
	if after == before {
		return ""
	}
	if strings.HasPrefix(after, before) {
		return strings.TrimPrefix(after, before)
	}

	beforeLines := strings.Split(before, "\n")
	afterLines := strings.Split(after, "\n")
	for anchor := min(8, len(beforeLines)); anchor >= 1; anchor-- {
		suffix := strings.Join(beforeLines[len(beforeLines)-anchor:], "\n")
		for i := 0; i+anchor <= len(afterLines); i++ {
			if strings.Join(afterLines[i:i+anchor], "\n") == suffix {
				return strings.Join(afterLines[i+anchor:], "\n")
			}
		}
	}
	return after
}

func cleanTmuxOutput(text, prompt, doneMarker string) string {
	lines := strings.Split(text, "\n")
	for markerLine, line := range lines {
		if !strings.Contains(line, doneMarker) {
			continue
		}
		if strings.Contains(line, "When the answer is complete") {
			continue
		}
		for promptLine := markerLine - 1; promptLine >= 0; promptLine-- {
			if strings.Contains(lines[promptLine], "When the answer is complete, print exactly:") {
				block := strings.Join(lines[promptLine+1:markerLine], "\n")
				block = strings.ReplaceAll(block, doneMarker, "")
				block = sidecarDonePattern.ReplaceAllString(block, "")
				return cleanCapturedBlock(block)
			}
		}
	}

	text = strings.ReplaceAll(text, doneMarker, "")
	text = sidecarDonePattern.ReplaceAllString(text, "")
	lines = strings.Split(text, "\n")
	kept := make([]string, 0, len(lines))
	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" {
			kept = append(kept, line)
			continue
		}
		if strings.Contains(trimmed, "When the answer is complete, print exactly:") {
			continue
		}
		if prompt != "" && strings.Contains(trimmed, prompt) {
			continue
		}
		if strings.HasPrefix(trimmed, ">") && strings.Contains(trimmed, "When the answer is complete") {
			continue
		}
		if isTerminalChromeLine(trimmed) || isInteractiveChromeLine(trimmed) {
			continue
		}
		kept = append(kept, line)
	}
	return strings.TrimSpace(strings.Join(kept, "\n"))
}

func cleanCapturedBlock(text string) string {
	lines := strings.Split(text, "\n")
	kept := make([]string, 0, len(lines))
	for _, line := range lines {
		if isTerminalChromeLine(strings.TrimSpace(line)) || isInteractiveChromeLine(strings.TrimSpace(line)) {
			continue
		}
		kept = append(kept, line)
	}
	return strings.TrimSpace(strings.Join(kept, "\n"))
}

func isTerminalChromeLine(line string) bool {
	if line == "" {
		return false
	}
	for _, r := range line {
		if !strings.ContainsRune("▀▄─━═╭╮╰╯╔╗╚╝│║┌┐└┘├┤┬┴┼ ", r) {
			return false
		}
	}
	return true
}

func isInteractiveChromeLine(line string) bool {
	if line == "" {
		return false
	}
	chromeParts := []string{
		"Thinking...",
		"esc to cancel",
		"? for shortcuts",
		"Shift+Tab to accept edits",
		"Type your message",
		"GEMINI.md file",
		"workspace (/directory)",
		" no sandbox ",
		" Auto (Gemini ",
		"CLI_SIDECAR",
		"<<CLI_SIDEC",
	}
	for _, part := range chromeParts {
		if strings.Contains(line, part) {
			return true
		}
	}
	return strings.HasPrefix(line, "/workspace")
}

func looksIdle(text string) bool {
	lower := strings.ToLower(text)
	if strings.Contains(lower, "thinking") || strings.Contains(lower, "esc to cancel") {
		return false
	}
	return strings.Contains(text, "Type your message") || strings.Contains(text, "? for shortcuts")
}

func markerCompleted(text, marker string) bool {
	for _, line := range strings.Split(text, "\n") {
		if !strings.Contains(line, marker) {
			continue
		}
		trimmed := strings.TrimSpace(line)
		if strings.Contains(trimmed, "When the answer is complete") {
			continue
		}
		if strings.HasPrefix(trimmed, ">") {
			continue
		}
		return true
	}
	return false
}

func stripANSI(s string) string {
	s = strings.ReplaceAll(s, "\r\n", "\n")
	s = oscPattern.ReplaceAllString(s, "")
	return ansiPattern.ReplaceAllString(s, "")
}

func normalizeTerminalText(s string) string {
	s = strings.ReplaceAll(s, "\r\n", "\n")
	s = strings.ReplaceAll(s, "\r", "")
	return s
}

func min(a, b int) int {
	if a < b {
		return a
	}
	return b
}
