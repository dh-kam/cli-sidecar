package adapter

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
	"time"

	"github.com/Bhattisahb121/cli-sidecar/internal/ansi"
	"github.com/Bhattisahb121/cli-sidecar/internal/config"
	"github.com/creack/pty"
)

// PTYAdapter runs an interactive CLI in a process-owned pseudo-terminal.
type PTYAdapter struct {
	cfg config.ToolConfig
}

func NewPTYAdapter(cfg config.ToolConfig) *PTYAdapter {
	return &PTYAdapter{cfg: cfg}
}

func (a *PTYAdapter) Name() string {
	return a.cfg.Name
}

func (a *PTYAdapter) Available() bool {
	_, err := exec.LookPath(a.cfg.Command)
	return err == nil
}

func (a *PTYAdapter) Execute(ctx context.Context, prompt string) (*Response, error) {
	ch, err := a.Stream(ctx, prompt)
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

func (a *PTYAdapter) Stream(ctx context.Context, prompt string) (<-chan StreamChunk, error) {
	ctx, cancel := a.withTimeout(ctx)
	cmd := a.buildCmd(ctx)

	ptmx, err := pty.StartWithSize(cmd, &pty.Winsize{
		Rows: ptySize(a.cfg.PtyRows, config.DefaultPtyRows),
		Cols: ptySize(a.cfg.PtyCols, config.DefaultPtyCols),
	})
	if err != nil {
		cancel()
		return nil, fmt.Errorf("failed to start pty command: %w", err)
	}

	ch := make(chan StreamChunk, 16)
	go a.run(ctx, cancel, cmd, ptmx, prompt, ch)
	return ch, nil
}

func (a *PTYAdapter) withTimeout(ctx context.Context) (context.Context, context.CancelFunc) {
	seconds := a.cfg.RequestTimeoutSeconds
	if seconds <= 0 {
		seconds = config.DefaultRequestTimeout
	}
	return context.WithTimeout(ctx, time.Duration(seconds)*time.Second)
}

func (a *PTYAdapter) buildCmd(ctx context.Context) *exec.Cmd {
	cmd := exec.CommandContext(ctx, a.cfg.Command, a.cfg.Args...)
	cmd.Env = os.Environ()
	for k, v := range a.cfg.Env {
		cmd.Env = append(cmd.Env, fmt.Sprintf("%s=%s", k, v))
	}
	return cmd
}

func (a *PTYAdapter) run(ctx context.Context, cancel context.CancelFunc, cmd *exec.Cmd, ptmx *os.File, prompt string, ch chan<- StreamChunk) {
	defer close(ch)
	defer cancel()

	waitDone := make(chan error, 1)
	go func() {
		waitDone <- cmd.Wait()
	}()

	readCh := make(chan ptyRead, 16)
	go readPTY(ptmx, readCh)

	var raw bytes.Buffer
	var outputBytes int64
	if err := a.waitForPTYReady(ctx, readCh, &raw, &outputBytes); err != nil {
		a.cancelPTY(cmd, ptmx)
		clean := cleanPTYOutput(raw.String(), prompt, "", ansi.OutputMode(a.cfg.OutputMode))
		if clean != "" {
			sendChunk(context.Background(), ch, StreamChunk{Text: clean})
		}
		sendChunk(context.Background(), ch, StreamChunk{Error: err.Error(), Done: true})
		<-waitDone
		return
	}

	nonce := randomNonce()
	doneMarker := "<<CLI_SIDECAR_DONE:" + nonce + ">>"
	if err := a.sendPrompt(ptmx, prompt, doneMarker); err != nil {
		_ = ptmx.Close()
		killProcessGroup(cmd)
		sendChunk(ctx, ch, StreamChunk{Error: "pty write failed: " + err.Error(), Done: true})
		<-waitDone
		return
	}

	for {
		select {
		case <-ctx.Done():
			a.cancelPTY(cmd, ptmx)
			clean := cleanPTYOutput(raw.String(), prompt, doneMarker, ansi.OutputMode(a.cfg.OutputMode))
			if clean != "" {
				sendChunk(context.Background(), ch, StreamChunk{Text: clean})
			}
			sendChunk(context.Background(), ch, StreamChunk{Error: "pty request cancelled: " + ctx.Err().Error(), Done: true})
			<-waitDone
			return
		case err := <-waitDone:
			_ = ptmx.Close()
			clean := cleanPTYOutput(raw.String(), prompt, doneMarker, ansi.OutputMode(a.cfg.OutputMode))
			if clean != "" {
				sendChunk(ctx, ch, StreamChunk{Text: clean})
			}
			if ctx.Err() != nil {
				sendChunk(context.Background(), ch, StreamChunk{Error: "pty request cancelled: " + ctx.Err().Error(), Done: true})
				return
			}
			if err != nil && !markerCompleted(raw.String(), doneMarker) {
				sendChunk(ctx, ch, StreamChunk{Error: err.Error(), Done: true})
				return
			}
			sendChunk(ctx, ch, StreamChunk{Done: true})
			return
		case read := <-readCh:
			if read.Err != nil {
				if errors.Is(read.Err, io.EOF) || strings.Contains(read.Err.Error(), "input/output error") {
					continue
				}
				a.cancelPTY(cmd, ptmx)
				sendChunk(ctx, ch, StreamChunk{Error: "pty read failed: " + read.Err.Error(), Done: true})
				<-waitDone
				return
			}
			if read.Text == "" {
				continue
			}
			raw.WriteString(read.Text)
			outputBytes += int64(len(read.Text))
			if a.cfg.MaxOutputBytes > 0 && outputBytes > a.cfg.MaxOutputBytes {
				a.cancelPTY(cmd, ptmx)
				clean := cleanPTYOutput(raw.String(), prompt, doneMarker, ansi.OutputMode(a.cfg.OutputMode))
				if clean != "" {
					sendChunk(ctx, ch, StreamChunk{Text: truncateString(clean, a.cfg.MaxOutputBytes)})
				}
				sendChunk(ctx, ch, StreamChunk{Error: errOutputTooLarge.Error(), Done: true})
				<-waitDone
				return
			}
			if markerCompleted(raw.String(), doneMarker) {
				a.cancelPTY(cmd, ptmx)
				clean := cleanPTYOutput(raw.String(), prompt, doneMarker, ansi.OutputMode(a.cfg.OutputMode))
				if clean != "" {
					sendChunk(ctx, ch, StreamChunk{Text: clean})
				}
				sendChunk(ctx, ch, StreamChunk{Done: true})
				<-waitDone
				return
			}
		}
	}
}

func (a *PTYAdapter) waitForPTYReady(ctx context.Context, readCh <-chan ptyRead, raw *bytes.Buffer, outputBytes *int64) error {
	seconds := a.cfg.StartupTimeoutSeconds
	if seconds <= 0 {
		seconds = config.DefaultStartupTimeout
	}
	timer := time.NewTimer(time.Duration(seconds) * time.Second)
	defer timer.Stop()

	for {
		if looksIdle(raw.String()) {
			return nil
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("pty request cancelled: %w", ctx.Err())
		case <-timer.C:
			return nil
		case read := <-readCh:
			if read.Err != nil {
				if errors.Is(read.Err, io.EOF) || strings.Contains(read.Err.Error(), "input/output error") {
					continue
				}
				return fmt.Errorf("pty read failed: %w", read.Err)
			}
			if read.Text == "" {
				continue
			}
			raw.WriteString(read.Text)
			*outputBytes += int64(len(read.Text))
			if a.cfg.MaxOutputBytes > 0 && *outputBytes > a.cfg.MaxOutputBytes {
				return errOutputTooLarge
			}
		}
	}
}

func (a *PTYAdapter) cancelPTY(cmd *exec.Cmd, ptmx *os.File) {
	cancelSeq := a.cfg.CancelSequence
	if cancelSeq == "" {
		cancelSeq = config.DefaultCancelSequence
	}
	_, _ = io.WriteString(ptmx, cancelSeq)
	time.Sleep(200 * time.Millisecond)
	killProcessGroup(cmd)
	_ = ptmx.Close()
}

func (a *PTYAdapter) sendPrompt(ptmx *os.File, prompt, doneMarker string) error {
	if _, err := io.WriteString(ptmx, a.buildInteractivePrompt(prompt, doneMarker)); err != nil {
		return err
	}
	time.Sleep(100 * time.Millisecond)
	submit := a.cfg.Submit
	if submit == "" {
		submit = config.DefaultSubmit
	}
	_, err := io.WriteString(ptmx, submit)
	return err
}

func (a *PTYAdapter) buildInteractivePrompt(prompt, doneMarker string) string {
	text := prompt + "\n\nWhen the answer is complete, print exactly: " + doneMarker
	if a.cfg.BracketedPaste {
		text = "\x1b[200~" + text + "\x1b[201~"
	}
	return text
}

func cleanPTYOutput(text, prompt, doneMarker string, mode ansi.OutputMode) string {
	text = normalizeTerminalText(text)
	switch mode {
	case ansi.ModeANSI:
		// preserve raw ANSI
	case ansi.ModeMarkdown:
		text = ansi.ConvertString(text)
	default:
		text = ansi.Strip(text)
	}
	return cleanTmuxOutput(text, prompt, doneMarker)
}

func readPTY(r io.Reader, ch chan<- ptyRead) {
	buf := make([]byte, 4096)
	for {
		n, err := r.Read(buf)
		if n > 0 {
			ch <- ptyRead{Text: string(buf[:n])}
		}
		if err != nil {
			ch <- ptyRead{Err: err}
			return
		}
	}
}

type ptyRead struct {
	Text string
	Err  error
}

func ptySize(value uint16, fallback uint16) uint16 {
	if value == 0 {
		return fallback
	}
	return value
}

func truncateString(s string, limit int64) string {
	if limit <= 0 || int64(len(s)) <= limit {
		return s
	}
	return s[:int(limit)]
}
