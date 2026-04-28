package adapter

import (
	"sort"
	"testing"

	"github.com/Bhattisahb121/cli-sidecar/internal/config"
)

func TestRegistryGetByService(t *testing.T) {
	registry := NewRegistryFromAdapters(
		registryTestAdapter{name: "claude-1", available: true},
		registryTestAdapter{name: "claude-2", available: true},
		registryTestAdapter{name: "codex-1", available: true},
	)

	claude := registry.GetByService("claude")
	sort.Strings(claude)
	if len(claude) != 2 || claude[0] != "claude-1" || claude[1] != "claude-2" {
		t.Fatalf("GetByService(claude) = %v, want [claude-1 claude-2]", claude)
	}

	codex := registry.GetByService("codex")
	if len(codex) != 1 || codex[0] != "codex-1" {
		t.Fatalf("GetByService(codex) = %v, want [codex-1]", codex)
	}

	none := registry.GetByService("gemini")
	if len(none) != 0 {
		t.Fatalf("GetByService(gemini) = %v, want []", none)
	}
}

func TestRegistryGetByServiceAvailable(t *testing.T) {
	registry := NewRegistryFromAdapters(
		registryTestAdapter{name: "claude-1", available: true},
		registryTestAdapter{name: "claude-2", available: false},
		registryTestAdapter{name: "claude-3", available: true},
	)

	avail := registry.GetByServiceAvailable("claude")
	sort.Strings(avail)
	want := []string{"claude-1", "claude-3"}
	if len(avail) != 2 || avail[0] != "claude-1" || avail[1] != "claude-3" {
		t.Fatalf("GetByServiceAvailable(claude) = %v, want %v", avail, want)
	}
}

func TestRegistrySelectByServiceFirst(t *testing.T) {
	registry := NewRegistryFromAdapters(
		registryTestAdapter{name: "claude-1", available: true},
		registryTestAdapter{name: "claude-2", available: true},
	)

	for i := 0; i < 5; i++ {
		name, err := registry.SelectByService("claude", "first")
		if err != nil {
			t.Fatalf("SelectByService: %v", err)
		}
		if name != "claude-1" {
			t.Fatalf("selection %d = %q, want claude-1", i, name)
		}
	}
}

func TestRegistrySelectByServiceRoundRobin(t *testing.T) {
	registry := NewRegistryFromAdapters(
		registryTestAdapter{name: "claude-a", available: true},
		registryTestAdapter{name: "claude-b", available: true},
		registryTestAdapter{name: "claude-c", available: true},
	)

	var picked []string
	for i := 0; i < 6; i++ {
		name, err := registry.SelectByService("claude", "round-robin")
		if err != nil {
			t.Fatalf("SelectByService: %v", err)
		}
		picked = append(picked, name)
	}

	// Should cycle through sorted adapters: a, b, c, a, b, c
	want := []string{"claude-a", "claude-b", "claude-c", "claude-a", "claude-b", "claude-c"}
	for i, w := range want {
		if picked[i] != w {
			t.Fatalf("round-robin pick[%d] = %q, want %q; got %v", i, picked[i], w, picked)
		}
	}
}

func TestRegistrySelectByServiceNoAvailable(t *testing.T) {
	registry := NewRegistryFromAdapters(
		registryTestAdapter{name: "claude-1", available: false},
	)

	_, err := registry.SelectByService("claude", "first")
	if err == nil {
		t.Fatal("expected error for no available adapters")
	}
}

func TestRegistrySelectByServiceNoService(t *testing.T) {
	registry := NewRegistryFromAdapters(
		registryTestAdapter{name: "claude-1", available: true},
	)

	_, err := registry.SelectByService("gemini", "first")
	if err == nil {
		t.Fatal("expected error for unknown service")
	}
}

func TestRegistryNewRegistryWithServiceField(t *testing.T) {
	registry := NewRegistry([]config.ToolConfig{
		{Name: "claude-work", Service: "claude", Command: "echo", Enabled: true},
		{Name: "claude-personal", Service: "claude", Command: "echo", Enabled: true},
		{Name: "codex-team", Service: "codex", Command: "echo", Enabled: true},
	})

	claude := registry.GetByService("claude")
	sort.Strings(claude)
	if len(claude) != 2 || claude[0] != "claude-personal" || claude[1] != "claude-work" {
		t.Fatalf("GetByService(claude) = %v, want [claude-personal claude-work]", claude)
	}

	codex := registry.GetByService("codex")
	if len(codex) != 1 || codex[0] != "codex-team" {
		t.Fatalf("GetByService(codex) = %v, want [codex-team]", codex)
	}
}

func TestInferServiceFromName(t *testing.T) {
	tests := []struct {
		name, want string
	}{
		{"claude", "claude"},
		{"claude-2", "claude"},
		{"my-claude-tool", "claude"},
		{"anthropic-prod", "claude"},
		{"codex", "codex"},
		{"codex-personal", "codex"},
		{"chatgpt-4", "codex"},
		{"openai-gpt4", "codex"},
		{"gemini-flash", "gemini"},
		{"my-gemini", "gemini"},
		{"custom-tool", "custom-tool"},
	}
	for _, tt := range tests {
		got := inferServiceFromName(tt.name)
		if got != tt.want {
			t.Errorf("inferServiceFromName(%q) = %q, want %q", tt.name, got, tt.want)
		}
	}
}
