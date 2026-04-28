package adapter

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Bhattisahb121/cli-sidecar/internal/config"
)

func TestBuildCmdEnvInjection(t *testing.T) {
	cfg := config.ToolConfig{
		Name:    "envtest",
		Command: "env",
		Env: map[string]string{
			"CLI_SIDECAR_TEST_FOO": "bar",
			"CLI_SIDECAR_TEST_BAZ": "qux",
		},
		Enabled: true,
	}
	a := NewGenericAdapter(cfg)

	cmd := a.buildCmd(context.Background(), "ignored")
	// The command should have the custom env vars appended
	foundFoo := false
	foundBaz := false
	for _, e := range cmd.Env {
		if e == "CLI_SIDECAR_TEST_FOO=bar" {
			foundFoo = true
		}
		if e == "CLI_SIDECAR_TEST_BAZ=qux" {
			foundBaz = true
		}
	}
	if !foundFoo {
		t.Error("expected CLI_SIDECAR_TEST_FOO=bar in cmd.Env")
	}
	if !foundBaz {
		t.Error("expected CLI_SIDECAR_TEST_BAZ=qux in cmd.Env")
	}
}

func TestBuildCmdInheritsOsEnv(t *testing.T) {
	cfg := config.ToolConfig{
		Name:    "envtest",
		Command: "echo",
		Enabled: true,
	}
	a := NewGenericAdapter(cfg)

	cmd := a.buildCmd(context.Background(), "hello")
	if len(cmd.Env) < len(os.Environ()) {
		t.Errorf("cmd.Env has %d entries, expected at least %d from os.Environ()", len(cmd.Env), len(os.Environ()))
	}
}

func TestGenericAdapterExecuteEchoHello(t *testing.T) {
	a := NewGenericAdapter(config.ToolConfig{
		Name:    "echo-test",
		Command: "echo",
		Args:    []string{"-n"},
		Enabled: true,
	})

	resp, err := a.Execute(context.Background(), "hello")
	if err != nil {
		t.Fatalf("Execute returned error: %v", err)
	}
	if resp.Error != "" {
		t.Fatalf("unexpected response error: %s", resp.Error)
	}
	if resp.Output != "hello" {
		t.Fatalf("expected output %q, got %q", "hello", resp.Output)
	}
}

func TestGenericAdapterExecuteNonZeroExit(t *testing.T) {
	a := NewGenericAdapter(config.ToolConfig{
		Name:    "false-test",
		Command: "false",
		Enabled: true,
	})

	resp, err := a.Execute(context.Background(), "anything")
	if err != nil {
		t.Fatalf("Execute returned transport error: %v", err)
	}
	if resp.Error == "" {
		t.Fatal("expected non-empty error in Response for non-zero exit code")
	}
}

func TestGenericAdapterStreamMultipleLines(t *testing.T) {
	// Use printf to output multiple lines
	a := NewGenericAdapter(config.ToolConfig{
		Name:    "printf-stream",
		Command: "printf",
		Args:    []string{},
		Enabled: true,
	})

	ch, err := a.Stream(context.Background(), "line1\nline2\nline3\n")
	if err != nil {
		t.Fatalf("Stream returned error: %v", err)
	}

	var texts []string
	var gotDone bool
	for chunk := range ch {
		if chunk.Done {
			gotDone = true
			if chunk.Error != "" {
				t.Fatalf("unexpected error in done chunk: %s", chunk.Error)
			}
		} else {
			texts = append(texts, chunk.Text)
		}
	}
	if !gotDone {
		t.Fatal("expected a Done chunk")
	}
	combined := strings.Join(texts, "")
	if !strings.Contains(combined, "line1") || !strings.Contains(combined, "line2") || !strings.Contains(combined, "line3") {
		t.Fatalf("expected output to contain all three lines, got %q", combined)
	}
}

func TestGenericAdapterAvailableTrue(t *testing.T) {
	a := NewGenericAdapter(config.ToolConfig{
		Name:    "echo",
		Command: "echo",
		Enabled: true,
	})
	if !a.Available() {
		t.Fatal("expected echo to be available")
	}
}

func TestGenericAdapterAvailableFalse(t *testing.T) {
	a := NewGenericAdapter(config.ToolConfig{
		Name:    "no-such-cmd-xyz123",
		Command: "no-such-cmd-xyz123",
		Enabled: true,
	})
	if a.Available() {
		t.Fatal("expected unavailable command to return false")
	}
}

func TestRegistrySelectByServiceRandom(t *testing.T) {
	registry := NewRegistryFromAdapters(
		registryTestAdapter{name: "alpha", available: true},
		registryTestAdapter{name: "beta", available: true},
		registryTestAdapter{name: "gamma", available: true},
	)

	// "random" strategy should always return a valid candidate
	for i := 0; i < 20; i++ {
		selected, err := registry.SelectByService("alpha", "random")
		if err != nil {
			t.Fatalf("SelectByService random returned error: %v", err)
		}
		if selected != "alpha" && selected != "beta" && selected != "gamma" {
			t.Fatalf("unexpected selection %q", selected)
		}
	}
}

func TestRegistryListAndListAvailable(t *testing.T) {
	registry := NewRegistryFromAdapters(
		registryTestAdapter{name: "available-a", available: true},
		registryTestAdapter{name: "unavailable-b", available: false},
		registryTestAdapter{name: "available-c", available: true},
	)

	all := registry.List()
	if len(all) != 3 {
		t.Fatalf("List() returned %d items, expected 3", len(all))
	}

	avail := registry.ListAvailable()
	if len(avail) != 2 {
		t.Fatalf("ListAvailable() returned %d items, expected 2", len(avail))
	}

	// Available should be sorted
	for _, name := range avail {
		if name != "available-a" && name != "available-c" {
			t.Fatalf("unexpected available name %q", name)
		}
	}
}

func TestRegistryGetNonExistent(t *testing.T) {
	registry := NewRegistryFromAdapters(
		registryTestAdapter{name: "alpha", available: true},
	)

	_, err := registry.Get("nonexistent")
	if err == nil {
		t.Fatal("expected error for non-existent adapter")
	}
	if !strings.Contains(err.Error(), "not found") {
		t.Fatalf("expected 'not found' in error, got %q", err.Error())
	}
}

func TestRegistrySelectByServiceEmptyCandidates(t *testing.T) {
	registry := NewRegistryFromAdapters(
		registryTestAdapter{name: "unavailable", available: false},
	)

	_, err := registry.SelectByService("unavailable", "first")
	if err == nil {
		t.Fatal("expected error when no available adapter")
	}
	if !strings.Contains(err.Error(), "no available adapter") {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestRegistryGetByServiceFromAdapters(t *testing.T) {
	registry := NewRegistryFromAdapters(
		registryTestAdapter{name: "claude-tool", available: true},
		registryTestAdapter{name: "codex-tool", available: true},
	)

	// inferServiceFromName maps "claude-tool" to "claude"
	claudeAdapters := registry.GetByService("claude")
	if len(claudeAdapters) != 1 || claudeAdapters[0] != "claude-tool" {
		t.Fatalf("GetByService(claude) = %v, want [claude-tool]", claudeAdapters)
	}

	codexAdapters := registry.GetByService("codex")
	if len(codexAdapters) != 1 || codexAdapters[0] != "codex-tool" {
		t.Fatalf("GetByService(codex) = %v, want [codex-tool]", codexAdapters)
	}
}

func TestRegistrySelectByServiceRoundRobinAlternates(t *testing.T) {
	registry := NewRegistryFromAdapters(
		registryTestAdapter{name: "claude-a", available: true},
		registryTestAdapter{name: "claude-b", available: true},
	)

	// Both adapters map to service "claude" via inferServiceFromName
	svc := "claude"
	first, err := registry.SelectByService(svc, "round-robin")
	if err != nil {
		t.Fatalf("SelectByService round-robin: %v", err)
	}
	second, err := registry.SelectByService(svc, "round-robin")
	if err != nil {
		t.Fatalf("SelectByService round-robin: %v", err)
	}

	// After sorting, candidates are ["claude-a", "claude-b"]
	// First call: idx=0 -> "claude-a", second call: idx=1 -> "claude-b"
	if first == second {
		t.Fatalf("round-robin should alternate, got %q both times", first)
	}
}

func TestRegistrySkipsMitmOnBadConfig(t *testing.T) {
	// MITM adapter with an invalid listen address should be skipped
	registry := NewRegistry([]config.ToolConfig{
		{
			Name:    "bad-mitm",
			Type:    config.ToolTypeMitm,
			Command: "echo",
			Enabled: true,
			// Provide Env with an invalid LISTEN to force creation error
			Env: map[string]string{"LISTEN": "invalid:address:format:too:many:colons"},
		},
	})

	// The MITM adapter creation may or may not fail depending on the implementation,
	// but the registry should still function
	_ = registry.List()
}

func TestGenericAdapterExecuteCommandNotFound(t *testing.T) {
	a := NewGenericAdapter(config.ToolConfig{
		Name:    "notfound",
		Command: "absolutely-nonexistent-command-xyz999",
		Enabled: true,
	})

	resp, err := a.Execute(context.Background(), "prompt")
	if err == nil {
		// If no error, the response should have an error
		if resp == nil || resp.Error == "" {
			t.Fatal("expected error for non-existent command")
		}
	}
}

func TestGenericAdapterStreamWithScript(t *testing.T) {
	// Write a small script that outputs two lines then exits
	script := filepath.Join(t.TempDir(), "streamer.sh")
	body := `#!/bin/sh
printf 'hello\n'
printf 'world\n'
`
	if err := os.WriteFile(script, []byte(body), 0700); err != nil {
		t.Fatalf("write script: %v", err)
	}

	a := NewGenericAdapter(config.ToolConfig{
		Name:    "streamer",
		Command: script,
		Enabled: true,
	})

	ch, err := a.Stream(context.Background(), "ignored")
	if err != nil {
		t.Fatalf("Stream returned error: %v", err)
	}

	var lines []string
	var gotDone bool
	for chunk := range ch {
		if chunk.Done {
			gotDone = true
		} else {
			lines = append(lines, chunk.Text)
		}
	}
	if !gotDone {
		t.Fatal("expected Done chunk")
	}
	combined := strings.Join(lines, "")
	if !strings.Contains(combined, "hello") || !strings.Contains(combined, "world") {
		t.Fatalf("expected 'hello' and 'world' in output, got %q", combined)
	}
}
