package adapter

import (
	"context"
	"fmt"
	"log"
	"sort"
	"strings"
	"sync/atomic"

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
	adapters   map[string]Adapter
	byService  map[string][]string
	rrCounters map[string]*atomic.Uint64
}

// NewRegistry creates a registry and initializes adapters from config.
func NewRegistry(tools []config.ToolConfig) *Registry {
	r := &Registry{
		adapters:   make(map[string]Adapter),
		byService:  make(map[string][]string),
		rrCounters: make(map[string]*atomic.Uint64),
	}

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
		r.byService[t.Service] = append(r.byService[t.Service], t.Name)
	}

	for svc := range r.byService {
		r.rrCounters[svc] = &atomic.Uint64{}
		sort.Strings(r.byService[svc])
	}

	return r
}

// NewRegistryFromAdapters creates a registry from already constructed adapters.
func NewRegistryFromAdapters(adapters ...Adapter) *Registry {
	r := &Registry{
		adapters:   make(map[string]Adapter),
		byService:  make(map[string][]string),
		rrCounters: make(map[string]*atomic.Uint64),
	}
	for _, a := range adapters {
		name := a.Name()
		r.adapters[name] = a
		svc := inferServiceFromName(name)
		r.byService[svc] = append(r.byService[svc], name)
	}
	for svc := range r.byService {
		r.rrCounters[svc] = &atomic.Uint64{}
		sort.Strings(r.byService[svc])
	}
	return r
}

// inferServiceFromName derives the service type from an adapter name.
func inferServiceFromName(name string) string {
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

// Get returns an adapter by exact name.
func (r *Registry) Get(name string) (Adapter, error) {
	a, ok := r.adapters[name]
	if !ok {
		return nil, fmt.Errorf("adapter not found: %s", name)
	}
	return a, nil
}

// GetByService returns all adapter names registered under a service type.
func (r *Registry) GetByService(service string) []string {
	return r.byService[service]
}

// GetByServiceAvailable returns available adapter names for a service.
func (r *Registry) GetByServiceAvailable(service string) []string {
	names := r.byService[service]
	var avail []string
	for _, n := range names {
		if a, ok := r.adapters[n]; ok && a.Available() {
			avail = append(avail, n)
		}
	}
	return avail
}

// SelectByService picks one adapter name from a service using the given strategy.
// Strategies: "first", "round-robin", "random".
func (r *Registry) SelectByService(service, strategy string) (string, error) {
	candidates := r.GetByServiceAvailable(service)
	if len(candidates) == 0 {
		return "", fmt.Errorf("no available adapter for service: %s", service)
	}

	switch strategy {
	case "round-robin":
		counter := r.rrCounters[service]
		if counter == nil {
			return candidates[0], nil
		}
		idx := counter.Add(1) - 1
		return candidates[int(idx)%len(candidates)], nil
	case "random":
		// Simple fast random without importing math/rand
		idx := r.rrCounters[service].Add(1) - 1
		return candidates[int(idx*7+3)%len(candidates)], nil
	default: // "first"
		return candidates[0], nil
	}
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
