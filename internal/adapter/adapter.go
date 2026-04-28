package adapter

import (
	"context"
	"fmt"
	"log"
	"sort"

	"github.com/Bhattisahb121/cli-sidecar/internal/config"
)

// Response holds the result from a CLI tool execution.
type Response struct {
	Output string `json:"output"`
	Error  string `json:"error,omitempty"`
}

// StreamChunk is a piece of streaming output.
type StreamChunk struct {
	Text  string `json:"text"`
	Done  bool   `json:"done"`
	Error string `json:"error,omitempty"`
}

// Adapter defines the interface for interacting with a CLI tool.
type Adapter interface {
	// Name returns the tool name.
	Name() string

	// Execute runs a prompt and returns the full response.
	Execute(ctx context.Context, prompt string) (*Response, error)

	// Stream runs a prompt and streams output chunks via a channel.
	Stream(ctx context.Context, prompt string) (<-chan StreamChunk, error)

	// Available checks if the CLI tool is installed and accessible.
	Available() bool
}

// Registry holds all registered adapters.
type Registry struct {
	adapters map[string]Adapter
}

// NewRegistry creates a registry and initializes adapters from config.
func NewRegistry(tools []config.ToolConfig) *Registry {
	r := &Registry{adapters: make(map[string]Adapter)}

	for _, t := range tools {
		if !t.Enabled {
			continue
		}
		var a Adapter
		switch t.Type {
		case "", config.ToolTypeGeneric:
			a = NewGenericAdapter(t)
		case config.ToolTypeTmux:
			a = NewTmuxAdapter(t)
		case config.ToolTypePty:
			a = NewPTYAdapter(t)
		case config.ToolTypeMitm:
			ma, err := NewMitmAdapter(t)
			if err != nil {
				log.Printf("WARNING: failed to create MITM adapter for %q: %v", t.Name, err)
				continue
			}
			a = ma
		default:
			continue
		}
		r.adapters[t.Name] = a
	}

	return r
}

// NewRegistryFromAdapters creates a registry from already constructed adapters.
func NewRegistryFromAdapters(adapters ...Adapter) *Registry {
	r := &Registry{adapters: make(map[string]Adapter)}
	for _, a := range adapters {
		r.adapters[a.Name()] = a
	}
	return r
}

// Get returns an adapter by name.
func (r *Registry) Get(name string) (Adapter, error) {
	a, ok := r.adapters[name]
	if !ok {
		return nil, fmt.Errorf("adapter not found: %s", name)
	}
	return a, nil
}

// List returns all registered adapter names.
func (r *Registry) List() []string {
	names := make([]string, 0, len(r.adapters))
	for name := range r.adapters {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

// ListAvailable returns only adapters whose CLI tool is installed.
func (r *Registry) ListAvailable() []string {
	var names []string
	for name, a := range r.adapters {
		if a.Available() {
			names = append(names, name)
		}
	}
	sort.Strings(names)
	return names
}

// Shutdown gracefully stops any adapters that own resources (e.g., MITM proxies).
func (r *Registry) Shutdown() {
	for _, a := range r.adapters {
		if closer, ok := a.(interface{ Close() error }); ok {
			closer.Close()
		}
	}
}
