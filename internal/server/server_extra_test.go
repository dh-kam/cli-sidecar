package server

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Bhattisahb121/cli-sidecar/internal/adapter"
	"github.com/Bhattisahb121/cli-sidecar/internal/mitm"
	"github.com/Bhattisahb121/cli-sidecar/internal/session"
)

// =============================================================================
// Endpoint tests: /health and /api/tools
// =============================================================================

func TestHealthEndpoint(t *testing.T) {
	registry := adapter.NewRegistryFromAdapters(fakeAdapter{name: "fake"})
	s := NewGinServer(registry, session.NewManager(registry), "127.0.0.1", 0)

	req := httptest.NewRequest(http.MethodGet, "/health", nil)
	rec := httptest.NewRecorder()
	s.Router().ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected status 200, got %d: %s", rec.Code, rec.Body.String())
	}
	var resp map[string]interface{}
	if err := json.NewDecoder(rec.Body).Decode(&resp); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if resp["status"] != "ok" {
		t.Fatalf("expected status ok, got %v", resp["status"])
	}
}

func TestListToolsEndpoint(t *testing.T) {
	registry := adapter.NewRegistryFromAdapters(
		fakeAdapter{name: "codex"},
		unavailableAdapter{fakeAdapter{name: "unavail"}},
	)
	s := NewGinServer(registry, session.NewManager(registry), "127.0.0.1", 0)

	req := httptest.NewRequest(http.MethodGet, "/api/tools", nil)
	rec := httptest.NewRecorder()
	s.Router().ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected status 200, got %d: %s", rec.Code, rec.Body.String())
	}
	var tools []toolInfo
	if err := json.NewDecoder(rec.Body).Decode(&tools); err != nil {
		t.Fatalf("decode tools: %v", err)
	}
	toolMap := map[string]bool{}
	for _, t2 := range tools {
		toolMap[t2.Name] = t2.Available
	}
	if !toolMap["codex"] {
		t.Fatal("codex should be available")
	}
	if toolMap["unavail"] {
		t.Fatal("unavail should not be available")
	}
}

// =============================================================================
// Malformed requests
// =============================================================================

func TestOpenAIChatCompletionsInvalidJSON(t *testing.T) {
	registry := adapter.NewRegistryFromAdapters(fakeAdapter{name: "openai"})
	s := NewGinServerWithOptions(registry, session.NewManager(registry), "127.0.0.1", 0, Options{AuthToken: "test-key"})

	req := httptest.NewRequest(http.MethodPost, "/openai/v1/chat/completions", strings.NewReader(`{invalid json`))
	req.Header.Set("Authorization", "Bearer test-key")
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	s.Router().ServeHTTP(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400, got %d: %s", rec.Code, rec.Body.String())
	}
	var resp map[string]interface{}
	json.NewDecoder(rec.Body).Decode(&resp)
	errObj, _ := resp["error"].(map[string]interface{})
	if errObj["type"] != "invalid_json" {
		t.Fatalf("expected invalid_json error type, got %v", errObj["type"])
	}
}

func TestAnthropicMessagesInvalidJSON(t *testing.T) {
	registry := adapter.NewRegistryFromAdapters(fakeAdapter{name: "claude"})
	s := NewGinServerWithOptions(registry, session.NewManager(registry), "127.0.0.1", 0, Options{AuthToken: "test-key"})

	req := httptest.NewRequest(http.MethodPost, "/anthropic/v1/messages", strings.NewReader(`{invalid json`))
	req.Header.Set("x-api-key", "test-key")
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	s.Router().ServeHTTP(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400, got %d: %s", rec.Code, rec.Body.String())
	}
	var resp map[string]interface{}
	json.NewDecoder(rec.Body).Decode(&resp)
	if resp["type"] != "error" {
		t.Fatalf("expected error type, got %v", resp["type"])
	}
}

func TestOpenAIChatCompletionsEmptyBody(t *testing.T) {
	registry := adapter.NewRegistryFromAdapters(fakeAdapter{name: "openai"})
	s := NewGinServerWithOptions(registry, session.NewManager(registry), "127.0.0.1", 0, Options{AuthToken: "test-key"})

	req := httptest.NewRequest(http.MethodPost, "/openai/v1/chat/completions", strings.NewReader(""))
	req.Header.Set("Authorization", "Bearer test-key")
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	s.Router().ServeHTTP(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400, got %d: %s", rec.Code, rec.Body.String())
	}
}

func TestAnthropicMessagesEmptyBody(t *testing.T) {
	registry := adapter.NewRegistryFromAdapters(fakeAdapter{name: "claude"})
	s := NewGinServerWithOptions(registry, session.NewManager(registry), "127.0.0.1", 0, Options{AuthToken: "test-key"})

	req := httptest.NewRequest(http.MethodPost, "/anthropic/v1/messages", strings.NewReader(""))
	req.Header.Set("x-api-key", "test-key")
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	s.Router().ServeHTTP(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400, got %d: %s", rec.Code, rec.Body.String())
	}
}

func TestGeminiInvalidModelPath(t *testing.T) {
	registry := adapter.NewRegistryFromAdapters(fakeAdapter{name: "gemini"})
	s := NewGinServer(registry, session.NewManager(registry), "127.0.0.1", 0)

	req := httptest.NewRequest(http.MethodPost, "/gemini/v1/models/invalid", strings.NewReader(`{}`))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	s.Router().ServeHTTP(rec, req)

	if rec.Code != http.StatusNotFound {
		t.Fatalf("expected 404, got %d: %s", rec.Code, rec.Body.String())
	}
	// The response may come from CORS rejection (errorResponse) or Gemini handler (geminiErrorEnvelope).
	// Check the body contains "unknown Gemini endpoint" message.
	body := rec.Body.String()
	if !strings.Contains(body, "unknown Gemini endpoint") {
		t.Fatalf("expected 'unknown Gemini endpoint' in response, got: %s", body)
	}
}

// =============================================================================
// Streaming edge cases
// =============================================================================

func TestStreamErrorThenDone(t *testing.T) {
	registry := adapter.NewRegistryFromAdapters(fakeAdapter{
		name: "fake",
		stream: func(ctx context.Context, prompt string) (<-chan adapter.StreamChunk, error) {
			ch := make(chan adapter.StreamChunk, 3)
			ch <- adapter.StreamChunk{Error: "intermediate error"}
			ch <- adapter.StreamChunk{Text: "recovered text"}
			ch <- adapter.StreamChunk{Done: true}
			close(ch)
			return ch, nil
		},
	})
	s := NewGinServer(registry, session.NewManager(registry), "127.0.0.1", 0)

	req := httptest.NewRequest(http.MethodPost, "/api/stream", strings.NewReader(`{"tool":"fake","prompt":"hello"}`))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	s.Router().ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("unexpected status %d: %s", rec.Code, rec.Body.String())
	}
	body := rec.Body.String()
	if !strings.Contains(body, "event: error") {
		t.Fatalf("missing error event in: %s", body)
	}
	if !strings.Contains(body, "event: done") {
		t.Fatalf("missing done event in: %s", body)
	}
}

func TestStreamEmptyTextChunks(t *testing.T) {
	registry := adapter.NewRegistryFromAdapters(fakeAdapter{
		name: "fake",
		stream: func(ctx context.Context, prompt string) (<-chan adapter.StreamChunk, error) {
			ch := make(chan adapter.StreamChunk, 4)
			ch <- adapter.StreamChunk{Text: ""}
			ch <- adapter.StreamChunk{Text: ""}
			ch <- adapter.StreamChunk{Text: "actual content"}
			ch <- adapter.StreamChunk{Done: true}
			close(ch)
			return ch, nil
		},
	})
	s := NewGinServer(registry, session.NewManager(registry), "127.0.0.1", 0)

	req := httptest.NewRequest(http.MethodPost, "/api/stream", strings.NewReader(`{"tool":"fake","prompt":"hello"}`))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	s.Router().ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("unexpected status %d: %s", rec.Code, rec.Body.String())
	}
	body := rec.Body.String()
	if !strings.Contains(body, "actual content") {
		t.Fatalf("missing actual content in: %s", body)
	}
}

func TestStreamAdapterReturnsError(t *testing.T) {
	registry := adapter.NewRegistryFromAdapters(fakeAdapter{
		name: "fake",
		stream: func(ctx context.Context, prompt string) (<-chan adapter.StreamChunk, error) {
			return nil, context.DeadlineExceeded
		},
	})
	s := NewGinServer(registry, session.NewManager(registry), "127.0.0.1", 0)

	req := httptest.NewRequest(http.MethodPost, "/api/stream", strings.NewReader(`{"tool":"fake","prompt":"hello"}`))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	s.Router().ServeHTTP(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400, got %d: %s", rec.Code, rec.Body.String())
	}
}

func TestGeminiStreamEmptyTextChunks(t *testing.T) {
	registry := adapter.NewRegistryFromAdapters(fakeAdapter{
		name: "gemini",
		stream: func(ctx context.Context, prompt string) (<-chan adapter.StreamChunk, error) {
			ch := make(chan adapter.StreamChunk, 4)
			ch <- adapter.StreamChunk{Text: ""}
			ch <- adapter.StreamChunk{Text: "visible"}
			ch <- adapter.StreamChunk{Text: ""}
			ch <- adapter.StreamChunk{Done: true}
			close(ch)
			return ch, nil
		},
	})
	s := NewGinServer(registry, session.NewManager(registry), "127.0.0.1", 0)

	req := httptest.NewRequest(http.MethodPost, "/gemini/v1beta/models/gemini-2.5-flash:streamGenerateContent?alt=sse", strings.NewReader(`{
		"contents": [{"parts": [{"text": "hello"}]}]
	}`))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	s.Router().ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("unexpected status %d: %s", rec.Code, rec.Body.String())
	}
	body := rec.Body.String()
	if !strings.Contains(body, `"text":"visible"`) {
		t.Fatalf("missing visible text in: %s", body)
	}
}

// =============================================================================
// CORS edge cases
// =============================================================================

func TestFileOriginRejected(t *testing.T) {
	registry := adapter.NewRegistryFromAdapters(fakeAdapter{name: "fake"})
	s := NewGinServer(registry, session.NewManager(registry), "127.0.0.1", 0)

	req := httptest.NewRequest(http.MethodGet, "/health", nil)
	req.Header.Set("Origin", "file:///path/to/page.html")
	rec := httptest.NewRecorder()
	s.Router().ServeHTTP(rec, req)

	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for file:// origin, got %d", rec.Code)
	}
}

func TestMissingOriginAllowed(t *testing.T) {
	registry := adapter.NewRegistryFromAdapters(fakeAdapter{name: "fake"})
	s := NewGinServer(registry, session.NewManager(registry), "127.0.0.1", 0)

	req := httptest.NewRequest(http.MethodGet, "/health", nil)
	rec := httptest.NewRecorder()
	s.Router().ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 for request without origin, got %d: %s", rec.Code, rec.Body.String())
	}
}

func TestOptionsPreflightWithoutAuth(t *testing.T) {
	registry := adapter.NewRegistryFromAdapters(fakeAdapter{name: "fake"})
	s := NewGinServerWithOptions(registry, session.NewManager(registry), "127.0.0.1", 0, Options{AuthToken: "secret"})

	req := httptest.NewRequest(http.MethodOptions, "/api/run", nil)
	req.Header.Set("Origin", "http://localhost:3000")
	rec := httptest.NewRecorder()
	s.Router().ServeHTTP(rec, req)

	if rec.Code != http.StatusNoContent {
		t.Fatalf("expected 204, got %d: %s", rec.Code, rec.Body.String())
	}
	if got := rec.Header().Get("Access-Control-Allow-Origin"); got != "http://localhost:3000" {
		t.Fatalf("CORS origin = %q, want http://localhost:3000", got)
	}
}

// =============================================================================
// Hook event edge cases
// =============================================================================

func TestConcurrentHookEventAddRead(t *testing.T) {
	store := newHookEventStore(100)
	var wg sync.WaitGroup

	for i := 0; i < 50; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			store.add(hookHTTPEvent{
				Time:      time.Now().UTC(),
				RequestID: "req-concurrent",
				Method:    "GET",
				URL:       "https://example.test/concurrent",
			})
		}(i)
	}

	for i := 0; i < 50; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			events := store.list()
			_ = events
		}()
	}

	wg.Wait()

	events := store.list()
	if len(events) != 50 {
		t.Fatalf("expected 50 events, got %d", len(events))
	}
}

func TestHookEventAllSensitiveHeadersRedacted(t *testing.T) {
	registry := adapter.NewRegistryFromAdapters(fakeAdapter{name: "fake"})
	s := NewGinServer(registry, session.NewManager(registry), "127.0.0.1", 0)

	body := `{
		"source":"test",
		"layer":"http",
		"phase":"request",
		"headers":{
			"Authorization":"Bearer secret-auth",
			"proxy-authorization":"Basic secret-proxy",
			"cookie":"session=secret-cookie",
			"set-cookie":"session=secret-set",
			"x-goog-api-key":"secret-goog",
			"x-oauth-token":"secret-oauth",
			"x-api-key":"secret-api",
			"content-type":"application/json",
			"accept":"*/*"
		}
	}`
	req := httptest.NewRequest(http.MethodPost, "/api/hooks/http", strings.NewReader(body))
	rec := httptest.NewRecorder()
	s.Router().ServeHTTP(rec, req)
	if rec.Code != http.StatusNoContent {
		t.Fatalf("ingest status = %d: %s", rec.Code, rec.Body.String())
	}

	req = httptest.NewRequest(http.MethodGet, "/api/hooks/http", nil)
	rec = httptest.NewRecorder()
	s.Router().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("list status = %d: %s", rec.Code, rec.Body.String())
	}

	leaked := rec.Body.String()
	sensitiveValues := []string{"secret-auth", "secret-proxy", "secret-cookie", "secret-set", "secret-goog", "secret-oauth", "secret-api"}
	for _, val := range sensitiveValues {
		if strings.Contains(leaked, val) {
			t.Fatalf("leaked sensitive value %q in: %s", val, leaked)
		}
	}
	if !strings.Contains(leaked, "application/json") {
		t.Fatalf("non-sensitive header was redacted: %s", leaked)
	}
	if !strings.Contains(leaked, "*/*") {
		t.Fatalf("non-sensitive accept header was redacted: %s", leaked)
	}
}

func TestHookEventBodyMultipleSensitivePatterns(t *testing.T) {
	registry := adapter.NewRegistryFromAdapters(fakeAdapter{name: "fake"})
	s := NewGinServer(registry, session.NewManager(registry), "127.0.0.1", 0)

	body := `{
		"source":"test",
		"layer":"http",
		"phase":"request",
		"body":"{\"access_token\":\"tok-secret\",\"refresh_token\":\"refresh-secret\",\"api_key\":\"key-secret\",\"authorization\":\"Bearer abc123def\",\"text\":\"normal content\",\"nested\":\"Bearer xyz789uvw\"}"
	}`
	req := httptest.NewRequest(http.MethodPost, "/api/hooks/http", strings.NewReader(body))
	rec := httptest.NewRecorder()
	s.Router().ServeHTTP(rec, req)
	if rec.Code != http.StatusNoContent {
		t.Fatalf("ingest status = %d: %s", rec.Code, rec.Body.String())
	}

	req = httptest.NewRequest(http.MethodGet, "/api/hooks/http", nil)
	rec = httptest.NewRecorder()
	s.Router().ServeHTTP(rec, req)

	leaked := rec.Body.String()
	sensitiveValues := []string{"tok-secret", "refresh-secret", "key-secret", "abc123def", "xyz789uvw"}
	for _, val := range sensitiveValues {
		if strings.Contains(leaked, val) {
			t.Fatalf("leaked sensitive value %q in: %s", val, leaked)
		}
	}
	if !strings.Contains(leaked, "normal content") {
		t.Fatalf("normal body content was removed: %s", leaked)
	}
}

// =============================================================================
// Auth edge cases
// =============================================================================

func TestGeminiEndpointWithWrongKeyQueryParam(t *testing.T) {
	registry := adapter.NewRegistryFromAdapters(fakeAdapter{name: "gemini"})
	s := NewGinServerWithOptions(registry, session.NewManager(registry), "127.0.0.1", 0, Options{AuthToken: "secret"})

	req := httptest.NewRequest(http.MethodPost, "/gemini/v1beta/models/gemini-2.5-flash:generateContent?key=wrong-key", strings.NewReader(`{
		"contents": [{"parts": [{"text": "hello"}]}]
	}`))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	s.Router().ServeHTTP(rec, req)

	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 with wrong key, got %d: %s", rec.Code, rec.Body.String())
	}
}

func TestOptionsRequestBypassesAuth(t *testing.T) {
	registry := adapter.NewRegistryFromAdapters(fakeAdapter{name: "fake"})
	s := NewGinServerWithOptions(registry, session.NewManager(registry), "127.0.0.1", 0, Options{AuthToken: "secret"})

	endpoints := []string{
		"/api/run",
		"/api/tools",
		"/api/stream",
		"/gemini/v1beta/models/gemini-2.5-flash:generateContent",
		"/openai/v1/chat/completions",
		"/anthropic/v1/messages",
	}
	for _, ep := range endpoints {
		req := httptest.NewRequest(http.MethodOptions, ep, nil)
		req.Header.Set("Origin", "http://localhost:3000")
		rec := httptest.NewRecorder()
		s.Router().ServeHTTP(rec, req)

		if rec.Code != http.StatusNoContent {
			t.Errorf("OPTIONS %s: expected 204, got %d: %s", ep, rec.Code, rec.Body.String())
		}
	}
}

// =============================================================================
// Gemini decode errors and stream error
// =============================================================================

func TestGeminiGenerateContentSessionError(t *testing.T) {
	registry := adapter.NewRegistryFromAdapters(fakeAdapter{
		name: "gemini",
		execute: func(ctx context.Context, prompt string) (*adapter.Response, error) {
			return &adapter.Response{Error: "tool execution failed"}, nil
		},
	})
	s := NewGinServer(registry, session.NewManager(registry), "127.0.0.1", 0)

	req := httptest.NewRequest(http.MethodPost, "/gemini/v1beta/models/gemini-2.5-flash:generateContent", strings.NewReader(`{
		"contents": [{"parts": [{"text": "hello"}]}]
	}`))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	s.Router().ServeHTTP(rec, req)

	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("expected 500, got %d: %s", rec.Code, rec.Body.String())
	}
	var resp map[string]interface{}
	json.NewDecoder(rec.Body).Decode(&resp)
	errObj, _ := resp["error"].(map[string]interface{})
	if errObj["status"] != "INTERNAL" {
		t.Fatalf("expected INTERNAL error, got %v", errObj)
	}
}

func TestGeminiEmptyRequestBody(t *testing.T) {
	registry := adapter.NewRegistryFromAdapters(fakeAdapter{name: "gemini"})
	s := NewGinServer(registry, session.NewManager(registry), "127.0.0.1", 0)

	req := httptest.NewRequest(http.MethodPost, "/gemini/v1beta/models/gemini-2.5-flash:generateContent", strings.NewReader(""))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	s.Router().ServeHTTP(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400, got %d: %s", rec.Code, rec.Body.String())
	}
}

func TestGeminiInvalidJSON(t *testing.T) {
	registry := adapter.NewRegistryFromAdapters(fakeAdapter{name: "gemini"})
	s := NewGinServer(registry, session.NewManager(registry), "127.0.0.1", 0)

	req := httptest.NewRequest(http.MethodPost, "/gemini/v1beta/models/gemini-2.5-flash:generateContent", strings.NewReader(`{bad json`))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	s.Router().ServeHTTP(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400, got %d: %s", rec.Code, rec.Body.String())
	}
}

func TestGeminiEmptyPrompt(t *testing.T) {
	registry := adapter.NewRegistryFromAdapters(fakeAdapter{name: "gemini"})
	s := NewGinServer(registry, session.NewManager(registry), "127.0.0.1", 0)

	req := httptest.NewRequest(http.MethodPost, "/gemini/v1beta/models/gemini-2.5-flash:generateContent", strings.NewReader(`{"contents":[]}`))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	s.Router().ServeHTTP(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400, got %d: %s", rec.Code, rec.Body.String())
	}
}

func TestGeminiStreamErrorChunk(t *testing.T) {
	registry := adapter.NewRegistryFromAdapters(fakeAdapter{
		name: "gemini",
		stream: func(ctx context.Context, prompt string) (<-chan adapter.StreamChunk, error) {
			ch := make(chan adapter.StreamChunk, 1)
			ch <- adapter.StreamChunk{Error: "stream failure", Done: true}
			close(ch)
			return ch, nil
		},
	})
	s := NewGinServer(registry, session.NewManager(registry), "127.0.0.1", 0)

	req := httptest.NewRequest(http.MethodPost, "/gemini/v1beta/models/gemini-2.5-flash:streamGenerateContent?alt=sse", strings.NewReader(`{
		"contents": [{"parts": [{"text": "hello"}]}]
	}`))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	s.Router().ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("unexpected status %d: %s", rec.Code, rec.Body.String())
	}
	body := rec.Body.String()
	if !strings.Contains(body, "stream failure") {
		t.Fatalf("expected stream failure error in body: %s", body)
	}
	if !strings.Contains(body, "INTERNAL") {
		t.Fatalf("expected INTERNAL status in body: %s", body)
	}
}

func TestGeminiUnknownAction(t *testing.T) {
	registry := adapter.NewRegistryFromAdapters(fakeAdapter{name: "gemini"})
	s := NewGinServer(registry, session.NewManager(registry), "127.0.0.1", 0)

	req := httptest.NewRequest(http.MethodPost, "/gemini/v1beta/models/gemini-2.5-flash:someUnknownAction", strings.NewReader(`{
		"contents": [{"parts": [{"text": "hello"}]}]
	}`))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	s.Router().ServeHTTP(rec, req)

	if rec.Code != http.StatusNotFound {
		t.Fatalf("expected 404, got %d: %s", rec.Code, rec.Body.String())
	}
}

func TestGeminiSelectInstanceHeader(t *testing.T) {
	registry := adapter.NewRegistryFromAdapters(fakeAdapter{
		name: "gemini",
		execute: func(ctx context.Context, prompt string) (*adapter.Response, error) {
			return &adapter.Response{Output: "via-instance"}, nil
		},
	})
	s := NewGinServer(registry, session.NewManager(registry), "127.0.0.1", 0)

	req := httptest.NewRequest(http.MethodPost, "/gemini/v1beta/models/gemini-2.5-flash:generateContent", strings.NewReader(`{
		"contents": [{"parts": [{"text": "hello"}]}]
	}`))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Instance", "gemini")
	rec := httptest.NewRecorder()
	s.Router().ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
}

func TestGeminiSelectInstanceNotFound(t *testing.T) {
	registry := adapter.NewRegistryFromAdapters(fakeAdapter{name: "gemini"})
	s := NewGinServer(registry, session.NewManager(registry), "127.0.0.1", 0)

	req := httptest.NewRequest(http.MethodPost, "/gemini/v1beta/models/gemini-2.5-flash:generateContent", strings.NewReader(`{
		"contents": [{"parts": [{"text": "hello"}]}]
	}`))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Instance", "nonexistent")
	rec := httptest.NewRecorder()
	s.Router().ServeHTTP(rec, req)

	if rec.Code != http.StatusNotFound {
		t.Fatalf("expected 404, got %d: %s", rec.Code, rec.Body.String())
	}
}

func TestGeminiPromptTooLarge(t *testing.T) {
	registry := adapter.NewRegistryFromAdapters(fakeAdapter{name: "gemini"})
	s := NewGinServerWithOptions(registry, session.NewManager(registry), "127.0.0.1", 0, Options{MaxPromptBytes: 5})

	req := httptest.NewRequest(http.MethodPost, "/gemini/v1beta/models/gemini-2.5-flash:generateContent", strings.NewReader(`{
		"contents": [{"parts": [{"text": "this is way too long"}]}]
	}`))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	s.Router().ServeHTTP(rec, req)

	if rec.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("expected 413, got %d: %s", rec.Code, rec.Body.String())
	}
}

// =============================================================================
// Hook event store: POST with unknown fields / too large
// =============================================================================

func TestHookEventPostInvalidJSON(t *testing.T) {
	registry := adapter.NewRegistryFromAdapters(fakeAdapter{name: "fake"})
	s := NewGinServer(registry, session.NewManager(registry), "127.0.0.1", 0)

	req := httptest.NewRequest(http.MethodPost, "/api/hooks/http", strings.NewReader(`not json`))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	s.Router().ServeHTTP(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400, got %d: %s", rec.Code, rec.Body.String())
	}
}

func TestHookEventPostTooLarge(t *testing.T) {
	registry := adapter.NewRegistryFromAdapters(fakeAdapter{name: "fake"})
	s := NewGinServerWithOptions(registry, session.NewManager(registry), "127.0.0.1", 0, Options{MaxRequestBytes: 32})

	largeBody := `{"source":"test","layer":"http","phase":"request","url":"https://example.test/very-long-url-that-exceeds-limit","method":"GET","body":"` + strings.Repeat("x", 100) + `"}`

	req := httptest.NewRequest(http.MethodPost, "/api/hooks/http", strings.NewReader(largeBody))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	s.Router().ServeHTTP(rec, req)

	if rec.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("expected 413, got %d: %s", rec.Code, rec.Body.String())
	}
}

func TestHookEventAutoTimestamp(t *testing.T) {
	registry := adapter.NewRegistryFromAdapters(fakeAdapter{name: "fake"})
	s := NewGinServer(registry, session.NewManager(registry), "127.0.0.1", 0)

	body := `{"source":"test","layer":"http","phase":"request","method":"GET","url":"https://example.test/"}`
	req := httptest.NewRequest(http.MethodPost, "/api/hooks/http", strings.NewReader(body))
	rec := httptest.NewRecorder()
	s.Router().ServeHTTP(rec, req)
	if rec.Code != http.StatusNoContent {
		t.Fatalf("ingest status = %d: %s", rec.Code, rec.Body.String())
	}

	req = httptest.NewRequest(http.MethodGet, "/api/hooks/http", nil)
	rec = httptest.NewRecorder()
	s.Router().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("list status = %d: %s", rec.Code, rec.Body.String())
	}
	var events []hookHTTPEvent
	json.NewDecoder(rec.Body).Decode(&events)
	if len(events) != 1 {
		t.Fatalf("expected 1 event, got %d", len(events))
	}
	if events[0].Time.IsZero() {
		t.Fatal("time should have been auto-set")
	}
}

// =============================================================================
// AddMITMEvent
// =============================================================================

func TestAddMITMEvent(t *testing.T) {
	registry := adapter.NewRegistryFromAdapters(fakeAdapter{name: "fake"})
	s := NewGinServer(registry, session.NewManager(registry), "127.0.0.1", 0)

	s.AddMITMEvent(mitm.CapturedEvent{
		Time:      time.Now().UTC(),
		Source:    "gemini-cli",
		Layer:     "https",
		Phase:     "request",
		RequestID: "req-1",
		Method:    "POST",
		URL:       "https://example.test/api",
		Headers:   map[string]string{"Authorization": "Bearer secret"},
		Body:      "Bearer abc123",
	})

	req := httptest.NewRequest(http.MethodGet, "/api/hooks/http", nil)
	rec := httptest.NewRecorder()
	s.Router().ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("list status = %d: %s", rec.Code, rec.Body.String())
	}
	var events []hookHTTPEvent
	if err := json.NewDecoder(rec.Body).Decode(&events); err != nil {
		t.Fatalf("decode events: %v", err)
	}
	if len(events) != 1 {
		t.Fatalf("expected 1 event, got %d", len(events))
	}
	if events[0].Source != "gemini-cli" {
		t.Fatalf("unexpected source: %s", events[0].Source)
	}
	if events[0].Method != "POST" {
		t.Fatalf("unexpected method: %s", events[0].Method)
	}
	if events[0].URL != "https://example.test/api" {
		t.Fatalf("unexpected URL: %s", events[0].URL)
	}
	// AddMITMEvent stores raw data (no redaction is applied in this path).
	// Redaction only happens in ginHandlePostHookEvent for HTTP POST.
	if events[0].Body != "Bearer abc123" {
		t.Fatalf("unexpected body: %s", events[0].Body)
	}
}

// =============================================================================
// OpenAI / Anthropic tool selection edge cases
// =============================================================================

func TestOpenAIInstanceNotFound(t *testing.T) {
	registry := adapter.NewRegistryFromAdapters(fakeAdapter{name: "openai"})
	s := NewGinServerWithOptions(registry, session.NewManager(registry), "127.0.0.1", 0, Options{AuthToken: "test-key"})

	body := `{"model":"gpt-4.1","messages":[{"role":"user","content":"hi"}]}`
	req := httptest.NewRequest(http.MethodPost, "/openai/v1/chat/completions", strings.NewReader(body))
	req.Header.Set("Authorization", "Bearer test-key")
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Instance", "nonexistent")
	rec := httptest.NewRecorder()
	s.Router().ServeHTTP(rec, req)

	if rec.Code != http.StatusNotFound {
		t.Fatalf("expected 404, got %d: %s", rec.Code, rec.Body.String())
	}
}

func TestOpenAIInstanceUnavailable(t *testing.T) {
	registry := adapter.NewRegistryFromAdapters(unavailableAdapter{fakeAdapter{name: "openai"}})
	s := NewGinServerWithOptions(registry, session.NewManager(registry), "127.0.0.1", 0, Options{AuthToken: "test-key"})

	body := `{"model":"gpt-4.1","messages":[{"role":"user","content":"hi"}]}`
	req := httptest.NewRequest(http.MethodPost, "/openai/v1/chat/completions", strings.NewReader(body))
	req.Header.Set("Authorization", "Bearer test-key")
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Instance", "openai")
	rec := httptest.NewRecorder()
	s.Router().ServeHTTP(rec, req)

	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("expected 503, got %d: %s", rec.Code, rec.Body.String())
	}
}

func TestOpenAINoMatchingServiceForModel(t *testing.T) {
	registry := adapter.NewRegistryFromAdapters(fakeAdapter{name: "unknown-tool"})
	s := NewGinServerWithOptions(registry, session.NewManager(registry), "127.0.0.1", 0, Options{AuthToken: "test-key"})

	body := `{"model":"gpt-4.1","messages":[{"role":"user","content":"hi"}]}`
	req := httptest.NewRequest(http.MethodPost, "/openai/v1/chat/completions", strings.NewReader(body))
	req.Header.Set("Authorization", "Bearer test-key")
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	s.Router().ServeHTTP(rec, req)

	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("expected 503, got %d: %s", rec.Code, rec.Body.String())
	}
}

func TestOpenAIStreamError(t *testing.T) {
	registry := adapter.NewRegistryFromAdapters(fakeAdapter{
		name: "openai",
		stream: func(ctx context.Context, prompt string) (<-chan adapter.StreamChunk, error) {
			ch := make(chan adapter.StreamChunk, 2)
			ch <- adapter.StreamChunk{Error: "stream broke", Done: true}
			close(ch)
			return ch, nil
		},
	})
	s := NewGinServerWithOptions(registry, session.NewManager(registry), "127.0.0.1", 0, Options{AuthToken: "test-key"})

	body := `{"model":"gpt-4.1","messages":[{"role":"user","content":"hi"}],"stream":true}`
	req := httptest.NewRequest(http.MethodPost, "/openai/v1/chat/completions", strings.NewReader(body))
	req.Header.Set("Authorization", "Bearer test-key")
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	s.Router().ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	body2 := rec.Body.String()
	if !strings.Contains(body2, "stream broke") {
		t.Fatalf("missing stream error in: %s", body2)
	}
}

func TestOpenAIStreamAdapterError(t *testing.T) {
	registry := adapter.NewRegistryFromAdapters(fakeAdapter{
		name: "openai",
		stream: func(ctx context.Context, prompt string) (<-chan adapter.StreamChunk, error) {
			return nil, context.DeadlineExceeded
		},
	})
	s := NewGinServerWithOptions(registry, session.NewManager(registry), "127.0.0.1", 0, Options{AuthToken: "test-key"})

	body := `{"model":"gpt-4.1","messages":[{"role":"user","content":"hi"}],"stream":true}`
	req := httptest.NewRequest(http.MethodPost, "/openai/v1/chat/completions", strings.NewReader(body))
	req.Header.Set("Authorization", "Bearer test-key")
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	s.Router().ServeHTTP(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400, got %d: %s", rec.Code, rec.Body.String())
	}
}

func TestAnthropicStreamError(t *testing.T) {
	registry := adapter.NewRegistryFromAdapters(fakeAdapter{
		name: "claude",
		stream: func(ctx context.Context, prompt string) (<-chan adapter.StreamChunk, error) {
			ch := make(chan adapter.StreamChunk, 2)
			ch <- adapter.StreamChunk{Error: "anthropic stream error", Done: true}
			close(ch)
			return ch, nil
		},
	})
	s := NewGinServerWithOptions(registry, session.NewManager(registry), "127.0.0.1", 0, Options{AuthToken: "test-key"})

	body := `{"model":"claude-sonnet-4","max_tokens":10,"messages":[{"role":"user","content":"hi"}],"stream":true}`
	req := httptest.NewRequest(http.MethodPost, "/anthropic/v1/messages", strings.NewReader(body))
	req.Header.Set("x-api-key", "test-key")
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	s.Router().ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	body2 := rec.Body.String()
	if !strings.Contains(body2, "anthropic stream error") {
		t.Fatalf("missing stream error in: %s", body2)
	}
}

func TestAnthropicStreamAdapterError(t *testing.T) {
	registry := adapter.NewRegistryFromAdapters(fakeAdapter{
		name: "claude",
		stream: func(ctx context.Context, prompt string) (<-chan adapter.StreamChunk, error) {
			return nil, context.DeadlineExceeded
		},
	})
	s := NewGinServerWithOptions(registry, session.NewManager(registry), "127.0.0.1", 0, Options{AuthToken: "test-key"})

	body := `{"model":"claude-sonnet-4","max_tokens":10,"messages":[{"role":"user","content":"hi"}],"stream":true}`
	req := httptest.NewRequest(http.MethodPost, "/anthropic/v1/messages", strings.NewReader(body))
	req.Header.Set("x-api-key", "test-key")
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	s.Router().ServeHTTP(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400, got %d: %s", rec.Code, rec.Body.String())
	}
}

// =============================================================================
// OpenAI / Anthropic unary error cases
// =============================================================================

func TestOpenAIUnarySessionError(t *testing.T) {
	registry := adapter.NewRegistryFromAdapters(fakeAdapter{
		name: "openai",
		execute: func(ctx context.Context, prompt string) (*adapter.Response, error) {
			return &adapter.Response{Error: "execution failed"}, nil
		},
	})
	s := NewGinServerWithOptions(registry, session.NewManager(registry), "127.0.0.1", 0, Options{AuthToken: "test-key"})

	body := `{"model":"gpt-4.1","messages":[{"role":"user","content":"hi"}]}`
	req := httptest.NewRequest(http.MethodPost, "/openai/v1/chat/completions", strings.NewReader(body))
	req.Header.Set("Authorization", "Bearer test-key")
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	s.Router().ServeHTTP(rec, req)

	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("expected 500, got %d: %s", rec.Code, rec.Body.String())
	}
}

func TestAnthropicUnarySessionError(t *testing.T) {
	registry := adapter.NewRegistryFromAdapters(fakeAdapter{
		name: "claude",
		execute: func(ctx context.Context, prompt string) (*adapter.Response, error) {
			return &adapter.Response{Error: "execution failed"}, nil
		},
	})
	s := NewGinServerWithOptions(registry, session.NewManager(registry), "127.0.0.1", 0, Options{AuthToken: "test-key"})

	body := `{"model":"claude-sonnet-4","max_tokens":10,"messages":[{"role":"user","content":"hi"}]}`
	req := httptest.NewRequest(http.MethodPost, "/anthropic/v1/messages", strings.NewReader(body))
	req.Header.Set("x-api-key", "test-key")
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	s.Router().ServeHTTP(rec, req)

	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("expected 500, got %d: %s", rec.Code, rec.Body.String())
	}
}

// =============================================================================
// parseGeminiPath additional coverage
// =============================================================================

func TestParseGeminiPathVariants(t *testing.T) {
	tests := []struct {
		path string
		ok   bool
	}{
		{"/gemini/v1/models/gemini:generateContent", true},
		{"/gemini/v1beta/models/gemini:streamGenerateContent", true},
		{"/gemini/v1/models/invalid", false},
		{"/gemini/v1/models/:generateContent", false},
		{"/gemini/v1/models/gemini:", false},
		{"/gemini/v2/models/gemini:generateContent", false},
		{"/gemini/models/gemini:generateContent", false},
		{"/other/v1/models/gemini:generateContent", false},
		{"/gemini/v1/other/gemini:generateContent", false},
	}

	for _, tt := range tests {
		t.Run(tt.path, func(t *testing.T) {
			_, _, ok := parseGeminiPath(tt.path)
			if ok != tt.ok {
				t.Fatalf("parseGeminiPath(%q) ok = %v, want %v", tt.path, ok, tt.ok)
			}
		})
	}
}

// =============================================================================
// Hook event with unknown JSON field
// =============================================================================

func TestHookEventPostUnknownField(t *testing.T) {
	registry := adapter.NewRegistryFromAdapters(fakeAdapter{name: "fake"})
	s := NewGinServer(registry, session.NewManager(registry), "127.0.0.1", 0)

	body := `{"source":"test","unknown_field":"should fail"}`
	req := httptest.NewRequest(http.MethodPost, "/api/hooks/http", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	s.Router().ServeHTTP(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for unknown field, got %d: %s", rec.Code, rec.Body.String())
	}
}

// =============================================================================
// OpenAI / Anthropic empty messages
// =============================================================================

func TestOpenAIEmptyMessages(t *testing.T) {
	registry := adapter.NewRegistryFromAdapters(fakeAdapter{name: "openai"})
	s := NewGinServerWithOptions(registry, session.NewManager(registry), "127.0.0.1", 0, Options{AuthToken: "test-key"})

	body := `{"model":"gpt-4.1","messages":[]}`
	req := httptest.NewRequest(http.MethodPost, "/openai/v1/chat/completions", strings.NewReader(body))
	req.Header.Set("Authorization", "Bearer test-key")
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	s.Router().ServeHTTP(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400, got %d: %s", rec.Code, rec.Body.String())
	}
}

func TestAnthropicEmptyMessages(t *testing.T) {
	registry := adapter.NewRegistryFromAdapters(fakeAdapter{name: "claude"})
	s := NewGinServerWithOptions(registry, session.NewManager(registry), "127.0.0.1", 0, Options{AuthToken: "test-key"})

	body := `{"model":"claude-sonnet-4","max_tokens":10,"messages":[]}`
	req := httptest.NewRequest(http.MethodPost, "/anthropic/v1/messages", strings.NewReader(body))
	req.Header.Set("x-api-key", "test-key")
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	s.Router().ServeHTTP(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400, got %d: %s", rec.Code, rec.Body.String())
	}
}

// =============================================================================
// OpenAI / Anthropic body too large
// =============================================================================

func TestOpenAIBodyTooLarge(t *testing.T) {
	registry := adapter.NewRegistryFromAdapters(fakeAdapter{name: "openai"})
	s := NewGinServerWithOptions(registry, session.NewManager(registry), "127.0.0.1", 0, Options{
		AuthToken:       "test-key",
		MaxRequestBytes: 32,
	})

	body := `{"model":"gpt-4.1","messages":[{"role":"user","content":"` + strings.Repeat("x", 100) + `"}]}`
	req := httptest.NewRequest(http.MethodPost, "/openai/v1/chat/completions", strings.NewReader(body))
	req.Header.Set("Authorization", "Bearer test-key")
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	s.Router().ServeHTTP(rec, req)

	if rec.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("expected 413, got %d: %s", rec.Code, rec.Body.String())
	}
}

func TestAnthropicBodyTooLarge(t *testing.T) {
	registry := adapter.NewRegistryFromAdapters(fakeAdapter{name: "claude"})
	s := NewGinServerWithOptions(registry, session.NewManager(registry), "127.0.0.1", 0, Options{
		AuthToken:       "test-key",
		MaxRequestBytes: 32,
	})

	body := `{"model":"claude-sonnet-4","max_tokens":10,"messages":[{"role":"user","content":"` + strings.Repeat("x", 100) + `"}]}`
	req := httptest.NewRequest(http.MethodPost, "/anthropic/v1/messages", strings.NewReader(body))
	req.Header.Set("x-api-key", "test-key")
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	s.Router().ServeHTTP(rec, req)

	if rec.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("expected 413, got %d: %s", rec.Code, rec.Body.String())
	}
}

// =============================================================================
// Auth: various header methods
// =============================================================================

func TestAuthWithXGoogAPIKeyHeader(t *testing.T) {
	registry := adapter.NewRegistryFromAdapters(fakeAdapter{
		name: "fake",
		execute: func(ctx context.Context, prompt string) (*adapter.Response, error) {
			return &adapter.Response{Output: "ok"}, nil
		},
	})
	s := NewGinServerWithOptions(registry, session.NewManager(registry), "127.0.0.1", 0, Options{AuthToken: "secret"})

	req := httptest.NewRequest(http.MethodPost, "/api/run", strings.NewReader(`{"tool":"fake","prompt":"hello"}`))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("x-goog-api-key", "secret")
	rec := httptest.NewRecorder()
	s.Router().ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 with x-goog-api-key, got %d: %s", rec.Code, rec.Body.String())
	}
}

func TestAuthWithXAPIKeyHeader(t *testing.T) {
	registry := adapter.NewRegistryFromAdapters(fakeAdapter{
		name: "fake",
		execute: func(ctx context.Context, prompt string) (*adapter.Response, error) {
			return &adapter.Response{Output: "ok"}, nil
		},
	})
	s := NewGinServerWithOptions(registry, session.NewManager(registry), "127.0.0.1", 0, Options{AuthToken: "secret"})

	req := httptest.NewRequest(http.MethodPost, "/api/run", strings.NewReader(`{"tool":"fake","prompt":"hello"}`))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("x-api-key", "secret")
	rec := httptest.NewRecorder()
	s.Router().ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 with x-api-key, got %d: %s", rec.Code, rec.Body.String())
	}
}

func TestAuthWithInvalidBearerToken(t *testing.T) {
	registry := adapter.NewRegistryFromAdapters(fakeAdapter{name: "fake"})
	s := NewGinServerWithOptions(registry, session.NewManager(registry), "127.0.0.1", 0, Options{AuthToken: "secret"})

	req := httptest.NewRequest(http.MethodPost, "/api/run", strings.NewReader(`{"tool":"fake","prompt":"hello"}`))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer wrong-token")
	rec := httptest.NewRecorder()
	s.Router().ServeHTTP(rec, req)

	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401, got %d: %s", rec.Code, rec.Body.String())
	}
	var resp errorResponse
	json.NewDecoder(rec.Body).Decode(&resp)
	if resp.Code != "invalid_bearer_token" {
		t.Fatalf("expected invalid_bearer_token code, got %q", resp.Code)
	}
}

func TestAuthMissingBearerPrefix(t *testing.T) {
	registry := adapter.NewRegistryFromAdapters(fakeAdapter{name: "fake"})
	s := NewGinServerWithOptions(registry, session.NewManager(registry), "127.0.0.1", 0, Options{AuthToken: "secret"})

	req := httptest.NewRequest(http.MethodPost, "/api/run", strings.NewReader(`{"tool":"fake","prompt":"hello"}`))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Token secret")
	rec := httptest.NewRecorder()
	s.Router().ServeHTTP(rec, req)

	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401, got %d: %s", rec.Code, rec.Body.String())
	}
	var resp errorResponse
	json.NewDecoder(rec.Body).Decode(&resp)
	if resp.Code != "missing_bearer_token" {
		t.Fatalf("expected missing_bearer_token, got %q", resp.Code)
	}
}

// =============================================================================
// redactHookHeaderValue: nested structures
// =============================================================================

func TestRedactHookHeadersNested(t *testing.T) {
	input := `{"level1":{"authorization":"secret-val","safe":"ok","nested":{"cookie":"secret-cookie"}}}`
	result := redactHookHeaders(json.RawMessage(input))
	resultStr := string(result)
	if strings.Contains(resultStr, "secret-val") {
		t.Fatalf("nested authorization not redacted: %s", resultStr)
	}
	if strings.Contains(resultStr, "secret-cookie") {
		t.Fatalf("deeply nested cookie not redacted: %s", resultStr)
	}
	if !strings.Contains(resultStr, "ok") {
		t.Fatalf("safe value was incorrectly removed: %s", resultStr)
	}
}

func TestRedactHookHeadersArray(t *testing.T) {
	input := `[{"Authorization":"secret1"},{"Authorization":"secret2"}]`
	result := redactHookHeaders(json.RawMessage(input))
	resultStr := string(result)
	if strings.Contains(resultStr, "secret1") || strings.Contains(resultStr, "secret2") {
		t.Fatalf("array values not redacted: %s", resultStr)
	}
}

func TestRedactHookHeadersInvalidJSON(t *testing.T) {
	input := `not valid json`
	result := redactHookHeaders(json.RawMessage(input))
	if string(result) != input {
		t.Fatalf("invalid JSON should be returned as-is, got: %s", string(result))
	}
}

func TestRedactHookHeadersEmpty(t *testing.T) {
	result := redactHookHeaders(nil)
	if result != nil {
		t.Fatalf("nil input should return nil, got: %s", string(result))
	}
	result = redactHookHeaders(json.RawMessage{})
	if len(result) != 0 {
		t.Fatalf("empty input should return empty, got: %s", string(result))
	}
}

// =============================================================================
// redactHookBody patterns
// =============================================================================

func TestRedactHookBodyURLParams(t *testing.T) {
	body := `access_token=tok-secret&refresh_token=refresh-secret&other=normal`
	result := redactHookBody(body)
	if strings.Contains(result, "tok-secret") || strings.Contains(result, "refresh-secret") {
		t.Fatalf("URL param secrets not redacted: %s", result)
	}
	if !strings.Contains(result, "normal") {
		t.Fatalf("normal param was incorrectly removed: %s", result)
	}
}

// =============================================================================
// newHookEventStore edge case
// =============================================================================

func TestNewHookEventStoreZeroLimit(t *testing.T) {
	store := newHookEventStore(0)
	if store.limit != 1000 {
		t.Fatalf("expected default limit 1000, got %d", store.limit)
	}
}

// =============================================================================
// Gemini concurrent run slot full
// =============================================================================

func TestGeminiConcurrentRunSlotFull(t *testing.T) {
	release := make(chan struct{})
	started := make(chan struct{})
	registry := adapter.NewRegistryFromAdapters(fakeAdapter{
		name: "gemini",
		execute: func(ctx context.Context, prompt string) (*adapter.Response, error) {
			close(started)
			<-release
			return &adapter.Response{Output: "ok"}, nil
		},
	})
	s := NewGinServerWithOptions(registry, session.NewManager(registry), "127.0.0.1", 0, Options{MaxConcurrentRuns: 1})

	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		req := httptest.NewRequest(http.MethodPost, "/gemini/v1beta/models/gemini:generateContent", strings.NewReader(`{
			"contents": [{"parts": [{"text": "hello"}]}]
		}`))
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		s.Router().ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Errorf("first gemini request status = %d: %s", rec.Code, rec.Body.String())
		}
	}()

	<-started
	req := httptest.NewRequest(http.MethodPost, "/gemini/v1beta/models/gemini:generateContent", strings.NewReader(`{
		"contents": [{"parts": [{"text": "hello2"}]}]
	}`))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	s.Router().ServeHTTP(rec, req)
	if rec.Code != http.StatusTooManyRequests {
		t.Fatalf("expected 429, got %d: %s", rec.Code, rec.Body.String())
	}

	close(release)
	wg.Wait()
}

// =============================================================================
// Gemini: unavailable instance via header
// =============================================================================

func TestGeminiUnavailableInstance(t *testing.T) {
	registry := adapter.NewRegistryFromAdapters(unavailableAdapter{fakeAdapter{name: "gemini"}})
	s := NewGinServer(registry, session.NewManager(registry), "127.0.0.1", 0)

	req := httptest.NewRequest(http.MethodPost, "/gemini/v1beta/models/gemini-2.5-flash:generateContent", strings.NewReader(`{
		"contents": [{"parts": [{"text": "hello"}]}]
	}`))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Instance", "gemini")
	rec := httptest.NewRecorder()
	s.Router().ServeHTTP(rec, req)

	if rec.Code != http.StatusNotFound {
		t.Fatalf("expected 404, got %d: %s", rec.Code, rec.Body.String())
	}
}

// =============================================================================
// Gemini: body too large
// =============================================================================

func TestGeminiBodyTooLarge(t *testing.T) {
	registry := adapter.NewRegistryFromAdapters(fakeAdapter{name: "gemini"})
	s := NewGinServerWithOptions(registry, session.NewManager(registry), "127.0.0.1", 0, Options{MaxRequestBytes: 32})

	body := `{"contents": [{"parts": [{"text": "` + strings.Repeat("x", 100) + `"}]}]}`
	req := httptest.NewRequest(http.MethodPost, "/gemini/v1beta/models/gemini-2.5-flash:generateContent", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	s.Router().ServeHTTP(rec, req)

	if rec.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("expected 413, got %d: %s", rec.Code, rec.Body.String())
	}
}

// =============================================================================
// Gemini: no available sidecar tool
// =============================================================================

func TestGeminiNoAvailableTool(t *testing.T) {
	registry := adapter.NewRegistryFromAdapters(unavailableAdapter{fakeAdapter{name: "gemini"}})
	s := NewGinServer(registry, session.NewManager(registry), "127.0.0.1", 0)

	req := httptest.NewRequest(http.MethodPost, "/gemini/v1beta/models/gemini-2.5-flash:generateContent", strings.NewReader(`{
		"contents": [{"parts": [{"text": "hello"}]}]
	}`))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	s.Router().ServeHTTP(rec, req)

	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("expected 503, got %d: %s", rec.Code, rec.Body.String())
	}
}

// =============================================================================
// CORS: IPv6 loopback allowed
// =============================================================================

func TestIPv6LocalhostOriginAllowed(t *testing.T) {
	registry := adapter.NewRegistryFromAdapters(fakeAdapter{name: "fake"})
	s := NewGinServer(registry, session.NewManager(registry), "127.0.0.1", 0)

	req := httptest.NewRequest(http.MethodGet, "/health", nil)
	req.Header.Set("Origin", "http://[::1]:8080")
	rec := httptest.NewRecorder()
	s.Router().ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 for IPv6 localhost origin, got %d: %s", rec.Code, rec.Body.String())
	}
	if got := rec.Header().Get("Access-Control-Allow-Origin"); got != "http://[::1]:8080" {
		t.Fatalf("CORS origin = %q, want http://[::1]:8080", got)
	}
}

// =============================================================================
// Health endpoint should not require auth
// =============================================================================

func TestHealthEndpointNoAuthRequired(t *testing.T) {
	registry := adapter.NewRegistryFromAdapters(fakeAdapter{name: "fake"})
	s := NewGinServerWithOptions(registry, session.NewManager(registry), "127.0.0.1", 0, Options{AuthToken: "secret"})

	req := httptest.NewRequest(http.MethodGet, "/health", nil)
	rec := httptest.NewRecorder()
	s.Router().ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 for health without auth, got %d: %s", rec.Code, rec.Body.String())
	}
}

// =============================================================================
// Gemini: invalid base64 in inline data
// =============================================================================

func TestGeminiInvalidBase64InlineData(t *testing.T) {
	registry := adapter.NewRegistryFromAdapters(fakeAdapter{name: "gemini"})
	s := NewGinServer(registry, session.NewManager(registry), "127.0.0.1", 0)

	req := httptest.NewRequest(http.MethodPost, "/gemini/v1beta/models/gemini-2.5-flash:generateContent", strings.NewReader(`{
		"contents": [{"parts": [{"inlineData": {"mimeType": "image/png", "data": "!!!invalid-base64!!!"}}]}]
	}`))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	s.Router().ServeHTTP(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400, got %d: %s", rec.Code, rec.Body.String())
	}
}

// =============================================================================
// OpenAI stream with empty text chunks
// =============================================================================

func TestOpenAIStreamEmptyTextChunks(t *testing.T) {
	registry := adapter.NewRegistryFromAdapters(fakeAdapter{
		name: "openai",
		stream: func(ctx context.Context, prompt string) (<-chan adapter.StreamChunk, error) {
			ch := make(chan adapter.StreamChunk, 4)
			ch <- adapter.StreamChunk{Text: ""}
			ch <- adapter.StreamChunk{Text: "content"}
			ch <- adapter.StreamChunk{Text: ""}
			ch <- adapter.StreamChunk{Done: true}
			close(ch)
			return ch, nil
		},
	})
	s := NewGinServerWithOptions(registry, session.NewManager(registry), "127.0.0.1", 0, Options{AuthToken: "test-key"})

	body := `{"model":"gpt-4.1","messages":[{"role":"user","content":"hi"}],"stream":true}`
	req := httptest.NewRequest(http.MethodPost, "/openai/v1/chat/completions", strings.NewReader(body))
	req.Header.Set("Authorization", "Bearer test-key")
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	s.Router().ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	result := rec.Body.String()
	if !strings.Contains(result, "content") {
		t.Fatalf("missing content in: %s", result)
	}
	if !strings.Contains(result, "[DONE]") {
		t.Fatalf("missing [DONE] in: %s", result)
	}
}
