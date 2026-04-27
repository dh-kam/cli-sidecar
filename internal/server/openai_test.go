package server

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Bhattisahb121/cli-sidecar/internal/adapter"
	"github.com/Bhattisahb121/cli-sidecar/internal/session"
	"github.com/Bhattisahb121/cli-sidecar/internal/transformer"
)

func testServerWithAdapter(fa fakeAdapter) *Server {
	registry := adapter.NewRegistryFromAdapters(fa)
	return NewWithOptions(registry, session.NewManager(registry), "127.0.0.1", 0, Options{AuthToken: "test-key"})
}

// --- OpenAI Endpoint Tests ---

func TestOpenAIChatCompletionsUnary(t *testing.T) {
	s := testServerWithAdapter(fakeAdapter{
		name: "chatgpt",
		execute: func(ctx context.Context, prompt string) (*adapter.Response, error) {
			return &adapter.Response{Output: "Hello from AI!"}, nil
		},
	})
	server := httptest.NewServer(s.httpServer.Handler)
	defer server.Close()

	body := `{
		"model": "gpt-4.1",
		"messages": [
			{"role": "system", "content": "You are helpful."},
			{"role": "user", "content": "Hello"}
		]
	}`
	req, _ := http.NewRequest(http.MethodPost, server.URL+"/openai/v1/chat/completions", strings.NewReader(body))
	req.Header.Set("Authorization", "Bearer test-key")
	req.Header.Set("Content-Type", "application/json")

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d", resp.StatusCode)
	}

	var result transformer.OpenAIResponse
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		t.Fatal(err)
	}
	if result.Object != "chat.completion" {
		t.Fatalf("object = %q", result.Object)
	}
	if len(result.Choices) != 1 {
		t.Fatalf("choices = %d", len(result.Choices))
	}
	var text string
	json.Unmarshal(result.Choices[0].Message.Content, &text)
	if text != "Hello from AI!" {
		t.Fatalf("text = %q", text)
	}
	if result.Choices[0].FinishReason != "stop" {
		t.Fatalf("finish = %q", result.Choices[0].FinishReason)
	}
}

func TestOpenAIChatCompletionsStream(t *testing.T) {
	s := testServerWithAdapter(fakeAdapter{
		name: "openai",
		stream: func(ctx context.Context, prompt string) (<-chan adapter.StreamChunk, error) {
			ch := make(chan adapter.StreamChunk, 3)
			ch <- adapter.StreamChunk{Text: "Hello "}
			ch <- adapter.StreamChunk{Text: "world!"}
			ch <- adapter.StreamChunk{Done: true}
			close(ch)
			return ch, nil
		},
	})
	server := httptest.NewServer(s.httpServer.Handler)
	defer server.Close()

	body := `{
		"model": "gpt-4.1",
		"messages": [{"role": "user", "content": "Hi"}],
		"stream": true
	}`
	req, _ := http.NewRequest(http.MethodPost, server.URL+"/openai/v1/chat/completions", strings.NewReader(body))
	req.Header.Set("Authorization", "Bearer test-key")
	req.Header.Set("Content-Type", "application/json")

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d", resp.StatusCode)
	}
	if ct := resp.Header.Get("Content-Type"); ct != "text/event-stream" {
		t.Fatalf("content-type = %q", ct)
	}

	// Read SSE body
	bodyBytes, _ := io.ReadAll(resp.Body)
	body2 := string(bodyBytes)

	if !strings.Contains(body2, `"content":"Hello "`) {
		t.Fatalf("missing first chunk in: %s", body2)
	}
	if !strings.Contains(body2, `"content":"world!"`) {
		t.Fatalf("missing second chunk in: %s", body2)
	}
	if !strings.Contains(body2, "[DONE]") {
		t.Fatalf("missing [DONE] in: %s", body2)
	}
}

func TestOpenAIModels(t *testing.T) {
	s := testServerWithAdapter(fakeAdapter{name: "gemini"})
	server := httptest.NewServer(s.httpServer.Handler)
	defer server.Close()

	req, _ := http.NewRequest(http.MethodGet, server.URL+"/openai/v1/models", nil)
	req.Header.Set("Authorization", "Bearer test-key")

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d", resp.StatusCode)
	}
	var result map[string]interface{}
	json.NewDecoder(resp.Body).Decode(&result)
	if result["object"] != "list" {
		t.Fatalf("object = %v", result["object"])
	}
}

// --- Anthropic Endpoint Tests ---

func TestAnthropicMessagesUnary(t *testing.T) {
	s := testServerWithAdapter(fakeAdapter{
		name: "claude",
		execute: func(ctx context.Context, prompt string) (*adapter.Response, error) {
			return &adapter.Response{Output: "Bonjour!"}, nil
		},
	})
	server := httptest.NewServer(s.httpServer.Handler)
	defer server.Close()

	body := `{
		"model": "claude-sonnet-4",
		"max_tokens": 1024,
		"system": "You speak French.",
		"messages": [{"role": "user", "content": "Hello"}]
	}`
	req, _ := http.NewRequest(http.MethodPost, server.URL+"/anthropic/v1/messages", strings.NewReader(body))
	req.Header.Set("x-api-key", "test-key")
	req.Header.Set("Content-Type", "application/json")

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d", resp.StatusCode)
	}

	var result transformer.AnthropicResponse
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		t.Fatal(err)
	}
	if result.Type != "message" {
		t.Fatalf("type = %q", result.Type)
	}
	if result.Role != "assistant" {
		t.Fatalf("role = %q", result.Role)
	}
	if len(result.Content) != 1 || result.Content[0].Text != "Bonjour!" {
		t.Fatalf("content = %+v", result.Content)
	}
	if result.StopReason != "end_turn" {
		t.Fatalf("stop_reason = %q", result.StopReason)
	}
}

func TestAnthropicMessagesStream(t *testing.T) {
	s := testServerWithAdapter(fakeAdapter{
		name: "claude",
		stream: func(ctx context.Context, prompt string) (<-chan adapter.StreamChunk, error) {
			ch := make(chan adapter.StreamChunk, 3)
			ch <- adapter.StreamChunk{Text: "Bonjour "}
			ch <- adapter.StreamChunk{Text: "mon ami!"}
			ch <- adapter.StreamChunk{Done: true}
			close(ch)
			return ch, nil
		},
	})
	server := httptest.NewServer(s.httpServer.Handler)
	defer server.Close()

	body := `{
		"model": "claude-sonnet-4",
		"max_tokens": 1024,
		"messages": [{"role": "user", "content": "Hello"}],
		"stream": true
	}`
	req, _ := http.NewRequest(http.MethodPost, server.URL+"/anthropic/v1/messages", strings.NewReader(body))
	req.Header.Set("x-api-key", "test-key")
	req.Header.Set("Content-Type", "application/json")

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d", resp.StatusCode)
	}

	bodyBytes, _ := io.ReadAll(resp.Body)
	body2 := string(bodyBytes)

	if !strings.Contains(body2, `"type":"message_start"`) {
		t.Fatalf("missing message_start in: %s", body2)
	}
	if !strings.Contains(body2, `"type":"text_delta"`) {
		t.Fatalf("missing text_delta in: %s", body2)
	}
	if !strings.Contains(body2, `"type":"message_stop"`) {
		t.Fatalf("missing message_stop in: %s", body2)
	}
	if !strings.Contains(body2, "Bonjour") {
		t.Fatalf("missing content in: %s", body2)
	}
}

// --- Auth Tests ---

func TestOpenAIAuthWithBearer(t *testing.T) {
	s := testServerWithAdapter(fakeAdapter{name: "gemini"})
	server := httptest.NewServer(s.httpServer.Handler)
	defer server.Close()

	body := `{"model":"gpt-4.1","messages":[{"role":"user","content":"hi"}]}`

	// No auth → 401
	req, _ := http.NewRequest(http.MethodPost, server.URL+"/openai/v1/chat/completions", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	resp, _ := http.DefaultClient.Do(req)
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("no auth: expected 401, got %d", resp.StatusCode)
	}

	// Wrong auth → 401
	req, _ = http.NewRequest(http.MethodPost, server.URL+"/openai/v1/chat/completions", strings.NewReader(body))
	req.Header.Set("Authorization", "Bearer wrong-key")
	req.Header.Set("Content-Type", "application/json")
	resp, _ = http.DefaultClient.Do(req)
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("wrong auth: expected 401, got %d", resp.StatusCode)
	}
}

func TestAnthropicAuthWithXAPIKey(t *testing.T) {
	s := testServerWithAdapter(fakeAdapter{
		name: "claude",
		execute: func(ctx context.Context, prompt string) (*adapter.Response, error) {
			return &adapter.Response{Output: "ok"}, nil
		},
	})
	server := httptest.NewServer(s.httpServer.Handler)
	defer server.Close()

	body := `{"model":"claude-sonnet-4","max_tokens":10,"messages":[{"role":"user","content":"hi"}]}`

	// x-api-key works
	req, _ := http.NewRequest(http.MethodPost, server.URL+"/anthropic/v1/messages", strings.NewReader(body))
	req.Header.Set("x-api-key", "test-key")
	req.Header.Set("Content-Type", "application/json")
	resp, _ := http.DefaultClient.Do(req)
	if resp.StatusCode == http.StatusUnauthorized {
		t.Fatalf("x-api-key should be accepted, got 401")
	}
}

// --- Canonical Prompt Serialization Test ---

func TestCanonicalToPrompt(t *testing.T) {
	req := &transformer.Request{
		System: "You are helpful.",
		Messages: []transformer.Message{
			{Role: transformer.RoleUser, Content: []transformer.ContentBlock{{Type: "text", Text: "Hello"}}},
			{Role: transformer.RoleAssistant, Content: []transformer.ContentBlock{{Type: "text", Text: "Hi there!"}}},
			{Role: transformer.RoleUser, Content: []transformer.ContentBlock{{Type: "text", Text: "How are you?"}}},
		},
	}
	prompt := canonicalToPrompt(req)
	if !strings.Contains(prompt, "[System]") {
		t.Fatalf("missing system in prompt: %s", prompt)
	}
	if !strings.Contains(prompt, "You are helpful.") {
		t.Fatalf("missing system text in prompt: %s", prompt)
	}
	if !strings.Contains(prompt, "[User]") {
		t.Fatalf("missing user in prompt: %s", prompt)
	}
	if !strings.Contains(prompt, "[Assistant]") {
		t.Fatalf("missing assistant in prompt: %s", prompt)
	}
}
