package server

import (
	"encoding/json"
	"fmt"
	"io"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"
)

// Options holds runtime limits for the server.
type Options struct {
	AuthToken             string
	MaxRequestBytes       int64
	MaxPromptBytes        int
	MaxConcurrentRuns     int
	MaxHookEvents         int
	ToolSelectionStrategy string
	ModelServiceMap       map[string]string
}

func normalizeOptions(options Options) Options {
	if options.MaxRequestBytes <= 0 {
		options.MaxRequestBytes = 1 << 20
	}
	if options.MaxPromptBytes <= 0 {
		options.MaxPromptBytes = 512 << 10
	}
	if options.MaxConcurrentRuns <= 0 {
		options.MaxConcurrentRuns = 4
	}
	if options.MaxHookEvents <= 0 {
		options.MaxHookEvents = 1000
	}
	if options.ToolSelectionStrategy == "" {
		options.ToolSelectionStrategy = "first"
	}
	if options.ModelServiceMap == nil {
		options.ModelServiceMap = map[string]string{
			"claude": "claude", "anthropic": "claude",
			"gpt": "codex", "o1": "codex", "o3": "codex", "o4": "codex", "chatgpt": "codex", "openai": "codex",
			"gemini": "gemini",
		}
	}
	return options
}

// --- Shared request/response types ---

type runRequest struct {
	Tool   string `json:"tool"`
	Prompt string `json:"prompt"`
}

type runResponse struct {
	SessionID string `json:"session_id"`
	Tool      string `json:"tool"`
	Output    string `json:"output"`
	Error     string `json:"error,omitempty"`
}

type errorResponse struct {
	Error  string `json:"error"`
	Code   string `json:"code"`
	Status int    `json:"status"`
}

type geminiErrorEnvelope struct {
	Error geminiError `json:"error"`
}

type geminiError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
	Status  string `json:"status"`
}

type toolInfo struct {
	Name      string `json:"name"`
	Available bool   `json:"available"`
}

type hookHTTPEvent struct {
	Time      time.Time       `json:"time"`
	Source    string          `json:"source,omitempty"`
	Layer     string          `json:"layer,omitempty"`
	Phase     string          `json:"phase,omitempty"`
	RequestID string          `json:"request_id,omitempty"`
	Method    string          `json:"method,omitempty"`
	URL       string          `json:"url,omitempty"`
	Status    int             `json:"status,omitempty"`
	Headers   json.RawMessage `json:"headers,omitempty"`
	Body      string          `json:"body,omitempty"`
	Error     string          `json:"error,omitempty"`
	Truncated bool            `json:"truncated,omitempty"`
}

var sensitiveHookHeaderPattern = regexp.MustCompile(`(?i)^(authorization|proxy-authorization|cookie|set-cookie|x-goog-api-key|x-oauth-token|x-api-key)$`)
var sensitiveHookBodyPatterns = []*regexp.Regexp{
	regexp.MustCompile(`(?i)(Bearer\s+)[A-Za-z0-9._~+/=-]+`),
	regexp.MustCompile(`(?i)("(?:access_token|refresh_token|id_token|api_key|apikey|key|authorization|cookie)"\s*:\s*")[^"]+(")`),
	regexp.MustCompile(`(?i)((?:access_token|refresh_token|id_token|api_key|apikey|key)=)[^&\s]+`),
}

// --- Gemini types ---

type geminiGenerateContentRequest struct {
	Contents          []geminiContent `json:"contents"`
	SystemInstruction *geminiContent  `json:"systemInstruction,omitempty"`
}

type geminiContent struct {
	Role  string       `json:"role,omitempty"`
	Parts []geminiPart `json:"parts"`
}

type geminiInlineData struct {
	Data     string `json:"data,omitempty"`
	MIMEType string `json:"mimeType,omitempty"`
}

type geminiPart struct {
	Text       string            `json:"text,omitempty"`
	InlineData *geminiInlineData `json:"inlineData,omitempty"`
}

type geminiGenerateContentResponse struct {
	Candidates []geminiCandidate `json:"candidates"`
}

type geminiCandidate struct {
	Content      geminiContent `json:"content"`
	FinishReason string        `json:"finishReason,omitempty"`
	Index        int           `json:"index"`
}

// --- Shared helper functions ---

func parseGeminiPath(path string) (model, action string, ok bool) {
	const prefix = "/gemini/"
	if !strings.HasPrefix(path, prefix) {
		return "", "", false
	}
	rest := strings.TrimPrefix(path, prefix)
	parts := strings.Split(rest, "/")
	if len(parts) != 3 || parts[1] != "models" {
		return "", "", false
	}
	modelAction := parts[2]
	idx := strings.LastIndex(modelAction, ":")
	if idx <= 0 || idx == len(modelAction)-1 {
		return "", "", false
	}
	model = modelAction[:idx]
	action = modelAction[idx+1:]
	if parts[0] != "v1" && parts[0] != "v1beta" {
		return "", "", false
	}
	return model, action, true
}

func geminiPrompt(req geminiGenerateContentRequest) string {
	var b strings.Builder
	if req.SystemInstruction != nil {
		appendGeminiContentText(&b, "system", *req.SystemInstruction)
	}
	for _, content := range req.Contents {
		appendGeminiContentText(&b, content.Role, content)
	}
	return strings.TrimSpace(b.String())
}

func appendGeminiContentText(b *strings.Builder, role string, content geminiContent) {
	role = strings.TrimSpace(role)
	for _, part := range content.Parts {
		text := strings.TrimSpace(part.Text)
		if text == "" {
			continue
		}
		if b.Len() > 0 {
			b.WriteString("\n\n")
		}
		if role != "" {
			b.WriteString(role)
			b.WriteString(": ")
		}
		b.WriteString(text)
	}
}

func newGeminiTextResponse(text string) geminiGenerateContentResponse {
	return geminiGenerateContentResponse{
		Candidates: []geminiCandidate{
			{
				Content: geminiContent{
					Role:  "model",
					Parts: []geminiPart{{Text: text}},
				},
				Index: 0,
			},
		},
	}
}

func newGeminiTextResponseWithFinish(text, finishReason string) geminiGenerateContentResponse {
	return geminiGenerateContentResponse{
		Candidates: []geminiCandidate{
			{
				Content: geminiContent{
					Role:  "model",
					Parts: []geminiPart{{Text: text}},
				},
				FinishReason: finishReason,
				Index:        0,
			},
		},
	}
}

func writeGeminiSSE(w io.Writer, data interface{}) error {
	encoded, err := json.Marshal(data)
	if err != nil {
		return err
	}
	_, err = fmt.Fprintf(w, "data: %s\n\n", encoded)
	return err
}

func redactHookEvent(event hookHTTPEvent) hookHTTPEvent {
	event.Headers = redactHookHeaders(event.Headers)
	event.Body = redactHookBody(event.Body)
	return event
}

func redactHookHeaders(raw json.RawMessage) json.RawMessage {
	if len(raw) == 0 {
		return raw
	}
	var value interface{}
	if err := json.Unmarshal(raw, &value); err != nil {
		return raw
	}
	redacted := redactHookHeaderValue(value)
	data, err := json.Marshal(redacted)
	if err != nil {
		return raw
	}
	return data
}

func redactHookHeaderValue(value interface{}) interface{} {
	switch typed := value.(type) {
	case map[string]interface{}:
		out := make(map[string]interface{}, len(typed))
		for key, val := range typed {
			if sensitiveHookHeaderPattern.MatchString(key) {
				out[key] = "<redacted>"
				continue
			}
			out[key] = redactHookHeaderValue(val)
		}
		return out
	case []interface{}:
		out := make([]interface{}, len(typed))
		for i, val := range typed {
			out[i] = redactHookHeaderValue(val)
		}
		return out
	default:
		return value
	}
}

func redactHookBody(body string) string {
	redacted := body
	for _, pattern := range sensitiveHookBodyPatterns {
		switch pattern.NumSubexp() {
		case 1:
			redacted = pattern.ReplaceAllString(redacted, "${1}<redacted>")
		case 2:
			redacted = pattern.ReplaceAllString(redacted, "${1}<redacted>${2}")
		default:
			redacted = pattern.ReplaceAllString(redacted, "<redacted>")
		}
	}
	return redacted
}

func (s *GinServer) releaseRunSlot() {
	<-s.runSlots
}

// --- Hook event store ---

type hookEventStore struct {
	mu     sync.RWMutex
	limit  int
	events []hookHTTPEvent
}

func newHookEventStore(limit int) *hookEventStore {
	if limit <= 0 {
		limit = 1000
	}
	return &hookEventStore{limit: limit}
}

func (s *hookEventStore) add(event hookHTTPEvent) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.events = append(s.events, event)
	if len(s.events) > s.limit {
		s.events = slices.Clone(s.events[len(s.events)-s.limit:])
	}
}

func (s *hookEventStore) list() []hookHTTPEvent {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if s.events == nil {
		return []hookHTTPEvent{}
	}
	return slices.Clone(s.events)
}

func (s *hookEventStore) clear() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.events = nil
}
