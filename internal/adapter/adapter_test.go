package adapter

import (
	"context"
	"reflect"
	"sort"
	"testing"

	"github.com/Bhattisahb121/cli-sidecar/internal/config"
)

type registryTestAdapter struct {
	name      string
	available bool
}

func (a registryTestAdapter) Name() string { return a.name }

func (a registryTestAdapter) Execute(context.Context, string) (*Response, error) {
	return &Response{}, nil
}

func (a registryTestAdapter) Stream(context.Context, string) (<-chan StreamChunk, error) {
	ch := make(chan StreamChunk)
	close(ch)
	return ch, nil
}

func (a registryTestAdapter) Available() bool { return a.available }

func TestRegistrySkipsDisabledTools(t *testing.T) {
	registry := NewRegistry([]config.ToolConfig{
		{Name: "enabled", Command: "definitely-not-installed-cli-sidecar-test", Enabled: true},
		{Name: "disabled", Command: "definitely-not-installed-cli-sidecar-test", Enabled: false},
	})

	if _, err := registry.Get("enabled"); err != nil {
		t.Fatalf("enabled tool missing: %v", err)
	}
	if _, err := registry.Get("disabled"); err == nil {
		t.Fatal("disabled tool was registered")
	}
}

func TestRegistryCreatesTmuxAdapter(t *testing.T) {
	registry := NewRegistry([]config.ToolConfig{
		{Name: "tmux", Type: config.ToolTypeTmux, TmuxTarget: "llm-gemini", Enabled: true},
	})

	got, err := registry.Get("tmux")
	if err != nil {
		t.Fatalf("tmux adapter missing: %v", err)
	}
	if _, ok := got.(*TmuxAdapter); !ok {
		t.Fatalf("adapter type = %T, want *TmuxAdapter", got)
	}
}

func TestRegistryCreatesPTYAdapter(t *testing.T) {
	registry := NewRegistry([]config.ToolConfig{
		{Name: "pty", Type: config.ToolTypePty, Command: "sh", Enabled: true},
	})

	got, err := registry.Get("pty")
	if err != nil {
		t.Fatalf("pty adapter missing: %v", err)
	}
	if _, ok := got.(*PTYAdapter); !ok {
		t.Fatalf("adapter type = %T, want *PTYAdapter", got)
	}
}

func TestRegistrySkipsUnknownToolType(t *testing.T) {
	registry := NewRegistry([]config.ToolConfig{
		{Name: "bad", Type: "unknown", Command: "sh", Enabled: true},
	})

	if _, err := registry.Get("bad"); err == nil {
		t.Fatal("unknown tool type was registered")
	}
}

func TestRegistryListAvailable(t *testing.T) {
	registry := NewRegistryFromAdapters(
		registryTestAdapter{name: "yes", available: true},
		registryTestAdapter{name: "no", available: false},
	)

	got := registry.ListAvailable()
	sort.Strings(got)
	want := []string{"yes"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("ListAvailable = %v, want %v", got, want)
	}
}

func TestRegistryListIsSorted(t *testing.T) {
	registry := NewRegistryFromAdapters(
		registryTestAdapter{name: "z", available: true},
		registryTestAdapter{name: "a", available: true},
	)

	got := registry.List()
	want := []string{"a", "z"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("List = %v, want %v", got, want)
	}
}

func TestRegistryCreatesMitmAdapter(t *testing.T) {
	registry := NewRegistry([]config.ToolConfig{
		{Name: "codex-mitm", Type: config.ToolTypeMitm, Command: "echo", Enabled: true},
	})

	got, err := registry.Get("codex-mitm")
	if err != nil {
		t.Fatalf("mitm adapter missing: %v", err)
	}
	ma, ok := got.(*MitmAdapter)
	if !ok {
		t.Fatalf("adapter type = %T, want *MitmAdapter", got)
	}
	defer ma.Close()
}

func TestRegistryShutdownClosesMitmAdapters(t *testing.T) {
	registry := NewRegistry([]config.ToolConfig{
		{Name: "mitm-shutdown", Type: config.ToolTypeMitm, Command: "echo", Enabled: true},
	})

	got, err := registry.Get("mitm-shutdown")
	if err != nil {
		t.Fatalf("mitm adapter missing: %v", err)
	}
	ma := got.(*MitmAdapter)

	registry.Shutdown()

	// After shutdown, events channel should be closed
	_, ok := <-ma.Events()
	if ok {
		t.Fatal("events channel should be closed after Registry.Shutdown()")
	}
}
