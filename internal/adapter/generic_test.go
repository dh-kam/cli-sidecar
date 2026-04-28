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

func TestGenericAdapterExecuteSuccess(t *testing.T) {
	script := writeFakeCLI(t)
	a := NewGenericAdapter(config.ToolConfig{
		Name:    "fake",
		Command: script,
		Args:    []string{"success"},
		Enabled: true,
	})

	resp, err := a.Execute(context.Background(), "prompt")
	if err != nil {
		t.Fatalf("Execute returned error: %v", err)
	}
	if resp.Error != "" {
		t.Fatalf("unexpected response error: %s", resp.Error)
	}
	if resp.Output != "ok:prompt" {
		t.Fatalf("unexpected output: %q", resp.Output)
	}
}

func TestGenericAdapterExecuteFailureIncludesStderr(t *testing.T) {
	script := writeFakeCLI(t)
	a := NewGenericAdapter(config.ToolConfig{
		Name:    "fake",
		Command: script,
		Args:    []string{"fail"},
		Enabled: true,
	})

	resp, err := a.Execute(context.Background(), "prompt")
	if err != nil {
		t.Fatalf("Execute returned transport error: %v", err)
	}
	if resp.Output != "partial\n" {
		t.Fatalf("unexpected stdout: %q", resp.Output)
	}
	if !strings.Contains(resp.Error, "problem") {
		t.Fatalf("stderr was not included in error: %q", resp.Error)
	}
}

func TestGenericAdapterStreamSuccess(t *testing.T) {
	script := writeFakeCLI(t)
	a := NewGenericAdapter(config.ToolConfig{
		Name:    "fake",
		Command: script,
		Args:    []string{"stream"},
		Enabled: true,
	})

	ch, err := a.Stream(context.Background(), "prompt")
	if err != nil {
		t.Fatalf("Stream returned error: %v", err)
	}

	var got []StreamChunk
	for chunk := range ch {
		got = append(got, chunk)
	}

	if len(got) != 3 {
		t.Fatalf("expected 3 chunks, got %d: %+v", len(got), got)
	}
	if got[0].Text != "one\n" || got[1].Text != "two\n" || !got[2].Done {
		t.Fatalf("unexpected chunks: %+v", got)
	}
}

func TestGenericAdapterStreamCancellation(t *testing.T) {
	script := writeFakeCLI(t)
	a := NewGenericAdapter(config.ToolConfig{
		Name:    "fake",
		Command: script,
		Args:    []string{"sleep"},
		Enabled: true,
	})

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()

	ch, err := a.Stream(ctx, "prompt")
	if err != nil {
		t.Fatalf("Stream returned error: %v", err)
	}

	var last StreamChunk
	for chunk := range ch {
		last = chunk
	}
	if !last.Done {
		t.Fatalf("expected final Done chunk, got %+v", last)
	}
	if last.Error == "" {
		t.Fatalf("expected cancellation error, got %+v", last)
	}
}

func TestGenericAdapterExecuteOutputLimit(t *testing.T) {
	script := writeFakeCLI(t)
	a := NewGenericAdapter(config.ToolConfig{
		Name:           "fake",
		Command:        script,
		Args:           []string{"large"},
		Enabled:        true,
		MaxOutputBytes: 4,
	})

	resp, err := a.Execute(context.Background(), "prompt")
	if err != nil {
		t.Fatalf("Execute returned transport error: %v", err)
	}
	if resp.Error != errOutputTooLarge.Error() {
		t.Fatalf("expected output limit error, got %+v", resp)
	}
	if len(resp.Output) > 4 {
		t.Fatalf("output was not capped: %q", resp.Output)
	}
}

func TestGenericAdapterStreamOutputLimit(t *testing.T) {
	script := writeFakeCLI(t)
	a := NewGenericAdapter(config.ToolConfig{
		Name:           "fake",
		Command:        script,
		Args:           []string{"large-stream"},
		Enabled:        true,
		MaxOutputBytes: 6,
	})

	ch, err := a.Stream(context.Background(), "prompt")
	if err != nil {
		t.Fatalf("Stream returned error: %v", err)
	}

	var last StreamChunk
	for chunk := range ch {
		last = chunk
	}
	if !last.Done || last.Error != errOutputTooLarge.Error() {
		t.Fatalf("expected output limit error chunk, got %+v", last)
	}
}

func writeFakeCLI(t *testing.T) string {
	t.Helper()

	path := filepath.Join(t.TempDir(), "fake-cli.sh")
	body := `#!/bin/sh
case "$1" in
  success)
    printf 'ok:%s\n' "$2"
    ;;
  fail)
    printf 'partial\n'
    printf 'problem\n' >&2
    exit 7
    ;;
  stream)
    printf 'one\n'
    printf 'two\n'
    ;;
  sleep)
    sleep 5
    ;;
  large)
    printf '123456789\n'
    ;;
  large-stream)
    printf '12345\n'
    printf '67890\n'
    ;;
  *)
    printf 'unknown mode\n' >&2
    exit 2
    ;;
esac
`
	if err := os.WriteFile(path, []byte(body), 0700); err != nil {
		t.Fatalf("write fake CLI: %v", err)
	}
	return path
}
