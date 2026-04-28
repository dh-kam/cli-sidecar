package adapter

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Bhattisahb121/cli-sidecar/internal/config"
)

func TestTmuxAdapterExecuteUsesExistingSession(t *testing.T) {
	dir := t.TempDir()
	logPath := filepath.Join(dir, "tmux.log")
	statePath := filepath.Join(dir, "state")
	writeFakeTmux(t, dir, logPath, statePath, "ready")
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("FAKE_TMUX_LOG", logPath)
	t.Setenv("FAKE_TMUX_STATE", statePath)

	a := NewTmuxAdapter(config.ToolConfig{
		Name:                  "gemini-tmux",
		Type:                  config.ToolTypeTmux,
		TmuxTarget:            "llm-gemini",
		CaptureLines:          80,
		SettleMS:              10,
		RequestTimeoutSeconds: 3,
		MaxOutputBytes:        4096,
	})

	resp, err := a.Execute(context.Background(), "Reply exactly: HELLO_TMUX")
	if err != nil {
		t.Fatalf("Execute returned error: %v", err)
	}
	if resp.Error != "" {
		t.Logf("tmux log:\n%s", readFile(t, logPath))
		t.Logf("state: %q", readFile(t, statePath))
		t.Fatalf("unexpected response error: %s", resp.Error)
	}
	if !strings.Contains(resp.Output, "HELLO_TMUX_RESPONSE") {
		t.Fatalf("unexpected output: %q", resp.Output)
	}
	if strings.Contains(resp.Output, "CLI_SIDECAR_DONE") {
		t.Fatalf("sentinel leaked into output: %q", resp.Output)
	}

	log := readFile(t, logPath)
	for _, want := range []string{
		"has-session -t llm-gemini",
		"capture-pane -p -J -t llm-gemini -S -80",
		"load-buffer -b",
		"paste-buffer -d -b",
		"send-keys -t llm-gemini C-m",
	} {
		if !strings.Contains(log, want) {
			t.Fatalf("tmux log missing %q:\n%s", want, log)
		}
	}
}

func TestTmuxAdapterCaptureANSI(t *testing.T) {
	dir := t.TempDir()
	logPath := filepath.Join(dir, "tmux.log")
	statePath := filepath.Join(dir, "state")
	writeFakeTmux(t, dir, logPath, statePath, "ready")
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("FAKE_TMUX_LOG", logPath)
	t.Setenv("FAKE_TMUX_STATE", statePath)

	a := NewTmuxAdapter(config.ToolConfig{
		Name:                  "gemini-tmux",
		Type:                  config.ToolTypeTmux,
		TmuxTarget:            "llm-gemini",
		CaptureANSI:           true,
			OutputMode:            "ansi",
		CaptureLines:          40,
		SettleMS:              10,
		RequestTimeoutSeconds: 3,
		MaxOutputBytes:        4096,
	})

	if _, err := a.Execute(context.Background(), "Reply exactly: ANSI_TMUX"); err != nil {
		t.Fatalf("Execute returned error: %v", err)
	}
	log := readFile(t, logPath)
	if !strings.Contains(log, "capture-pane -p -e -J -t llm-gemini -S -40") {
		t.Fatalf("ANSI capture was not requested:\n%s", log)
	}
}

func TestTmuxAdapterRejectsConcurrentUse(t *testing.T) {
	dir := t.TempDir()
	logPath := filepath.Join(dir, "tmux.log")
	statePath := filepath.Join(dir, "state")
	writeFakeTmux(t, dir, logPath, statePath, "slow")
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("FAKE_TMUX_LOG", logPath)
	t.Setenv("FAKE_TMUX_STATE", statePath)

	a := NewTmuxAdapter(config.ToolConfig{
		Name:                  "gemini-tmux",
		Type:                  config.ToolTypeTmux,
		TmuxTarget:            "llm-gemini",
		CaptureLines:          80,
		SettleMS:              50,
		RequestTimeoutSeconds: 2,
		MaxOutputBytes:        4096,
	})

	started := make(chan struct{})
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		close(started)
		_, _ = a.Execute(context.Background(), "first")
	}()
	<-started
	time.Sleep(20 * time.Millisecond)

	_, err := a.Execute(context.Background(), "second")
	if err == nil || !strings.Contains(err.Error(), "tmux target is busy") {
		t.Fatalf("expected busy error, got %v", err)
	}
	wg.Wait()
}

func TestTmuxAdapterCancelSendsCtrlC(t *testing.T) {
	dir := t.TempDir()
	logPath := filepath.Join(dir, "tmux.log")
	statePath := filepath.Join(dir, "state")
	writeFakeTmux(t, dir, logPath, statePath, "never")
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("FAKE_TMUX_LOG", logPath)
	t.Setenv("FAKE_TMUX_STATE", statePath)

	a := NewTmuxAdapter(config.ToolConfig{
		Name:                  "gemini-tmux",
		Type:                  config.ToolTypeTmux,
		TmuxTarget:            "llm-gemini",
		CaptureLines:          80,
		SettleMS:              10,
		RequestTimeoutSeconds: 3,
		MaxOutputBytes:        4096,
	})

	ctx, cancel := context.WithTimeout(context.Background(), 250*time.Millisecond)
	defer cancel()
	resp, err := a.Execute(ctx, "cancel me")
	if err != nil {
		t.Fatalf("Execute returned transport error: %v", err)
	}
	if resp.Error == "" || !strings.Contains(resp.Error, "cancelled") {
		t.Fatalf("expected cancelled response error, got %+v", resp)
	}
	if !strings.Contains(readFile(t, logPath), "send-keys -t llm-gemini C-c") {
		t.Fatalf("Ctrl-C was not sent:\n%s", readFile(t, logPath))
	}
}

func TestTmuxAdapterTimeoutReleasesLock(t *testing.T) {
	dir := t.TempDir()
	logPath := filepath.Join(dir, "tmux.log")
	statePath := filepath.Join(dir, "state")
	writeFakeTmux(t, dir, logPath, statePath, "never")
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("FAKE_TMUX_LOG", logPath)
	t.Setenv("FAKE_TMUX_STATE", statePath)

	a := NewTmuxAdapter(config.ToolConfig{
		Name:                  "gemini-tmux",
		Type:                  config.ToolTypeTmux,
		TmuxTarget:            "llm-gemini",
		CaptureLines:          80,
		SettleMS:              10,
		RequestTimeoutSeconds: 1,
		MaxOutputBytes:        4096,
	})

	resp, err := a.Execute(context.Background(), "timeout")
	if err != nil {
		t.Fatalf("Execute returned transport error: %v", err)
	}
	if resp.Error == "" {
		t.Fatalf("expected timeout error, got %+v", resp)
	}

	if err := os.WriteFile(statePath, []byte("ready"), 0600); err != nil {
		t.Fatalf("reset fake tmux state: %v", err)
	}
	resp, err = a.Execute(context.Background(), "Reply exactly: HELLO_TMUX")
	if err != nil {
		t.Fatalf("second Execute returned transport error: %v", err)
	}
	if resp.Error != "" || !strings.Contains(resp.Output, "HELLO_TMUX_RESPONSE") {
		t.Fatalf("lock was not released after timeout, got %+v", resp)
	}
}

func TestStripANSI(t *testing.T) {
	got := stripANSI("\x1b[31mred\x1b[0m\r\nplain")
	if got != "red\nplain" {
		t.Fatalf("stripANSI = %q", got)
	}
}

func TestLooksIdleRejectsThinkingScreen(t *testing.T) {
	screen := "⠋ Thinking... (esc to cancel, 0s)\n>   Type your message or @path/to/file"
	if looksIdle(screen) {
		t.Fatal("thinking screen was treated as idle")
	}
}

func TestMarkerCompletedIgnoresPromptEcho(t *testing.T) {
	marker := "<<CLI_SIDECAR_DONE:abc>>"
	if markerCompleted("> When the answer is complete, print exactly: "+marker, marker) {
		t.Fatal("prompt echo marker was treated as completion")
	}
	if !markerCompleted("✦ ok\n  "+marker, marker) {
		t.Fatal("answer marker was not treated as completion")
	}
}

func TestCleanTmuxOutputUsesCurrentMarker(t *testing.T) {
	oldMarker := "<<CLI_SIDECAR_DONE:old>>"
	newMarker := "<<CLI_SIDECAR_DONE:new>>"
	screen := strings.Join([]string{
		"> Reply exactly: OLD",
		"  When the answer is complete, print exactly: " + oldMarker,
		"✦ OLD",
		"  " + oldMarker,
		"> Reply exactly: NEW",
		"  When the answer is complete, print exactly: " + newMarker,
		"✦ NEW",
		"  " + newMarker,
	}, "\n")

	got := cleanTmuxOutput(screen, "Reply exactly: NEW", newMarker)
	if !strings.Contains(got, "NEW") || strings.Contains(got, "OLD") || strings.Contains(got, "CLI_SIDECAR_DONE") {
		t.Fatalf("cleanTmuxOutput selected wrong block: %q", got)
	}
}

func TestCleanTmuxOutputRemovesTerminalChrome(t *testing.T) {
	marker := "<<CLI_SIDECAR_DONE:new>>"
	screen := strings.Join([]string{
		"> Reply exactly: NEW",
		"  When the answer is complete, print exactly: " + marker,
		"▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄",
		"✦ NEW",
		"  " + marker,
	}, "\n")

	got := cleanTmuxOutput(screen, "Reply exactly: NEW", marker)
	if got != "✦ NEW" {
		t.Fatalf("cleanTmuxOutput = %q", got)
	}
}

func TestCleanTmuxOutputRemovesInteractiveChrome(t *testing.T) {
	marker := "<<CLI_SIDECAR_DONE:new>>"
	screen := strings.Join([]string{
		"> Reply exactly: NEW",
		"  When the answer is complete, print exactly: " + marker,
		"⠋ Thinking... (esc to cancel, 0s) ? for shortcuts",
		"Shift+Tab to accept edits 1 GEMINI.md file",
		">   Type your message or @path/to/file",
		"workspace (/directory) branch sandbox /model quota",
		"/workspace no sandbox Auto (Gemini 3) 1% used",
		"✦ NEW",
		"  <<CLI_SIDEC",
		"  " + marker,
	}, "\n")

	got := cleanTmuxOutput(screen, "Reply exactly: NEW", marker)
	if got != "✦ NEW" {
		t.Fatalf("cleanTmuxOutput = %q", got)
	}
}

func writeFakeTmux(t *testing.T, dir, logPath, statePath, mode string) {
	t.Helper()

	script := `#!/bin/sh
set -eu
printf '%s\n' "$*" >> "$FAKE_TMUX_LOG"
cmd="$1"
shift || true
case "$cmd" in
  has-session)
    exit 0
    ;;
  capture-pane)
    state="$(cat "$FAKE_TMUX_STATE" 2>/dev/null || true)"
    marker="$(cat "$FAKE_TMUX_STATE.marker" 2>/dev/null || printf '<<CLI_SIDECAR_DONE:fake>>')"
    if [ "$state" = "ready" ]; then
      printf 'Gemini ready\n> Type your message\n'
    elif [ "$state" = "sent" ]; then
      printf 'Gemini ready\n> Reply exactly: HELLO_TMUX\nHELLO_TMUX_RESPONSE\n%s\n> Type your message\n' "$marker"
    elif [ "$state" = "slow" ]; then
      sleep 1
      printf 'slow response\n<<CLI_SIDECAR_DONE:fake>>\n'
    elif [ "$state" = "never" ]; then
      printf 'still running\n'
    else
      printf 'Gemini ready\n'
    fi
    ;;
  load-buffer)
    if [ "${1:-}" = "-b" ]; then
      printf '%s' "${2:-}" > "$FAKE_TMUX_STATE.marker"
    fi
    cat >/dev/null
    ;;
  paste-buffer)
    current="$(cat "$FAKE_TMUX_STATE" 2>/dev/null || true)"
    if [ "$current" != "never" ]; then
      printf 'sent' > "$FAKE_TMUX_STATE"
    fi
    ;;
  send-keys)
    if [ "${3:-}" = "C-c" ] || [ "${2:-}" = "C-c" ]; then
      printf 'ready' > "$FAKE_TMUX_STATE"
    fi
    ;;
  *)
    printf 'unexpected tmux command: %s\n' "$cmd" >&2
    exit 2
    ;;
esac
`
	if err := os.WriteFile(filepath.Join(dir, "tmux"), []byte(script), 0700); err != nil {
		t.Fatalf("write fake tmux: %v", err)
	}
	if err := os.WriteFile(logPath, nil, 0600); err != nil {
		t.Fatalf("write fake log: %v", err)
	}
	if err := os.WriteFile(statePath, []byte(mode), 0600); err != nil {
		t.Fatalf("write fake state: %v", err)
	}
}

func readFile(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	return string(data)
}
