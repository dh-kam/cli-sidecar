package server

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/Bhattisahb121/cli-sidecar/internal/adapter"
	"github.com/Bhattisahb121/cli-sidecar/internal/session"
)

type fakeAdapter struct {
	name    string
	execute func(context.Context, string) (*adapter.Response, error)
	stream  func(context.Context, string) (<-chan adapter.StreamChunk, error)
}

func (f fakeAdapter) Name() string { return f.name }

func (f fakeAdapter) Execute(ctx context.Context, prompt string) (*adapter.Response, error) {
	return f.execute(ctx, prompt)
}

func (f fakeAdapter) Stream(ctx context.Context, prompt string) (<-chan adapter.StreamChunk, error) {
	return f.stream(ctx, prompt)
}

func (f fakeAdapter) Available() bool { return true }

type unavailableAdapter struct {
	fakeAdapter
}

func (a unavailableAdapter) Available() bool { return false }

func TestHandleRun(t *testing.T) {
	registry := adapter.NewRegistryFromAdapters(fakeAdapter{
		name: "fake",
		execute: func(ctx context.Context, prompt string) (*adapter.Response, error) {
			return &adapter.Response{Output: "ran: " + prompt}, nil
		},
	})
	s := New(registry, session.NewManager(registry), "127.0.0.1", 0)

	req := httptest.NewRequest(http.MethodPost, "/api/run", strings.NewReader(`{"tool":"fake","prompt":"hello"}`))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()

	s.httpServer.Handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("unexpected status %d: %s", rec.Code, rec.Body.String())
	}

	var resp runResponse
	if err := json.NewDecoder(rec.Body).Decode(&resp); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if resp.Tool != "fake" || resp.Output != "ran: hello" || resp.Error != "" {
		t.Fatalf("unexpected response: %+v", resp)
	}
}

func TestHTTPHookEventsIngestListAndClear(t *testing.T) {
	registry := adapter.NewRegistryFromAdapters(fakeAdapter{name: "fake"})
	s := NewWithOptions(registry, session.NewManager(registry), "127.0.0.1", 0, Options{MaxHookEvents: 2})

	for _, body := range []string{
		`{"source":"gemini-cli","layer":"fetch","phase":"request","request_id":"1","method":"POST","url":"https://example.test/one"}`,
		`{"source":"gemini-cli","layer":"fetch","phase":"response","request_id":"1","status":200}`,
		`{"source":"gemini-cli","layer":"https","phase":"request","request_id":"2","method":"GET","url":"https://example.test/two"}`,
	} {
		req := httptest.NewRequest(http.MethodPost, "/api/hooks/http", strings.NewReader(body))
		rec := httptest.NewRecorder()
		s.httpServer.Handler.ServeHTTP(rec, req)
		if rec.Code != http.StatusNoContent {
			t.Fatalf("ingest status = %d: %s", rec.Code, rec.Body.String())
		}
	}

	req := httptest.NewRequest(http.MethodGet, "/api/hooks/http", nil)
	rec := httptest.NewRecorder()
	s.httpServer.Handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("list status = %d: %s", rec.Code, rec.Body.String())
	}
	var events []hookHTTPEvent
	if err := json.NewDecoder(rec.Body).Decode(&events); err != nil {
		t.Fatalf("decode events: %v", err)
	}
	if len(events) != 2 || events[0].Phase != "response" || events[1].RequestID != "2" {
		t.Fatalf("unexpected retained events: %+v", events)
	}

	req = httptest.NewRequest(http.MethodDelete, "/api/hooks/http", nil)
	rec = httptest.NewRecorder()
	s.httpServer.Handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("clear status = %d: %s", rec.Code, rec.Body.String())
	}
	req = httptest.NewRequest(http.MethodGet, "/api/hooks/http", nil)
	rec = httptest.NewRecorder()
	s.httpServer.Handler.ServeHTTP(rec, req)
	if rec.Body.String() != "[]\n" {
		t.Fatalf("events were not cleared: %s", rec.Body.String())
	}
}

func TestHTTPHookEventsAreRedactedBySidecar(t *testing.T) {
	registry := adapter.NewRegistryFromAdapters(fakeAdapter{name: "fake"})
	s := New(registry, session.NewManager(registry), "127.0.0.1", 0)

	body := `{
		"source":"gemini-cli",
		"layer":"fetch",
		"phase":"request",
		"request_id":"secret",
		"method":"POST",
		"url":"https://generativelanguage.googleapis.com/v1beta/models/gemini:generateContent",
		"headers":{
			"Authorization":"Bearer abc.secret",
			"x-goog-api-key":"api-secret",
			"content-type":"application/json"
		},
		"body":"{\"access_token\":\"token-secret\",\"text\":\"hello\",\"nested\":\"Bearer another.secret\"}"
	}`
	req := httptest.NewRequest(http.MethodPost, "/api/hooks/http", strings.NewReader(body))
	rec := httptest.NewRecorder()
	s.httpServer.Handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusNoContent {
		t.Fatalf("ingest status = %d: %s", rec.Code, rec.Body.String())
	}

	req = httptest.NewRequest(http.MethodGet, "/api/hooks/http", nil)
	rec = httptest.NewRecorder()
	s.httpServer.Handler.ServeHTTP(rec, req)

	if leaked := rec.Body.String(); strings.Contains(leaked, "abc.secret") || strings.Contains(leaked, "api-secret") || strings.Contains(leaked, "token-secret") || strings.Contains(leaked, "another.secret") {
		t.Fatalf("hook event leaked sensitive data: %s", leaked)
	}
	if !strings.Contains(rec.Body.String(), "redacted") {
		t.Fatalf("hook event did not include redaction marker: %s", rec.Body.String())
	}
}

func TestHandleStream(t *testing.T) {
	registry := adapter.NewRegistryFromAdapters(fakeAdapter{
		name: "fake",
		stream: func(ctx context.Context, prompt string) (<-chan adapter.StreamChunk, error) {
			ch := make(chan adapter.StreamChunk, 2)
			ch <- adapter.StreamChunk{Text: "hello\n"}
			ch <- adapter.StreamChunk{Done: true}
			close(ch)
			return ch, nil
		},
	})
	s := New(registry, session.NewManager(registry), "127.0.0.1", 0)

	req := httptest.NewRequest(http.MethodPost, "/api/stream", strings.NewReader(`{"tool":"fake","prompt":"hello"}`))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()

	s.httpServer.Handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("unexpected status %d: %s", rec.Code, rec.Body.String())
	}
	if ct := rec.Header().Get("Content-Type"); ct != "text/event-stream" {
		t.Fatalf("unexpected content type: %q", ct)
	}
	body := rec.Body.String()
	for _, want := range []string{
		"event: session\n",
		"event: token\ndata: {\"text\":\"hello\\n\"}\n\n",
		"event: done\ndata: complete\n\n",
	} {
		if !strings.Contains(body, want) {
			t.Fatalf("stream body missing %q:\n%s", want, body)
		}
	}
}

func TestSessionEndpoints(t *testing.T) {
	registry := adapter.NewRegistryFromAdapters(fakeAdapter{
		name: "fake",
		execute: func(ctx context.Context, prompt string) (*adapter.Response, error) {
			return &adapter.Response{Output: prompt}, nil
		},
	})
	s := New(registry, session.NewManager(registry), "127.0.0.1", 0)

	req := httptest.NewRequest(http.MethodPost, "/api/run", strings.NewReader(`{"tool":"fake","prompt":"hello"}`))
	rec := httptest.NewRecorder()
	s.httpServer.Handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("run status = %d: %s", rec.Code, rec.Body.String())
	}

	var runResp runResponse
	if err := json.NewDecoder(rec.Body).Decode(&runResp); err != nil {
		t.Fatalf("decode run response: %v", err)
	}

	req = httptest.NewRequest(http.MethodGet, "/api/sessions", nil)
	rec = httptest.NewRecorder()
	s.httpServer.Handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("list status = %d: %s", rec.Code, rec.Body.String())
	}

	var sessions []session.Session
	if err := json.NewDecoder(rec.Body).Decode(&sessions); err != nil {
		t.Fatalf("decode sessions: %v", err)
	}
	if len(sessions) != 1 || sessions[0].ID != runResp.SessionID {
		t.Fatalf("unexpected sessions: %+v", sessions)
	}

	req = httptest.NewRequest(http.MethodGet, "/api/sessions/"+runResp.SessionID, nil)
	rec = httptest.NewRecorder()
	s.httpServer.Handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("get status = %d: %s", rec.Code, rec.Body.String())
	}

	req = httptest.NewRequest(http.MethodPost, "/api/sessions/"+runResp.SessionID+"/cancel", nil)
	rec = httptest.NewRecorder()
	s.httpServer.Handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("cancel status = %d: %s", rec.Code, rec.Body.String())
	}

	req = httptest.NewRequest(http.MethodDelete, "/api/sessions/"+runResp.SessionID, nil)
	rec = httptest.NewRecorder()
	s.httpServer.Handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("delete status = %d: %s", rec.Code, rec.Body.String())
	}

	req = httptest.NewRequest(http.MethodGet, "/api/sessions/"+runResp.SessionID, nil)
	rec = httptest.NewRecorder()
	s.httpServer.Handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("get deleted status = %d: %s", rec.Code, rec.Body.String())
	}
}

func TestUnknownToolErrorCode(t *testing.T) {
	registry := adapter.NewRegistryFromAdapters(fakeAdapter{name: "fake"})
	s := New(registry, session.NewManager(registry), "127.0.0.1", 0)

	req := httptest.NewRequest(http.MethodPost, "/api/run", strings.NewReader(`{"tool":"missing","prompt":"hello"}`))
	rec := httptest.NewRecorder()
	s.httpServer.Handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusNotFound {
		t.Fatalf("expected not found, got %d", rec.Code)
	}
	var resp errorResponse
	if err := json.NewDecoder(rec.Body).Decode(&resp); err != nil {
		t.Fatalf("decode error response: %v", err)
	}
	if resp.Code != "unknown_tool" {
		t.Fatalf("unexpected error response: %+v", resp)
	}
}

func TestUnavailableToolErrorCode(t *testing.T) {
	registry := adapter.NewRegistryFromAdapters(unavailableAdapter{fakeAdapter{name: "fake"}})
	s := New(registry, session.NewManager(registry), "127.0.0.1", 0)

	req := httptest.NewRequest(http.MethodPost, "/api/run", strings.NewReader(`{"tool":"fake","prompt":"hello"}`))
	rec := httptest.NewRecorder()
	s.httpServer.Handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("expected service unavailable, got %d", rec.Code)
	}
	var resp errorResponse
	if err := json.NewDecoder(rec.Body).Decode(&resp); err != nil {
		t.Fatalf("decode error response: %v", err)
	}
	if resp.Code != "tool_unavailable" {
		t.Fatalf("unexpected error response: %+v", resp)
	}
}

func TestLocalOriginPreflight(t *testing.T) {
	registry := adapter.NewRegistryFromAdapters(fakeAdapter{name: "fake"})
	s := New(registry, session.NewManager(registry), "127.0.0.1", 0)

	req := httptest.NewRequest(http.MethodOptions, "/api/run", nil)
	req.Header.Set("Origin", "http://localhost:3000")
	rec := httptest.NewRecorder()
	s.httpServer.Handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusNoContent {
		t.Fatalf("expected no content, got %d", rec.Code)
	}
	if got := rec.Header().Get("Access-Control-Allow-Origin"); got != "http://localhost:3000" {
		t.Fatalf("unexpected CORS origin: %q", got)
	}
	if got := rec.Header().Get("Access-Control-Allow-Headers"); !strings.Contains(got, "Authorization") {
		t.Fatalf("CORS headers do not allow Authorization: %q", got)
	}
}

func TestRejectsNonLocalBrowserOrigin(t *testing.T) {
	registry := adapter.NewRegistryFromAdapters(fakeAdapter{name: "fake"})
	s := New(registry, session.NewManager(registry), "127.0.0.1", 0)

	req := httptest.NewRequest(http.MethodGet, "/health", nil)
	req.Header.Set("Origin", "https://example.com")
	rec := httptest.NewRecorder()

	s.httpServer.Handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected forbidden for non-local origin, got %d", rec.Code)
	}
}

func TestStructuredErrorResponse(t *testing.T) {
	registry := adapter.NewRegistryFromAdapters(fakeAdapter{name: "fake"})
	s := New(registry, session.NewManager(registry), "127.0.0.1", 0)

	req := httptest.NewRequest(http.MethodPost, "/api/run", strings.NewReader(`{"tool":"fake"}`))
	rec := httptest.NewRecorder()

	s.httpServer.Handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected bad request, got %d", rec.Code)
	}

	var resp errorResponse
	if err := json.NewDecoder(rec.Body).Decode(&resp); err != nil {
		t.Fatalf("decode error response: %v", err)
	}
	if resp.Code != "missing_required_field" || resp.Status != http.StatusBadRequest || resp.Error == "" {
		t.Fatalf("unexpected error response: %+v", resp)
	}
}

func TestRequiresBearerTokenWhenConfigured(t *testing.T) {
	registry := adapter.NewRegistryFromAdapters(fakeAdapter{
		name: "fake",
		execute: func(ctx context.Context, prompt string) (*adapter.Response, error) {
			return &adapter.Response{Output: "ok"}, nil
		},
	})
	s := NewWithOptions(registry, session.NewManager(registry), "127.0.0.1", 0, Options{AuthToken: "secret"})

	req := httptest.NewRequest(http.MethodPost, "/api/run", strings.NewReader(`{"tool":"fake","prompt":"hello"}`))
	rec := httptest.NewRecorder()
	s.httpServer.Handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("expected unauthorized without token, got %d", rec.Code)
	}

	req = httptest.NewRequest(http.MethodPost, "/api/run", strings.NewReader(`{"tool":"fake","prompt":"hello"}`))
	req.Header.Set("Authorization", "Bearer secret")
	rec = httptest.NewRecorder()
	s.httpServer.Handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected authorized request to pass, got %d: %s", rec.Code, rec.Body.String())
	}
}

func TestGeminiEndpointAcceptsKeyQueryWhenAuthTokenConfigured(t *testing.T) {
	registry := adapter.NewRegistryFromAdapters(fakeAdapter{
		name: "gemini",
		execute: func(ctx context.Context, prompt string) (*adapter.Response, error) {
			return &adapter.Response{Output: "ok"}, nil
		},
	})
	s := NewWithOptions(registry, session.NewManager(registry), "127.0.0.1", 0, Options{AuthToken: "secret"})

	req := httptest.NewRequest(http.MethodPost, "/gemini/v1beta/models/gemini-2.5-flash:generateContent?key=secret", strings.NewReader(`{
		"contents": [{"parts": [{"text": "hello"}]}]
	}`))
	rec := httptest.NewRecorder()
	s.httpServer.Handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected key query auth to pass, got %d: %s", rec.Code, rec.Body.String())
	}
}

func TestRunRequestValidationLimits(t *testing.T) {
	registry := adapter.NewRegistryFromAdapters(fakeAdapter{
		name: "fake",
		execute: func(ctx context.Context, prompt string) (*adapter.Response, error) {
			return &adapter.Response{Output: "ok"}, nil
		},
	})
	s := NewWithOptions(registry, session.NewManager(registry), "127.0.0.1", 0, Options{
		MaxRequestBytes: 64,
		MaxPromptBytes:  5,
	})

	tests := []struct {
		name string
		body string
		want int
	}{
		{name: "unknown field", body: `{"tool":"fake","prompt":"hello","extra":true}`, want: http.StatusBadRequest},
		{name: "prompt too large", body: `{"tool":"fake","prompt":"toolong"}`, want: http.StatusRequestEntityTooLarge},
		{name: "body too large", body: `{"tool":"fake","prompt":"hello","padding":"xxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxx"}`, want: http.StatusRequestEntityTooLarge},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodPost, "/api/run", strings.NewReader(tt.body))
			rec := httptest.NewRecorder()
			s.httpServer.Handler.ServeHTTP(rec, req)
			if rec.Code != tt.want {
				t.Fatalf("expected status %d, got %d: %s", tt.want, rec.Code, rec.Body.String())
			}
		})
	}
}

func TestConcurrentRunLimit(t *testing.T) {
	release := make(chan struct{})
	started := make(chan struct{})
	registry := adapter.NewRegistryFromAdapters(fakeAdapter{
		name: "fake",
		execute: func(ctx context.Context, prompt string) (*adapter.Response, error) {
			close(started)
			<-release
			return &adapter.Response{Output: "ok"}, nil
		},
	})
	s := NewWithOptions(registry, session.NewManager(registry), "127.0.0.1", 0, Options{MaxConcurrentRuns: 1})

	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		req := httptest.NewRequest(http.MethodPost, "/api/run", strings.NewReader(`{"tool":"fake","prompt":"one"}`))
		rec := httptest.NewRecorder()
		s.httpServer.Handler.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Errorf("first request status = %d: %s", rec.Code, rec.Body.String())
		}
	}()

	<-started

	req := httptest.NewRequest(http.MethodPost, "/api/run", strings.NewReader(`{"tool":"fake","prompt":"two"}`))
	rec := httptest.NewRecorder()
	s.httpServer.Handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusTooManyRequests {
		t.Fatalf("expected too many requests, got %d: %s", rec.Code, rec.Body.String())
	}

	close(release)
	wg.Wait()
}

func TestStreamHoldsConcurrentRunSlot(t *testing.T) {
	release := make(chan struct{})
	started := make(chan struct{})
	registry := adapter.NewRegistryFromAdapters(fakeAdapter{
		name: "fake",
		execute: func(ctx context.Context, prompt string) (*adapter.Response, error) {
			return &adapter.Response{Output: "ok"}, nil
		},
		stream: func(ctx context.Context, prompt string) (<-chan adapter.StreamChunk, error) {
			ch := make(chan adapter.StreamChunk)
			close(started)
			go func() {
				defer close(ch)
				<-release
				ch <- adapter.StreamChunk{Done: true}
			}()
			return ch, nil
		},
	})
	s := NewWithOptions(registry, session.NewManager(registry), "127.0.0.1", 0, Options{MaxConcurrentRuns: 1})

	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		req := httptest.NewRequest(http.MethodPost, "/api/stream", strings.NewReader(`{"tool":"fake","prompt":"one"}`))
		rec := httptest.NewRecorder()
		s.httpServer.Handler.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Errorf("stream status = %d: %s", rec.Code, rec.Body.String())
		}
	}()

	<-started
	req := httptest.NewRequest(http.MethodPost, "/api/run", strings.NewReader(`{"tool":"fake","prompt":"two"}`))
	rec := httptest.NewRecorder()
	s.httpServer.Handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusTooManyRequests {
		t.Fatalf("expected too many requests while stream is active, got %d: %s", rec.Code, rec.Body.String())
	}

	close(release)
	wg.Wait()

	req = httptest.NewRequest(http.MethodPost, "/api/run", strings.NewReader(`{"tool":"fake","prompt":"three"}`))
	rec = httptest.NewRecorder()
	s.httpServer.Handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("run slot was not released after stream completion: %d %s", rec.Code, rec.Body.String())
	}
}

func TestStreamChunkErrorUsesJSONPayload(t *testing.T) {
	registry := adapter.NewRegistryFromAdapters(fakeAdapter{
		name: "fake",
		stream: func(ctx context.Context, prompt string) (<-chan adapter.StreamChunk, error) {
			ch := make(chan adapter.StreamChunk, 1)
			ch <- adapter.StreamChunk{Error: "boom", Done: true}
			close(ch)
			return ch, nil
		},
	})
	s := New(registry, session.NewManager(registry), "127.0.0.1", 0)

	req := httptest.NewRequest(http.MethodPost, "/api/stream", strings.NewReader(`{"tool":"fake","prompt":"hello"}`))
	rec := httptest.NewRecorder()
	s.httpServer.Handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("unexpected status %d: %s", rec.Code, rec.Body.String())
	}
	body := rec.Body.String()
	if !strings.Contains(body, "event: error\ndata: {\"error\":\"boom\"}\n\n") {
		t.Fatalf("stream error payload not JSON encoded as expected:\n%s", body)
	}
}

func TestGeminiGenerateContentCompatibleEndpoint(t *testing.T) {
	registry := adapter.NewRegistryFromAdapters(fakeAdapter{
		name: "gemini",
		execute: func(ctx context.Context, prompt string) (*adapter.Response, error) {
			if !strings.Contains(prompt, "You are concise.") || !strings.Contains(prompt, "hello") {
				t.Fatalf("unexpected prompt passed to adapter: %q", prompt)
			}
			return &adapter.Response{Output: "gemini said hello"}, nil
		},
	})
	s := New(registry, session.NewManager(registry), "127.0.0.1", 0)

	body := `{
		"systemInstruction": {"parts": [{"text": "You are concise."}]},
		"contents": [
			{"role": "user", "parts": [{"text": "hello"}]}
		]
	}`
	req := httptest.NewRequest(http.MethodPost, "/gemini/v1beta/models/gemini-2.5-flash:generateContent?key=test", strings.NewReader(body))
	rec := httptest.NewRecorder()
	s.httpServer.Handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("unexpected status %d: %s", rec.Code, rec.Body.String())
	}
	var resp geminiGenerateContentResponse
	if err := json.NewDecoder(rec.Body).Decode(&resp); err != nil {
		t.Fatalf("decode gemini response: %v", err)
	}
	if len(resp.Candidates) != 1 || len(resp.Candidates[0].Content.Parts) != 1 {
		t.Fatalf("unexpected gemini response: %+v", resp)
	}
	if got := resp.Candidates[0].Content.Parts[0].Text; got != "gemini said hello" {
		t.Fatalf("gemini text = %q", got)
	}
	if resp.Candidates[0].FinishReason != "STOP" {
		t.Fatalf("finish reason = %q", resp.Candidates[0].FinishReason)
	}
}

func TestGeminiStreamGenerateContentCompatibleEndpoint(t *testing.T) {
	registry := adapter.NewRegistryFromAdapters(fakeAdapter{
		name: "gemini",
		stream: func(ctx context.Context, prompt string) (<-chan adapter.StreamChunk, error) {
			ch := make(chan adapter.StreamChunk, 3)
			ch <- adapter.StreamChunk{Text: "one"}
			ch <- adapter.StreamChunk{Text: "two"}
			ch <- adapter.StreamChunk{Done: true}
			close(ch)
			return ch, nil
		},
	})
	s := New(registry, session.NewManager(registry), "127.0.0.1", 0)

	req := httptest.NewRequest(http.MethodPost, "/gemini/v1beta/models/gemini-2.5-flash:streamGenerateContent?alt=sse&key=test", strings.NewReader(`{
		"contents": [{"parts": [{"text": "hello"}]}]
	}`))
	rec := httptest.NewRecorder()
	s.httpServer.Handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("unexpected status %d: %s", rec.Code, rec.Body.String())
	}
	if ct := rec.Header().Get("Content-Type"); ct != "text/event-stream" {
		t.Fatalf("content type = %q", ct)
	}
	body := rec.Body.String()
	for _, want := range []string{
		"data: {\"candidates\":[{\"content\":{\"role\":\"model\",\"parts\":[{\"text\":\"one\"}]},\"finishReason\":\"STOP\",\"index\":0}]}\n\n",
		"data: {\"candidates\":[{\"content\":{\"role\":\"model\",\"parts\":[{\"text\":\"two\"}]},\"finishReason\":\"STOP\",\"index\":0}]}\n\n",
	} {
		if !strings.Contains(body, want) {
			t.Fatalf("stream body missing %q:\n%s", want, body)
		}
	}
}
