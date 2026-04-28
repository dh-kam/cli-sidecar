package adapter

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Bhattisahb121/cli-sidecar/internal/config"
)

func TestPTYAdapterExecuteMarkerSuccess(t *testing.T) {
	script := writeFakePTYCLI(t)
	a := NewPTYAdapter(config.ToolConfig{
		Name:                  "fake-pty",
		Type:                  config.ToolTypePty,
		Command:               "sh",
		Args:                  []string{script, "marker"},
		Enabled:               true,
		MaxOutputBytes:        4096,
		RequestTimeoutSeconds: 3,
		PtyRows:               24,
		PtyCols:               100,
		Submit:                "\n",
		CancelSequence:        "\x03",
	})

	resp, err := a.Execute(context.Background(), "Reply exactly: HELLO_PTY")
	if err != nil {
		t.Fatalf("Execute returned transport error: %v", err)
	}
	if resp.Error != "" {
		t.Fatalf("unexpected response error: %+v", resp)
	}
	if !strings.Contains(resp.Output, "HELLO_PTY_RESPONSE") {
		t.Fatalf("unexpected output: %q", resp.Output)
	}
	if strings.Contains(resp.Output, "CLI_SIDECAR_DONE") || strings.Contains(resp.Output, "When the answer is complete") {
		t.Fatalf("protocol text leaked into output: %q", resp.Output)
	}
}

func TestPTYAdapterCaptureANSI(t *testing.T) {
	script := writeFakePTYCLI(t)
	a := NewPTYAdapter(config.ToolConfig{
		Name:                  "fake-pty",
		Type:                  config.ToolTypePty,
		Command:               "sh",
		Args:                  []string{script, "ansi"},
		Enabled:               true,
		CaptureANSI:           true,
			OutputMode:            "ansi",
		MaxOutputBytes:        4096,
		RequestTimeoutSeconds: 3,
		Submit:                "\n",
		CancelSequence:        "\x03",
	})

	resp, err := a.Execute(context.Background(), "Reply exactly: ANSI_PTY")
	if err != nil {
		t.Fatalf("Execute returned transport error: %v", err)
	}
	if !strings.Contains(resp.Output, "\x1b[31mANSI_PTY_RESPONSE\x1b[0m") {
		t.Fatalf("ANSI output was not preserved: %q", resp.Output)
	}

	a.cfg.OutputMode = ""
	resp, err = a.Execute(context.Background(), "Reply exactly: ANSI_PTY")
	if err != nil {
		t.Fatalf("Execute returned transport error: %v", err)
	}
	if strings.Contains(resp.Output, "\x1b[31m") || !strings.Contains(resp.Output, "ANSI_PTY_RESPONSE") {
		t.Fatalf("ANSI output was not stripped correctly: %q", resp.Output)
	}
}

func TestPTYAdapterStreamSuccess(t *testing.T) {
	script := writeFakePTYCLI(t)
	a := NewPTYAdapter(config.ToolConfig{
		Name:                  "fake-pty",
		Type:                  config.ToolTypePty,
		Command:               "sh",
		Args:                  []string{script, "marker"},
		Enabled:               true,
		MaxOutputBytes:        4096,
		RequestTimeoutSeconds: 3,
		Submit:                "\n",
		CancelSequence:        "\x03",
	})

	ch, err := a.Stream(context.Background(), "Reply exactly: STREAM_PTY")
	if err != nil {
		t.Fatalf("Stream returned error: %v", err)
	}

	var got []StreamChunk
	for chunk := range ch {
		got = append(got, chunk)
	}
	if len(got) < 2 || !got[len(got)-1].Done {
		t.Fatalf("stream did not finish cleanly: %+v", got)
	}
	if !strings.Contains(got[0].Text, "STREAM_PTY_RESPONSE") {
		t.Fatalf("unexpected stream output: %+v", got)
	}
}

func TestPTYAdapterCancelTerminatesProcess(t *testing.T) {
	script := writeFakePTYCLI(t)
	a := NewPTYAdapter(config.ToolConfig{
		Name:                  "fake-pty",
		Type:                  config.ToolTypePty,
		Command:               "sh",
		Args:                  []string{script, "never"},
		Enabled:               true,
		MaxOutputBytes:        4096,
		RequestTimeoutSeconds: 3,
		Submit:                "\n",
		CancelSequence:        "\x03",
	})

	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()

	resp, err := a.Execute(ctx, "never finish")
	if err != nil {
		t.Fatalf("Execute returned transport error: %v", err)
	}
	if resp.Error == "" || !strings.Contains(resp.Error, "cancelled") {
		t.Fatalf("expected cancel error, got %+v", resp)
	}
}

func TestPTYAdapterOutputLimit(t *testing.T) {
	script := writeFakePTYCLI(t)
	a := NewPTYAdapter(config.ToolConfig{
		Name:                  "fake-pty",
		Type:                  config.ToolTypePty,
		Command:               "sh",
		Args:                  []string{script, "large"},
		Enabled:               true,
		MaxOutputBytes:        20,
		RequestTimeoutSeconds: 3,
		Submit:                "\n",
		CancelSequence:        "\x03",
	})

	resp, err := a.Execute(context.Background(), "large")
	if err != nil {
		t.Fatalf("Execute returned transport error: %v", err)
	}
	if resp.Error != errOutputTooLarge.Error() {
		t.Fatalf("expected output limit error, got %+v", resp)
	}
}

func TestPTYAdapterNonZeroExitWithoutMarkerIsError(t *testing.T) {
	script := writeFakePTYCLI(t)
	a := NewPTYAdapter(config.ToolConfig{
		Name:                  "fake-pty",
		Type:                  config.ToolTypePty,
		Command:               "sh",
		Args:                  []string{script, "exit2"},
		Enabled:               true,
		MaxOutputBytes:        4096,
		RequestTimeoutSeconds: 3,
		Submit:                "\n",
		CancelSequence:        "\x03",
	})

	resp, err := a.Execute(context.Background(), "Reply exactly: FAIL_PTY")
	if err != nil {
		t.Fatalf("Execute returned transport error: %v", err)
	}
	if resp.Error == "" {
		t.Fatalf("expected non-zero exit error, got %+v", resp)
	}
	if !strings.Contains(resp.Output, "fatal before marker") {
		t.Fatalf("partial output was not preserved: %+v", resp)
	}
}

func TestPTYAdapterStartupTimeoutReturnsPartialOutput(t *testing.T) {
	script := writeFakePTYCLI(t)
	a := NewPTYAdapter(config.ToolConfig{
		Name:                  "fake-pty",
		Type:                  config.ToolTypePty,
		Command:               "sh",
		Args:                  []string{script, "startup-slow"},
		Enabled:               true,
		MaxOutputBytes:        4096,
		RequestTimeoutSeconds: 1,
		StartupTimeoutSeconds: 1,
		Submit:                "\n",
		CancelSequence:        "\x03",
	})

	resp, err := a.Execute(context.Background(), "Reply exactly: NEVER")
	if err != nil {
		t.Fatalf("Execute returned transport error: %v", err)
	}
	if resp.Error == "" || !strings.Contains(resp.Error, "cancelled") {
		t.Fatalf("expected timeout error, got %+v", resp)
	}
	if !strings.Contains(resp.Output, "booting slowly") {
		t.Fatalf("startup partial output was not preserved: %+v", resp)
	}
}

func writeFakePTYCLI(t *testing.T) string {
	t.Helper()

	path := filepath.Join(t.TempDir(), "fake-pty.sh")
	body := `#!/bin/sh
mode="$1"
if [ "$mode" = "startup-slow" ]; then
  printf 'booting slowly\r\n'
  sleep 5
  exit 0
fi
printf '> Type your message\r\n'
prompt=''
marker=''
while IFS= read -r line; do
  printf '%s\r\n' "$line"
  case "$line" in
    *Reply*)
      prompt="$line"
      ;;
    *CLI_SIDECAR_DONE*)
      marker="$(printf '%s' "$line" | sed 's/.*\(<<CLI_SIDECAR_DONE:[^>]*>>\).*/\1/')"
      break
      ;;
  esac
done
case "$mode" in
  marker)
    printf 'thinking\r\n'
    printf '%s_RESPONSE\r\n' "$(printf '%s' "$prompt" | sed 's/.*: //')"
    printf '%s\r\n' "$marker"
    ;;
  ansi)
    printf '\033[31m%s_RESPONSE\033[0m\r\n' "$(printf '%s' "$prompt" | sed 's/.*: //')"
    printf '%s\r\n' "$marker"
    ;;
  never)
    trap '' INT
    while true; do sleep 1; done
    ;;
  large)
    i=0
    while [ "$i" -lt 200 ]; do
      printf '1234567890\r\n'
      i=$((i + 1))
    done
    ;;
  exit2)
    printf 'fatal before marker\r\n'
    exit 2
    ;;
  *)
    printf 'unknown mode\r\n'
    exit 2
    ;;
esac
`
	if err := os.WriteFile(path, []byte(body), 0700); err != nil {
		t.Fatalf("write fake PTY CLI: %v", err)
	}
	return path
}
