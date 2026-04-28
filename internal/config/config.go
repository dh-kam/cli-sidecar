package config

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// ToolConfig holds settings for a single CLI tool.
type ToolConfig struct {
	Name                  string            `json:"name"`
	Service               string            `json:"service,omitempty"`
	Type                  string            `json:"type,omitempty"`
	Command               string            `json:"command"`
	Args                  []string          `json:"args"`
	Env                   map[string]string `json:"env,omitempty"`
	Enabled               bool              `json:"enabled"`
	MaxOutputBytes        int64             `json:"max_output_bytes,omitempty"`
	TmuxTarget            string            `json:"tmux_target,omitempty"`
	CaptureANSI           bool              `json:"capture_ansi,omitempty"`
	CaptureLines          int               `json:"capture_lines,omitempty"`
	SettleMS              int               `json:"settle_ms,omitempty"`
	RequestTimeoutSeconds int               `json:"request_timeout_seconds,omitempty"`
	StartupTimeoutSeconds int               `json:"startup_timeout_seconds,omitempty"`
	PtyRows               uint16            `json:"pty_rows,omitempty"`
	PtyCols               uint16            `json:"pty_cols,omitempty"`
	Submit                string            `json:"submit,omitempty"`
	CancelSequence        string            `json:"cancel_sequence,omitempty"`
	BracketedPaste        bool              `json:"bracketed_paste,omitempty"`
	OutputMode            string            `json:"output_mode,omitempty"`
}

// Config is the top-level configuration.
type Config struct {
	Host                  string            `json:"host"`
	Port                  int               `json:"port"`
	AuthToken             string            `json:"auth_token,omitempty"`
	MaxRequestBytes       int64             `json:"max_request_bytes"`
	MaxPromptBytes        int               `json:"max_prompt_bytes"`
	MaxConcurrentRuns     int               `json:"max_concurrent_runs"`
	SessionTTLSeconds     int               `json:"session_ttl_seconds"`
	MaxHookEvents         int               `json:"max_hook_events,omitempty"`
	ToolSelectionStrategy string            `json:"tool_selection_strategy,omitempty"`
	ModelServiceMap       map[string]string `json:"model_service_map,omitempty"`
	Tools                 []ToolConfig      `json:"tools"`
}

const (
	ToolTypeGeneric = "generic"
	ToolTypeTmux    = "tmux"
	ToolTypePty     = "pty"
	ToolTypeMitm    = "mitm"

	DefaultMaxRequestBytes   int64 = 16 << 20 // 16 MiB (supports image uploads)
	DefaultMaxPromptBytes          = 512 << 10 // 512 KiB
	DefaultMaxConcurrentRuns       = 4
	DefaultMaxOutputBytes    int64 = 10 << 20 // 10 MiB
	DefaultSessionTTLSeconds       = 3600     // 1 hour
	DefaultMaxHookEvents           = 1000
	DefaultCaptureLines            = 300
	DefaultSettleMS                = 800
	DefaultRequestTimeout          = 600
	DefaultStartupTimeout          = 30
	DefaultPtyRows                 = 40
	DefaultPtyCols                 = 120
	DefaultSubmit                  = "\r"
	DefaultCancelSequence          = "\x03"
)

func DefaultConfigPath() string {
	home, err := os.UserHomeDir()
	if err != nil {
		return "cli-sidecar.json"
	}
	return filepath.Join(home, ".config", "cli-sidecar", "config.json")
}

func DefaultConfig() *Config {
	return &Config{
		Host:                  "127.0.0.1",
		Port:                  8830,
		MaxRequestBytes:       DefaultMaxRequestBytes,
		MaxPromptBytes:        DefaultMaxPromptBytes,
		MaxConcurrentRuns:     DefaultMaxConcurrentRuns,
		SessionTTLSeconds:     DefaultSessionTTLSeconds,
		MaxHookEvents:         DefaultMaxHookEvents,
		ToolSelectionStrategy: "first",
		ModelServiceMap: map[string]string{
			"claude": "claude", "anthropic": "claude",
			"gpt": "codex", "o1": "codex", "o3": "codex", "o4": "codex", "chatgpt": "codex", "openai": "codex",
			"gemini": "gemini",
		},
		Tools: []ToolConfig{
			{
				Name:           "claude",
				Service:        "claude",
				Command:        "claude",
				Args:           []string{"-p"},
				Enabled:        true,
				MaxOutputBytes: DefaultMaxOutputBytes,
			},
			{
				Name:           "codex",
				Service:        "codex",
				Type:           ToolTypeMitm,
				Command:        "codex",
				Args:           []string{"exec"},
				Enabled:        true,
				MaxOutputBytes: DefaultMaxOutputBytes,
			},
			{
				Name:           "gemini",
				Service:        "gemini",
				Command:        "gemini",
				Args:           []string{"-p"},
				Enabled:        true,
				MaxOutputBytes: DefaultMaxOutputBytes,
			},
			{
				Name:                  "gemini-tmux",
				Service:               "gemini",
				Type:                  ToolTypeTmux,
				TmuxTarget:            "gemini-cli",
				Enabled:               true,
				MaxOutputBytes:        DefaultMaxOutputBytes,
				RequestTimeoutSeconds: DefaultRequestTimeout,
			},
		},
	}
}

func Load(path string) (*Config, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return DefaultConfig(), nil
		}
		return nil, fmt.Errorf("read config: %w", err)
	}

	var cfg Config
	if err := json.Unmarshal(data, &cfg); err != nil {
		return nil, fmt.Errorf("invalid config: %w", err)
	}

	if cfg.Port == 0 {
		cfg.Port = 8830
	}
	if cfg.Host == "" {
		cfg.Host = "127.0.0.1"
	}
	applyDefaults(&cfg)

	return &cfg, nil
}

func applyDefaults(cfg *Config) {
	if cfg.MaxRequestBytes <= 0 {
		cfg.MaxRequestBytes = DefaultMaxRequestBytes
	}
	if cfg.MaxPromptBytes <= 0 {
		cfg.MaxPromptBytes = DefaultMaxPromptBytes
	}
	if cfg.MaxConcurrentRuns <= 0 {
		cfg.MaxConcurrentRuns = DefaultMaxConcurrentRuns
	}
	if cfg.SessionTTLSeconds <= 0 {
		cfg.SessionTTLSeconds = DefaultSessionTTLSeconds
	}
	if cfg.MaxHookEvents <= 0 {
		cfg.MaxHookEvents = DefaultMaxHookEvents
	}
	if cfg.ToolSelectionStrategy == "" {
		cfg.ToolSelectionStrategy = "first"
	}
	for i := range cfg.Tools {
		if cfg.Tools[i].Service == "" {
			cfg.Tools[i].Service = inferService(cfg.Tools[i].Name)
		}
		if cfg.Tools[i].Type == "" {
			cfg.Tools[i].Type = ToolTypeGeneric
		}
		if cfg.Tools[i].MaxOutputBytes <= 0 {
			cfg.Tools[i].MaxOutputBytes = DefaultMaxOutputBytes
		}
		if cfg.Tools[i].CaptureLines <= 0 {
			cfg.Tools[i].CaptureLines = DefaultCaptureLines
		}
		if cfg.Tools[i].SettleMS <= 0 {
			cfg.Tools[i].SettleMS = DefaultSettleMS
		}
		if cfg.Tools[i].RequestTimeoutSeconds <= 0 {
			cfg.Tools[i].RequestTimeoutSeconds = DefaultRequestTimeout
		}
		if cfg.Tools[i].StartupTimeoutSeconds <= 0 {
			cfg.Tools[i].StartupTimeoutSeconds = DefaultStartupTimeout
		}
		if cfg.Tools[i].PtyRows <= 0 {
			cfg.Tools[i].PtyRows = DefaultPtyRows
		}
		if cfg.Tools[i].PtyCols <= 0 {
			cfg.Tools[i].PtyCols = DefaultPtyCols
		}
		if cfg.Tools[i].Submit == "" {
			cfg.Tools[i].Submit = DefaultSubmit
		}
		if cfg.Tools[i].CancelSequence == "" {
			cfg.Tools[i].CancelSequence = DefaultCancelSequence
		}
		if cfg.Tools[i].OutputMode == "" && cfg.Tools[i].CaptureANSI {
			cfg.Tools[i].OutputMode = "ansi"
		}
	}
}

// inferService derives the service type from a tool name when Service is not set.
func inferService(name string) string {
	lower := strings.ToLower(name)
	if strings.Contains(lower, "claude") || strings.Contains(lower, "anthropic") {
		return "claude"
	}
	if strings.Contains(lower, "codex") || strings.Contains(lower, "chatgpt") || strings.Contains(lower, "openai") {
		return "codex"
	}
	if strings.Contains(lower, "gemini") {
		return "gemini"
	}
	return name
}

func Save(path string, cfg *Config) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	data, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, data, 0600)
}
