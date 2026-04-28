package server

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/Bhattisahb121/cli-sidecar/internal/adapter"
	"github.com/Bhattisahb121/cli-sidecar/internal/session"
)

func TestXInstanceHeaderRoutesToSpecificAdapter(t *testing.T) {
	registry := adapter.NewRegistryFromAdapters(
		fakeAdapter{
			name: "claude-work",
			execute: func(ctx context.Context, prompt string) (*adapter.Response, error) {
				return &adapter.Response{Output: "from work"}, nil
			},
		},
		fakeAdapter{
			name: "claude-personal",
			execute: func(ctx context.Context, prompt string) (*adapter.Response, error) {
				return &adapter.Response{Output: "from personal"}, nil
			},
		},
	)
	s := NewGinServer(registry, session.NewManager(registry), "127.0.0.1", 0)

	req := httptest.NewRequest(http.MethodPost, "/api/run", strings.NewReader(`{"tool":"claude-personal","prompt":"hello"}`))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Instance", "claude-personal")
	rec := httptest.NewRecorder()
	s.Router().ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d: %s", rec.Code, rec.Body.String())
	}
	var resp runResponse
	json.NewDecoder(rec.Body).Decode(&resp)
	if resp.Output != "from personal" {
		t.Fatalf("output = %q, want 'from personal'", resp.Output)
	}
}

func TestXInstanceHeaderReturns404ForUnknownInstance(t *testing.T) {
	registry := adapter.NewRegistryFromAdapters(
		fakeAdapter{name: "claude-work"},
	)
	s := NewGinServer(registry, session.NewManager(registry), "127.0.0.1", 0)

	req := httptest.NewRequest(http.MethodPost, "/gemini/v1beta/models/gemini-2.5-flash:generateContent?key=test", strings.NewReader(`{"contents":[{"parts":[{"text":"hi"}]}]}`))
	req.Header.Set("X-Instance", "nonexistent")
	rec := httptest.NewRecorder()
	s.Router().ServeHTTP(rec, req)

	if rec.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want 404", rec.Code)
	}
}

func TestOpenAIRoutesToCorrectService(t *testing.T) {
	var called atomic.Value
	registry := adapter.NewRegistryFromAdapters(
		fakeAdapter{
			name: "codex-1",
			execute: func(ctx context.Context, prompt string) (*adapter.Response, error) {
				called.Store("codex-1")
				return &adapter.Response{Output: "from codex"}, nil
			},
		},
		fakeAdapter{
			name: "claude-1",
			execute: func(ctx context.Context, prompt string) (*adapter.Response, error) {
				called.Store("claude-1")
				return &adapter.Response{Output: "from claude"}, nil
			},
		},
	)
	s := NewGinServerWithOptions(registry, session.NewManager(registry), "127.0.0.1", 0, Options{AuthToken: "key"})

	body := `{"model":"gpt-4.1","messages":[{"role":"user","content":"hi"}]}`
	req := httptest.NewRequest(http.MethodPost, "/openai/v1/chat/completions", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer key")
	rec := httptest.NewRecorder()
	s.Router().ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d: %s", rec.Code, rec.Body.String())
	}
	if got := called.Load().(string); got != "codex-1" {
		t.Fatalf("routed to %q, want codex-1", got)
	}
}

func TestAnthropicRoutesToCorrectService(t *testing.T) {
	var called atomic.Value
	registry := adapter.NewRegistryFromAdapters(
		fakeAdapter{
			name: "claude-1",
			execute: func(ctx context.Context, prompt string) (*adapter.Response, error) {
				called.Store("claude-1")
				return &adapter.Response{Output: "from claude"}, nil
			},
		},
		fakeAdapter{
			name: "codex-1",
			execute: func(ctx context.Context, prompt string) (*adapter.Response, error) {
				called.Store("codex-1")
				return &adapter.Response{Output: "from codex"}, nil
			},
		},
	)
	s := NewGinServerWithOptions(registry, session.NewManager(registry), "127.0.0.1", 0, Options{AuthToken: "key"})

	body := `{"model":"claude-sonnet-4","max_tokens":10,"messages":[{"role":"user","content":"hi"}]}`
	req := httptest.NewRequest(http.MethodPost, "/anthropic/v1/messages", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("x-api-key", "key")
	rec := httptest.NewRecorder()
	s.Router().ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d: %s", rec.Code, rec.Body.String())
	}
	if got := called.Load().(string); got != "claude-1" {
		t.Fatalf("routed to %q, want claude-1", got)
	}
}

func TestRoundRobinDistributesAcrossInstances(t *testing.T) {
	var calls []string
	registry := adapter.NewRegistryFromAdapters(
		fakeAdapter{
			name: "claude-a",
			execute: func(ctx context.Context, prompt string) (*adapter.Response, error) {
				calls = append(calls, "claude-a")
				return &adapter.Response{Output: "a"}, nil
			},
		},
		fakeAdapter{
			name: "claude-b",
			execute: func(ctx context.Context, prompt string) (*adapter.Response, error) {
				calls = append(calls, "claude-b")
				return &adapter.Response{Output: "b"}, nil
			},
		},
	)
	s := NewGinServerWithOptions(registry, session.NewManager(registry), "127.0.0.1", 0, Options{
		AuthToken:             "key",
		ToolSelectionStrategy: "round-robin",
	})

	for i := 0; i < 4; i++ {
		body := fmt.Sprintf(`{"model":"claude-sonnet-4","max_tokens":10,"messages":[{"role":"user","content":"msg%d"}]}`, i)
		req := httptest.NewRequest(http.MethodPost, "/anthropic/v1/messages", strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("x-api-key", "key")
		rec := httptest.NewRecorder()
		s.Router().ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("request %d: status = %d: %s", i, rec.Code, rec.Body.String())
		}
	}

	if len(calls) != 4 {
		t.Fatalf("expected 4 calls, got %d: %v", len(calls), calls)
	}
	// Should alternate: a, b, a, b
	expected := []string{"claude-a", "claude-b", "claude-a", "claude-b"}
	for i, exp := range expected {
		if calls[i] != exp {
			t.Fatalf("call[%d] = %q, want %q; got %v", i, calls[i], exp, calls)
		}
	}
}

func TestUnavailableInstanceSkipped(t *testing.T) {
	var called atomic.Value
	registry := adapter.NewRegistryFromAdapters(
		unavailableAdapter{fakeAdapter{name: "claude-down"}},
		fakeAdapter{
			name: "claude-up",
			execute: func(ctx context.Context, prompt string) (*adapter.Response, error) {
				called.Store("claude-up")
				return &adapter.Response{Output: "up"}, nil
			},
		},
	)
	s := NewGinServerWithOptions(registry, session.NewManager(registry), "127.0.0.1", 0, Options{AuthToken: "key"})

	body := `{"model":"claude-sonnet-4","max_tokens":10,"messages":[{"role":"user","content":"hi"}]}`
	req := httptest.NewRequest(http.MethodPost, "/anthropic/v1/messages", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("x-api-key", "key")
	rec := httptest.NewRecorder()
	s.Router().ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d: %s", rec.Code, rec.Body.String())
	}
	if got := called.Load().(string); got != "claude-up" {
		t.Fatalf("routed to %q, want claude-up", got)
	}
}

func TestCustomModelServiceMap(t *testing.T) {
	var called atomic.Value
	registry := adapter.NewRegistryFromAdapters(
		fakeAdapter{
			name: "deepseek",
			execute: func(ctx context.Context, prompt string) (*adapter.Response, error) {
				called.Store("deepseek")
				return &adapter.Response{Output: "deepseek"}, nil
			},
		},
	)
	s := NewGinServerWithOptions(registry, session.NewManager(registry), "127.0.0.1", 0, Options{
		AuthToken: "key",
		ModelServiceMap: map[string]string{
			"deepseek": "deepseek",
		},
	})

	body := `{"model":"deepseek-chat","max_tokens":10,"messages":[{"role":"user","content":"hi"}]}`
	req := httptest.NewRequest(http.MethodPost, "/openai/v1/chat/completions", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer key")
	rec := httptest.NewRecorder()
	s.Router().ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d: %s", rec.Code, rec.Body.String())
	}
	if got := called.Load().(string); got != "deepseek" {
		t.Fatalf("routed to %q, want deepseek", got)
	}
}
