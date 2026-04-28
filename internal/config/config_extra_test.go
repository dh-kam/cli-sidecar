package config

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestSaveAndLoadRoundTrip(t *testing.T) {
	original := &Config{
		Host:                  "0.0.0.0",
		Port:                  9999,
		AuthToken:             "test-token-123",
		MaxRequestBytes:       32 << 20,
		MaxPromptBytes:        256 << 10,
		MaxConcurrentRuns:     8,
		SessionTTLSeconds:     7200,
		MaxHookEvents:         500,
		ToolSelectionStrategy: "round-robin",
		ModelServiceMap: map[string]string{
			"claude": "claude",
			"gpt":    "codex",
		},
		Tools: []ToolConfig{
			{
				Name:           "test-tool",
				Service:        "test",
				Type:           ToolTypeGeneric,
				Command:        "echo",
				Args:           []string{"-n"},
				Env:            map[string]string{"FOO": "bar"},
				Enabled:        true,
				MaxOutputBytes: 1 << 20,
			},
		},
	}

	path := filepath.Join(t.TempDir(), "config.json")
	if err := Save(path, original); err != nil {
		t.Fatalf("Save returned error: %v", err)
	}

	loaded, err := Load(path)
	if err != nil {
		t.Fatalf("Load returned error: %v", err)
	}

	if loaded.Host != original.Host {
		t.Errorf("Host = %q, want %q", loaded.Host, original.Host)
	}
	if loaded.Port != original.Port {
		t.Errorf("Port = %d, want %d", loaded.Port, original.Port)
	}
	if loaded.AuthToken != original.AuthToken {
		t.Errorf("AuthToken = %q, want %q", loaded.AuthToken, original.AuthToken)
	}
	if loaded.MaxRequestBytes != original.MaxRequestBytes {
		t.Errorf("MaxRequestBytes = %d, want %d", loaded.MaxRequestBytes, original.MaxRequestBytes)
	}
	if loaded.MaxPromptBytes != original.MaxPromptBytes {
		t.Errorf("MaxPromptBytes = %d, want %d", loaded.MaxPromptBytes, original.MaxPromptBytes)
	}
	if loaded.MaxConcurrentRuns != original.MaxConcurrentRuns {
		t.Errorf("MaxConcurrentRuns = %d, want %d", loaded.MaxConcurrentRuns, original.MaxConcurrentRuns)
	}
	if loaded.SessionTTLSeconds != original.SessionTTLSeconds {
		t.Errorf("SessionTTLSeconds = %d, want %d", loaded.SessionTTLSeconds, original.SessionTTLSeconds)
	}
	if loaded.MaxHookEvents != original.MaxHookEvents {
		t.Errorf("MaxHookEvents = %d, want %d", loaded.MaxHookEvents, original.MaxHookEvents)
	}
	if loaded.ToolSelectionStrategy != original.ToolSelectionStrategy {
		t.Errorf("ToolSelectionStrategy = %q, want %q", loaded.ToolSelectionStrategy, original.ToolSelectionStrategy)
	}
	if len(loaded.Tools) != len(original.Tools) {
		t.Fatalf("Tools count = %d, want %d", len(loaded.Tools), len(original.Tools))
	}
	if loaded.Tools[0].Name != original.Tools[0].Name {
		t.Errorf("Tool[0].Name = %q, want %q", loaded.Tools[0].Name, original.Tools[0].Name)
	}
	if loaded.Tools[0].Command != original.Tools[0].Command {
		t.Errorf("Tool[0].Command = %q, want %q", loaded.Tools[0].Command, original.Tools[0].Command)
	}
}

func TestLoadNonExistentFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "does_not_exist.json")
	cfg, err := Load(path)
	if err != nil {
		t.Fatalf("Load non-existent file returned error: %v", err)
	}

	def := DefaultConfig()
	if cfg.Port != def.Port {
		t.Errorf("Port = %d, want default %d", cfg.Port, def.Port)
	}
	if cfg.Host != def.Host {
		t.Errorf("Host = %q, want default %q", cfg.Host, def.Host)
	}
	if len(cfg.Tools) != len(def.Tools) {
		t.Errorf("Tools count = %d, want default %d", len(cfg.Tools), len(def.Tools))
	}
}

func TestLoadInvalidJSON(t *testing.T) {
	path := filepath.Join(t.TempDir(), "bad.json")
	if err := os.WriteFile(path, []byte(`{invalid json`), 0600); err != nil {
		t.Fatalf("write file: %v", err)
	}

	_, err := Load(path)
	if err == nil {
		t.Fatal("expected error for invalid JSON config")
	}
}

func TestDefaultConfigValues(t *testing.T) {
	cfg := DefaultConfig()

	if cfg.Port != 8830 {
		t.Errorf("DefaultConfig Port = %d, want 8830", cfg.Port)
	}
	if cfg.Host != "127.0.0.1" {
		t.Errorf("DefaultConfig Host = %q, want %q", cfg.Host, "127.0.0.1")
	}
	if len(cfg.Tools) == 0 {
		t.Error("DefaultConfig has no tools")
	}
	if cfg.MaxRequestBytes != DefaultMaxRequestBytes {
		t.Errorf("DefaultConfig MaxRequestBytes = %d, want %d", cfg.MaxRequestBytes, DefaultMaxRequestBytes)
	}
	if cfg.MaxConcurrentRuns != DefaultMaxConcurrentRuns {
		t.Errorf("DefaultConfig MaxConcurrentRuns = %d, want %d", cfg.MaxConcurrentRuns, DefaultMaxConcurrentRuns)
	}
	if cfg.ToolSelectionStrategy != "first" {
		t.Errorf("DefaultConfig ToolSelectionStrategy = %q, want %q", cfg.ToolSelectionStrategy, "first")
	}
}

func TestConfigModelServiceMapRoundTrip(t *testing.T) {
	original := &Config{
		Host: "127.0.0.1",
		Port: 8830,
		ModelServiceMap: map[string]string{
			"claude":    "claude",
			"anthropic": "claude",
			"gpt":       "codex",
			"o3":        "codex",
			"gemini":    "gemini",
		},
		Tools: []ToolConfig{
			{Name: "test", Command: "echo", Enabled: true, MaxOutputBytes: 1024},
		},
		MaxRequestBytes:   DefaultMaxRequestBytes,
		MaxPromptBytes:    DefaultMaxPromptBytes,
		MaxConcurrentRuns: DefaultMaxConcurrentRuns,
		SessionTTLSeconds: DefaultSessionTTLSeconds,
		MaxHookEvents:     DefaultMaxHookEvents,
	}

	path := filepath.Join(t.TempDir(), "msm.json")
	if err := Save(path, original); err != nil {
		t.Fatalf("Save returned error: %v", err)
	}

	loaded, err := Load(path)
	if err != nil {
		t.Fatalf("Load returned error: %v", err)
	}

	if len(loaded.ModelServiceMap) != len(original.ModelServiceMap) {
		t.Fatalf("ModelServiceMap length = %d, want %d", len(loaded.ModelServiceMap), len(original.ModelServiceMap))
	}
	for k, v := range original.ModelServiceMap {
		if loaded.ModelServiceMap[k] != v {
			t.Errorf("ModelServiceMap[%q] = %q, want %q", k, loaded.ModelServiceMap[k], v)
		}
	}
}

func TestApplyDefaultsFillsZeroValues(t *testing.T) {
	cfg := &Config{
		Tools: []ToolConfig{
			{Name: "bare", Command: "echo"},
		},
	}

	applyDefaults(cfg)

	if cfg.MaxRequestBytes != DefaultMaxRequestBytes {
		t.Errorf("MaxRequestBytes = %d, want %d", cfg.MaxRequestBytes, DefaultMaxRequestBytes)
	}
	if cfg.MaxPromptBytes != DefaultMaxPromptBytes {
		t.Errorf("MaxPromptBytes = %d, want %d", cfg.MaxPromptBytes, DefaultMaxPromptBytes)
	}
	if cfg.MaxConcurrentRuns != DefaultMaxConcurrentRuns {
		t.Errorf("MaxConcurrentRuns = %d, want %d", cfg.MaxConcurrentRuns, DefaultMaxConcurrentRuns)
	}
	if cfg.SessionTTLSeconds != DefaultSessionTTLSeconds {
		t.Errorf("SessionTTLSeconds = %d, want %d", cfg.SessionTTLSeconds, DefaultSessionTTLSeconds)
	}
	if cfg.MaxHookEvents != DefaultMaxHookEvents {
		t.Errorf("MaxHookEvents = %d, want %d", cfg.MaxHookEvents, DefaultMaxHookEvents)
	}
	if cfg.ToolSelectionStrategy != "first" {
		t.Errorf("ToolSelectionStrategy = %q, want %q", cfg.ToolSelectionStrategy, "first")
	}

	tool := cfg.Tools[0]
	if tool.MaxOutputBytes != DefaultMaxOutputBytes {
		t.Errorf("tool MaxOutputBytes = %d, want %d", tool.MaxOutputBytes, DefaultMaxOutputBytes)
	}
	if tool.Type != ToolTypeGeneric {
		t.Errorf("tool Type = %q, want %q", tool.Type, ToolTypeGeneric)
	}
	if tool.CaptureLines != DefaultCaptureLines {
		t.Errorf("tool CaptureLines = %d, want %d", tool.CaptureLines, DefaultCaptureLines)
	}
	if tool.SettleMS != DefaultSettleMS {
		t.Errorf("tool SettleMS = %d, want %d", tool.SettleMS, DefaultSettleMS)
	}
	if tool.RequestTimeoutSeconds != DefaultRequestTimeout {
		t.Errorf("tool RequestTimeoutSeconds = %d, want %d", tool.RequestTimeoutSeconds, DefaultRequestTimeout)
	}
	if tool.StartupTimeoutSeconds != DefaultStartupTimeout {
		t.Errorf("tool StartupTimeoutSeconds = %d, want %d", tool.StartupTimeoutSeconds, DefaultStartupTimeout)
	}
	if tool.PtyRows != DefaultPtyRows {
		t.Errorf("tool PtyRows = %d, want %d", tool.PtyRows, DefaultPtyRows)
	}
	if tool.PtyCols != DefaultPtyCols {
		t.Errorf("tool PtyCols = %d, want %d", tool.PtyCols, DefaultPtyCols)
	}
	if tool.Submit != DefaultSubmit {
		t.Errorf("tool Submit = %q, want %q", tool.Submit, DefaultSubmit)
	}
	if tool.CancelSequence != DefaultCancelSequence {
		t.Errorf("tool CancelSequence = %q, want %q", tool.CancelSequence, DefaultCancelSequence)
	}
}

func TestApplyDefaultsDoesNotOverrideSetValues(t *testing.T) {
	cfg := &Config{
		MaxRequestBytes:   999,
		MaxPromptBytes:    888,
		MaxConcurrentRuns: 7,
		SessionTTLSeconds: 600,
		MaxHookEvents:     50,
		ToolSelectionStrategy: "random",
		Tools: []ToolConfig{
			{
				Name:                  "custom",
				Command:               "echo",
				MaxOutputBytes:        4096,
				CaptureLines:          100,
				SettleMS:              200,
				RequestTimeoutSeconds: 30,
				StartupTimeoutSeconds: 5,
				PtyRows:               24,
				PtyCols:               80,
				Submit:                "\n",
				CancelSequence:        "\x1b",
			},
		},
	}

	applyDefaults(cfg)

	if cfg.MaxRequestBytes != 999 {
		t.Errorf("MaxRequestBytes overridden: got %d, want 999", cfg.MaxRequestBytes)
	}
	if cfg.MaxPromptBytes != 888 {
		t.Errorf("MaxPromptBytes overridden: got %d, want 888", cfg.MaxPromptBytes)
	}
	if cfg.MaxConcurrentRuns != 7 {
		t.Errorf("MaxConcurrentRuns overridden: got %d, want 7", cfg.MaxConcurrentRuns)
	}
	if cfg.SessionTTLSeconds != 600 {
		t.Errorf("SessionTTLSeconds overridden: got %d, want 600", cfg.SessionTTLSeconds)
	}
	if cfg.MaxHookEvents != 50 {
		t.Errorf("MaxHookEvents overridden: got %d, want 50", cfg.MaxHookEvents)
	}
	if cfg.ToolSelectionStrategy != "random" {
		t.Errorf("ToolSelectionStrategy overridden: got %q, want %q", cfg.ToolSelectionStrategy, "random")
	}

	tool := cfg.Tools[0]
	if tool.MaxOutputBytes != 4096 {
		t.Errorf("tool MaxOutputBytes overridden: got %d, want 4096", tool.MaxOutputBytes)
	}
	if tool.CaptureLines != 100 {
		t.Errorf("tool CaptureLines overridden: got %d, want 100", tool.CaptureLines)
	}
	if tool.SettleMS != 200 {
		t.Errorf("tool SettleMS overridden: got %d, want 200", tool.SettleMS)
	}
	if tool.RequestTimeoutSeconds != 30 {
		t.Errorf("tool RequestTimeoutSeconds overridden: got %d, want 30", tool.RequestTimeoutSeconds)
	}
	if tool.StartupTimeoutSeconds != 5 {
		t.Errorf("tool StartupTimeoutSeconds overridden: got %d, want 5", tool.StartupTimeoutSeconds)
	}
	if tool.PtyRows != 24 {
		t.Errorf("tool PtyRows overridden: got %d, want 24", tool.PtyRows)
	}
	if tool.PtyCols != 80 {
		t.Errorf("tool PtyCols overridden: got %d, want 80", tool.PtyCols)
	}
	if tool.Submit != "\n" {
		t.Errorf("tool Submit overridden: got %q, want %q", tool.Submit, "\n")
	}
	if tool.CancelSequence != "\x1b" {
		t.Errorf("tool CancelSequence overridden: got %q, want %q", tool.CancelSequence, "\x1b")
	}
}

func TestInferService(t *testing.T) {
	tests := []struct {
		name string
		want string
	}{
		{"claude", "claude"},
		{"claude-code", "claude"},
		{"my-claude-tool", "claude"},
		{"anthropic-model", "claude"},
		{"Anthropic-Claude", "claude"},
		{"codex", "codex"},
		{"codex-cli", "codex"},
		{"chatgpt", "codex"},
		{"openai-gpt", "codex"},
		{"gemini", "gemini"},
		{"gemini-pro", "gemini"},
		{"my-gemini", "gemini"},
		{"custom-tool", "custom-tool"},
		{"unknown", "unknown"},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := inferService(tc.name)
			if got != tc.want {
				t.Errorf("inferService(%q) = %q, want %q", tc.name, got, tc.want)
			}
		})
	}
}

func TestInferServiceAppliedByLoad(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	cfg := &Config{
		Host: "127.0.0.1",
		Port: 8830,
		Tools: []ToolConfig{
			{Name: "claude-custom", Command: "echo", Enabled: true},
			{Name: "codex-exec", Command: "echo", Enabled: true},
			{Name: "gemini-flash", Command: "echo", Enabled: true},
			{Name: "mysterious", Command: "echo", Enabled: true},
		},
	}

	data, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		t.Fatalf("MarshalIndent: %v", err)
	}
	if err := os.WriteFile(path, data, 0600); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}

	loaded, err := Load(path)
	if err != nil {
		t.Fatalf("Load returned error: %v", err)
	}

	expectedServices := map[string]string{
		"claude-custom": "claude",
		"codex-exec":    "codex",
		"gemini-flash":  "gemini",
		"mysterious":    "mysterious",
	}
	for _, tool := range loaded.Tools {
		want := expectedServices[tool.Name]
		if tool.Service != want {
			t.Errorf("tool %q Service = %q, want %q", tool.Name, tool.Service, want)
		}
	}
}

func TestSaveCreatesParentDirectories(t *testing.T) {
	path := filepath.Join(t.TempDir(), "deep", "nested", "dir", "config.json")
	if err := Save(path, DefaultConfig()); err != nil {
		t.Fatalf("Save with nested dirs returned error: %v", err)
	}
	if _, err := os.Stat(path); os.IsNotExist(err) {
		t.Fatal("config file was not created at nested path")
	}
}

func TestDefaultConfigPath(t *testing.T) {
	path := DefaultConfigPath()
	if path == "" {
		t.Fatal("DefaultConfigPath returned empty string")
	}
	// It should end with config.json
	if filepath.Base(path) != "config.json" {
		t.Errorf("DefaultConfigPath base = %q, want config.json", filepath.Base(path))
	}
}

func TestLoadWithExplicitHostPort(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	content := `{"host":"0.0.0.0","port":1234,"tools":[{"name":"t","command":"echo"}]}`
	if err := os.WriteFile(path, []byte(content), 0600); err != nil {
		t.Fatalf("write: %v", err)
	}

	cfg, err := Load(path)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.Host != "0.0.0.0" {
		t.Errorf("Host = %q, want %q", cfg.Host, "0.0.0.0")
	}
	if cfg.Port != 1234 {
		t.Errorf("Port = %d, want 1234", cfg.Port)
	}
}
