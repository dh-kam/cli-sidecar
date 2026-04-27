package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLoadAppliesDefaults(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	if err := os.WriteFile(path, []byte(`{
		"tools": [
			{"name": "fake", "command": "fake", "enabled": true}
		]
	}`), 0600); err != nil {
		t.Fatalf("write config: %v", err)
	}

	cfg, err := Load(path)
	if err != nil {
		t.Fatalf("Load returned error: %v", err)
	}
	if cfg.Host != "127.0.0.1" || cfg.Port != 8830 {
		t.Fatalf("host/port defaults not applied: %+v", cfg)
	}
	if cfg.MaxRequestBytes != DefaultMaxRequestBytes {
		t.Fatalf("MaxRequestBytes default = %d", cfg.MaxRequestBytes)
	}
	if cfg.MaxPromptBytes != DefaultMaxPromptBytes {
		t.Fatalf("MaxPromptBytes default = %d", cfg.MaxPromptBytes)
	}
	if cfg.MaxConcurrentRuns != DefaultMaxConcurrentRuns {
		t.Fatalf("MaxConcurrentRuns default = %d", cfg.MaxConcurrentRuns)
	}
	if cfg.SessionTTLSeconds != DefaultSessionTTLSeconds {
		t.Fatalf("SessionTTLSeconds default = %d", cfg.SessionTTLSeconds)
	}
	if cfg.MaxHookEvents != DefaultMaxHookEvents {
		t.Fatalf("MaxHookEvents default = %d", cfg.MaxHookEvents)
	}
	if cfg.Tools[0].MaxOutputBytes != DefaultMaxOutputBytes {
		t.Fatalf("tool MaxOutputBytes default = %d", cfg.Tools[0].MaxOutputBytes)
	}
	if cfg.Tools[0].Type != ToolTypeGeneric {
		t.Fatalf("tool Type default = %q", cfg.Tools[0].Type)
	}
	if cfg.Tools[0].CaptureLines != DefaultCaptureLines {
		t.Fatalf("tool CaptureLines default = %d", cfg.Tools[0].CaptureLines)
	}
	if cfg.Tools[0].SettleMS != DefaultSettleMS {
		t.Fatalf("tool SettleMS default = %d", cfg.Tools[0].SettleMS)
	}
	if cfg.Tools[0].RequestTimeoutSeconds != DefaultRequestTimeout {
		t.Fatalf("tool RequestTimeoutSeconds default = %d", cfg.Tools[0].RequestTimeoutSeconds)
	}
	if cfg.Tools[0].StartupTimeoutSeconds != DefaultStartupTimeout {
		t.Fatalf("tool StartupTimeoutSeconds default = %d", cfg.Tools[0].StartupTimeoutSeconds)
	}
	if cfg.Tools[0].PtyRows != DefaultPtyRows {
		t.Fatalf("tool PtyRows default = %d", cfg.Tools[0].PtyRows)
	}
	if cfg.Tools[0].PtyCols != DefaultPtyCols {
		t.Fatalf("tool PtyCols default = %d", cfg.Tools[0].PtyCols)
	}
	if cfg.Tools[0].Submit != DefaultSubmit {
		t.Fatalf("tool Submit default = %q", cfg.Tools[0].Submit)
	}
	if cfg.Tools[0].CancelSequence != DefaultCancelSequence {
		t.Fatalf("tool CancelSequence default = %q", cfg.Tools[0].CancelSequence)
	}
}

func TestLoadInvalidConfigReturnsError(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	if err := os.WriteFile(path, []byte(`{`), 0600); err != nil {
		t.Fatalf("write config: %v", err)
	}

	if _, err := Load(path); err == nil {
		t.Fatal("expected invalid config error")
	}
}

func TestSaveCreatesPrivateConfigFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "nested", "config.json")
	if err := Save(path, DefaultConfig()); err != nil {
		t.Fatalf("Save returned error: %v", err)
	}

	info, err := os.Stat(path)
	if err != nil {
		t.Fatalf("stat saved config: %v", err)
	}
	if got := info.Mode().Perm(); got != 0600 {
		t.Fatalf("config permissions = %v, want 0600", got)
	}

	loaded, err := Load(path)
	if err != nil {
		t.Fatalf("Load saved config: %v", err)
	}
	if loaded.Port != 8830 || len(loaded.Tools) == 0 {
		t.Fatalf("unexpected loaded config: %+v", loaded)
	}
}
