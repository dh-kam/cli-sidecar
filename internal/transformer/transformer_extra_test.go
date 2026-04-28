package transformer

import (
	"encoding/json"
	"testing"
)

// =============================================================================
// openai.go tests
// =============================================================================

// --- parseOpenAIToolChoice ---

func TestParseOpenAIToolChoice_StringValues(t *testing.T) {
	tests := []struct {
		name     string
		input    interface{}
		wantType string
		wantName string
		wantNil  bool
	}{
		{
			name:     "auto string",
			input:    "auto",
			wantType: "auto",
		},
		{
			name:     "required string",
			input:    "required",
			wantType: "required",
		},
		{
			name:     "none string",
			input:    "none",
			wantType: "none",
		},
		{
			name:    "nil input",
			input:   nil,
			wantNil: true,
		},
		{
			name:     "object with type only",
			input:    map[string]interface{}{"type": "auto"},
			wantType: "auto",
		},
		{
			name:  "object with type and function",
			input: map[string]interface{}{
				"type": "function",
				"function": map[string]interface{}{
					"name": "get_weather",
				},
			},
			wantType: "function",
			wantName: "get_weather",
		},
		{
			name:     "object with type but function is not a map",
			input:    map[string]interface{}{"type": "function", "function": "bad"},
			wantType: "function",
		},
		{
			name:     "object with type and function map but name is not string",
			input:    map[string]interface{}{"type": "function", "function": map[string]interface{}{"name": 123}},
			wantType: "function",
		},
		{
			name:     "empty map",
			input:    map[string]interface{}{},
			wantType: "",
		},
		{
			name:    "integer input (unsupported type)",
			input:   42,
			wantNil: true,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := parseOpenAIToolChoice(tt.input)
			if tt.wantNil {
				if got != nil {
					t.Fatalf("expected nil, got %+v", got)
				}
				return
			}
			if got == nil {
				t.Fatalf("expected non-nil result, got nil")
			}
			if got.Type != tt.wantType {
				t.Fatalf("Type = %q, want %q", got.Type, tt.wantType)
			}
			if got.Name != tt.wantName {
				t.Fatalf("Name = %q, want %q", got.Name, tt.wantName)
			}
		})
	}
}

// --- canonicalToOpenAIFinish ---

func TestCanonicalToOpenAIFinish(t *testing.T) {
	tests := []struct {
		input FinishReason
		want  string
	}{
		{FinishStop, "stop"},
		{FinishLength, "length"},
		{FinishToolCall, "tool_calls"},
		{FinishSafety, "content_filter"},
		{FinishReason("unknown"), "stop"},
		{FinishReason(""), "stop"},
	}
	for _, tt := range tests {
		t.Run(string(tt.input), func(t *testing.T) {
			got := canonicalToOpenAIFinish(tt.input)
			if got != tt.want {
				t.Fatalf("canonicalToOpenAIFinish(%q) = %q, want %q", tt.input, got, tt.want)
			}
		})
	}
}

// --- ptrStr ---

func TestPtrStr(t *testing.T) {
	t.Run("empty string returns nil", func(t *testing.T) {
		got := ptrStr("")
		if got != nil {
			t.Fatalf("expected nil, got %q", *got)
		}
	})

	t.Run("non-empty string returns pointer", func(t *testing.T) {
		got := ptrStr("hello")
		if got == nil {
			t.Fatal("expected non-nil pointer")
		}
		if *got != "hello" {
			t.Fatalf("got %q, want %q", *got, "hello")
		}
	})
}

// --- CanonicalToOpenAIStreamChunk ---

func TestCanonicalToOpenAIStreamChunk_TextDelta(t *testing.T) {
	chunk := &StreamChunk{
		ID:    "chatcmpl-1",
		Model: "gpt-4.1",
		Index: 0,
		Delta: &ContentBlock{
			Type: "text",
			Text: "Hello",
		},
	}
	got := CanonicalToOpenAIStreamChunk(chunk)
	if got.Object != "chat.completion.chunk" {
		t.Fatalf("object = %q", got.Object)
	}
	if len(got.Choices) != 1 {
		t.Fatal("expected 1 choice")
	}
	if got.Choices[0].Delta.Content == nil || *got.Choices[0].Delta.Content != "Hello" {
		t.Fatalf("content = %+v", got.Choices[0].Delta.Content)
	}
	if got.Choices[0].FinishReason != nil {
		t.Fatalf("finish_reason should be nil, got %q", *got.Choices[0].FinishReason)
	}
}

func TestCanonicalToOpenAIStreamChunk_ToolCallDelta(t *testing.T) {
	chunk := &StreamChunk{
		ID:    "chatcmpl-2",
		Model: "gpt-4.1",
		Index: 0,
		Delta: &ContentBlock{
			Type: "tool_call",
			ToolCall: &ToolCall{
				ID:        "call_abc",
				Name:      "get_weather",
				Arguments: `{"location":"Tokyo"}`,
			},
		},
	}
	got := CanonicalToOpenAIStreamChunk(chunk)
	if len(got.Choices[0].Delta.ToolCalls) != 1 {
		t.Fatal("expected 1 tool call")
	}
	tc := got.Choices[0].Delta.ToolCalls[0]
	if tc.ID != "call_abc" {
		t.Fatalf("id = %q", tc.ID)
	}
	if tc.Type != "function" {
		t.Fatalf("type = %q", tc.Type)
	}
	if tc.Function.Name != "get_weather" {
		t.Fatalf("name = %q", tc.Function.Name)
	}
}

func TestCanonicalToOpenAIStreamChunk_NilDelta(t *testing.T) {
	chunk := &StreamChunk{
		ID:    "chatcmpl-3",
		Model: "gpt-4.1",
		Index: 0,
		Delta:  nil,
	}
	got := CanonicalToOpenAIStreamChunk(chunk)
	// When Delta is nil, role should be "assistant"
	if got.Choices[0].Delta.Role != "assistant" {
		t.Fatalf("role = %q, want assistant", got.Choices[0].Delta.Role)
	}
}

func TestCanonicalToOpenAIStreamChunk_WithFinish(t *testing.T) {
	chunk := &StreamChunk{
		ID:     "chatcmpl-4",
		Model:  "gpt-4.1",
		Index:  0,
		Delta:  &ContentBlock{Type: "text", Text: ""},
		Finish: FinishStop,
	}
	got := CanonicalToOpenAIStreamChunk(chunk)
	if got.Choices[0].FinishReason == nil || *got.Choices[0].FinishReason != "stop" {
		t.Fatalf("finish_reason = %+v", got.Choices[0].FinishReason)
	}
}

// --- extractOpenAIText additional tests ---

func TestExtractOpenAIText_ArrayOfParts(t *testing.T) {
	parts := []OpenAIContentPart{
		{Type: "text", Text: "Hello "},
		{Type: "text", Text: "World"},
	}
	raw, _ := json.Marshal(parts)
	got := extractOpenAIText(raw)
	if got != "Hello World" {
		t.Fatalf("got %q, want %q", got, "Hello World")
	}
}

func TestExtractOpenAIText_Empty(t *testing.T) {
	got := extractOpenAIText(nil)
	if got != "" {
		t.Fatalf("expected empty string, got %q", got)
	}
}

func TestExtractOpenAIText_RawFallback(t *testing.T) {
	raw := json.RawMessage(`123`)
	got := extractOpenAIText(raw)
	if got != "123" {
		t.Fatalf("got %q, want %q", got, "123")
	}
}

// --- CanonicalToOpenAIResponse edge cases ---

func TestCanonicalToOpenAIResponse_EmptyContent(t *testing.T) {
	resp := &Response{
		ID:    "chatcmpl-empty",
		Model: "gpt-4.1",
		Choices: []Choice{{
			Index:   0,
			Message: Message{Role: RoleAssistant, Content: []ContentBlock{}},
			FinishReason: FinishStop,
		}},
		Usage: Usage{},
	}
	got := CanonicalToOpenAIResponse(resp)
	if string(got.Choices[0].Message.Content) != "null" {
		t.Fatalf("content = %q, want null", string(got.Choices[0].Message.Content))
	}
}

func TestCanonicalToOpenAIResponse_ToolCallsWithText(t *testing.T) {
	resp := &Response{
		ID:    "chatcmpl-mixed",
		Model: "gpt-4.1",
		Choices: []Choice{{
			Index: 0,
			Message: Message{
				Role: RoleAssistant,
				Content: []ContentBlock{
					{Type: "text", Text: "Let me check"},
					{Type: "tool_call", ToolCall: &ToolCall{
						ID: "call_1", Name: "search", Arguments: `{"q":"test"}`,
					}},
				},
			},
			FinishReason: FinishToolCall,
		}},
		Usage: Usage{},
	}
	got := CanonicalToOpenAIResponse(resp)
	if len(got.Choices[0].Message.ToolCalls) != 1 {
		t.Fatal("expected 1 tool call")
	}
	var text string
	json.Unmarshal(got.Choices[0].Message.Content, &text)
	if text != "Let me check" {
		t.Fatalf("text = %q", text)
	}
}

// --- OpenAIToCanonical additional edge cases ---

func TestOpenAIToCanonical_DeveloperRole(t *testing.T) {
	or := &OpenAIRequest{
		Model: "gpt-4.1",
		Messages: []OpenAIMessage{
			{Role: "developer", Content: json.RawMessage(`"You are a coding assistant."`)},
			{Role: "user", Content: json.RawMessage(`"Hello"`)},
		},
	}
	req, err := OpenAIToCanonical(or)
	if err != nil {
		t.Fatal(err)
	}
	if req.System != "You are a coding assistant." {
		t.Fatalf("system = %q", req.System)
	}
	if len(req.Messages) != 1 {
		t.Fatalf("expected 1 message, got %d", len(req.Messages))
	}
}

func TestOpenAIToCanonical_MultipleSystemMessages(t *testing.T) {
	or := &OpenAIRequest{
		Model: "gpt-4.1",
		Messages: []OpenAIMessage{
			{Role: "system", Content: json.RawMessage(`"Part 1"`)},
			{Role: "system", Content: json.RawMessage(`"Part 2"`)},
			{Role: "user", Content: json.RawMessage(`"Hello"`)},
		},
	}
	req, err := OpenAIToCanonical(or)
	if err != nil {
		t.Fatal(err)
	}
	if req.System != "Part 1\nPart 2" {
		t.Fatalf("system = %q", req.System)
	}
}

func TestOpenAIToCanonical_ToolChoice(t *testing.T) {
	or := &OpenAIRequest{
		Model: "gpt-4.1",
		Messages: []OpenAIMessage{
			{Role: "user", Content: json.RawMessage(`"Hi"`)},
		},
		ToolChoice: "auto",
	}
	req, err := OpenAIToCanonical(or)
	if err != nil {
		t.Fatal(err)
	}
	if req.ToolChoice == nil || req.ToolChoice.Type != "auto" {
		t.Fatalf("tool_choice = %+v", req.ToolChoice)
	}
}

func TestOpenAIToCanonical_StopSeqs(t *testing.T) {
	or := &OpenAIRequest{
		Model: "gpt-4.1",
		Messages: []OpenAIMessage{
			{Role: "user", Content: json.RawMessage(`"Hi"`)},
		},
		MaxTokens: 100,
		Stop:      []string{"END", "STOP"},
	}
	req, err := OpenAIToCanonical(or)
	if err != nil {
		t.Fatal(err)
	}
	if req.MaxTokens != 100 {
		t.Fatalf("max_tokens = %d", req.MaxTokens)
	}
	if len(req.StopSeqs) != 2 || req.StopSeqs[0] != "END" {
		t.Fatalf("stop_seqs = %+v", req.StopSeqs)
	}
}

func TestOpenAIToCanonical_AssistantWithToolCallsAndContent(t *testing.T) {
	or := &OpenAIRequest{
		Model: "gpt-4.1",
		Messages: []OpenAIMessage{
			{Role: "user", Content: json.RawMessage(`"Hi"`)},
			{
				Role:    "assistant",
				Content: json.RawMessage(`"Let me check"`),
				ToolCalls: []OpenAIToolCall{{
					ID:   "call_1",
					Type: "function",
					Function: OpenAIFuncCall{
						Name:      "search",
						Arguments: `{"q":"test"}`,
					},
				}},
			},
		},
	}
	req, err := OpenAIToCanonical(or)
	if err != nil {
		t.Fatal(err)
	}
	if len(req.Messages) != 2 {
		t.Fatalf("expected 2 messages, got %d", len(req.Messages))
	}
	// Second message should have both text and tool_call
	if len(req.Messages[1].Content) != 2 {
		t.Fatalf("expected 2 content blocks, got %d", len(req.Messages[1].Content))
	}
	if req.Messages[1].Content[0].Type != "text" {
		t.Fatalf("block[0] type = %q", req.Messages[1].Content[0].Type)
	}
	if req.Messages[1].Content[1].Type != "tool_call" {
		t.Fatalf("block[1] type = %q", req.Messages[1].Content[1].Type)
	}
}

func TestOpenAIToCanonical_ImageURL(t *testing.T) {
	content, _ := json.Marshal([]OpenAIContentPart{
		{Type: "image_url", ImageURL: &OpenAIImageURL{
			URL: "https://example.com/image.png",
		}},
	})
	or := &OpenAIRequest{
		Model:    "gpt-4.1",
		Messages: []OpenAIMessage{{Role: "user", Content: content}},
	}
	req, err := OpenAIToCanonical(or)
	if err != nil {
		t.Fatal(err)
	}
	img := req.Messages[0].Content[0].Image
	if img.SourceType != "url" {
		t.Fatalf("source_type = %q", img.SourceType)
	}
	if img.URL != "https://example.com/image.png" {
		t.Fatalf("url = %q", img.URL)
	}
}

func TestOpenAIToCanonical_UnsupportedContent(t *testing.T) {
	or := &OpenAIRequest{
		Model: "gpt-4.1",
		Messages: []OpenAIMessage{
			{Role: "user", Content: json.RawMessage(`123`)},
		},
	}
	_, err := OpenAIToCanonical(or)
	if err == nil {
		t.Fatal("expected error for unsupported content format")
	}
}

func TestOpenAIToCanonical_ToolResultWithQuotedContent(t *testing.T) {
	or := &OpenAIRequest{
		Model: "gpt-4.1",
		Messages: []OpenAIMessage{
			{Role: "user", Content: json.RawMessage(`"Hi"`)},
			{
				Role:       "tool",
				Content:    json.RawMessage(`"result text"`),
				ToolCallID: "call_1",
			},
		},
	}
	req, err := OpenAIToCanonical(or)
	if err != nil {
		t.Fatal(err)
	}
	// tool message should be converted to user role with tool_result
	if req.Messages[1].Role != RoleUser {
		t.Fatalf("role = %q, want user", req.Messages[1].Role)
	}
	if req.Messages[1].Content[0].Type != "tool_result" {
		t.Fatalf("type = %q", req.Messages[1].Content[0].Type)
	}
	if req.Messages[1].Content[0].ToolResult.Content != "result text" {
		t.Fatalf("content = %q", req.Messages[1].Content[0].ToolResult.Content)
	}
}

func TestOpenAIToCanonical_ToolResultWithRawContent(t *testing.T) {
	or := &OpenAIRequest{
		Model: "gpt-4.1",
		Messages: []OpenAIMessage{
			{Role: "user", Content: json.RawMessage(`"Hi"`)},
			{
				Role:       "tool",
				Content:    json.RawMessage(`{"key": "value"}`),
				ToolCallID: "call_1",
			},
		},
	}
	req, err := OpenAIToCanonical(or)
	if err != nil {
		t.Fatal(err)
	}
	// The raw JSON object string should be used as content
	if req.Messages[1].Content[0].ToolResult.Content != `{"key": "value"}` {
		t.Fatalf("content = %q", req.Messages[1].Content[0].ToolResult.Content)
	}
}

// --- parseOpenAIContent edge case ---

func TestParseOpenAIContent_EmptyArray(t *testing.T) {
	raw := json.RawMessage(`[]`)
	blocks, err := parseOpenAIContent(raw)
	if err != nil {
		t.Fatal(err)
	}
	if len(blocks) != 1 || blocks[0].Type != "text" || blocks[0].Text != "" {
		t.Fatalf("blocks = %+v", blocks)
	}
}

func TestParseOpenAIContent_Nil(t *testing.T) {
	blocks, err := parseOpenAIContent(nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(blocks) != 1 || blocks[0].Type != "text" || blocks[0].Text != "" {
		t.Fatalf("blocks = %+v", blocks)
	}
}

// --- parseOpenAIImageURL ---

func TestParseOpenAIImageURL_DataURLEdgeCase(t *testing.T) {
	// Data URL with no comma
	img := parseOpenAIImageURL("data:image/png;base64")
	if img.SourceType != "url" {
		t.Fatalf("should fallback to url for malformed data URI, got %q", img.SourceType)
	}
}

// =============================================================================
// anthropic.go tests
// =============================================================================

// --- parseAnthropicToolChoice ---

func TestParseAnthropicToolChoice(t *testing.T) {
	tests := []struct {
		name     string
		input    interface{}
		wantType string
		wantName string
		wantNil  bool
	}{
		{
			name:     "string auto",
			input:    "auto",
			wantType: "auto",
		},
		{
			name:     "string any",
			input:    "any",
			wantType: "any",
		},
		{
			name:  "object with type and name",
			input: map[string]interface{}{"type": "tool", "name": "get_weather"},
			wantType: "tool",
			wantName: "get_weather",
		},
		{
			name:     "object with type only",
			input:    map[string]interface{}{"type": "auto"},
			wantType: "auto",
		},
		{
			name:    "nil input",
			input:   nil,
			wantNil: true,
		},
		{
			name:    "integer input (unsupported)",
			input:   42,
			wantNil: true,
		},
		{
			name:     "object with non-string name",
			input:    map[string]interface{}{"type": "tool", "name": 123},
			wantType: "tool",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := parseAnthropicToolChoice(tt.input)
			if tt.wantNil {
				if got != nil {
					t.Fatalf("expected nil, got %+v", got)
				}
				return
			}
			if got == nil {
				t.Fatal("expected non-nil result")
			}
			if got.Type != tt.wantType {
				t.Fatalf("Type = %q, want %q", got.Type, tt.wantType)
			}
			if got.Name != tt.wantName {
				t.Fatalf("Name = %q, want %q", got.Name, tt.wantName)
			}
		})
	}
}

// --- canonicalToAnthropicFinish ---

func TestCanonicalToAnthropicFinish(t *testing.T) {
	tests := []struct {
		input FinishReason
		want  string
	}{
		{FinishStop, "end_turn"},
		{FinishLength, "max_tokens"},
		{FinishToolCall, "tool_use"},
		{FinishSafety, "refusal"},
		{FinishReason("unknown"), "end_turn"},
		{FinishReason(""), "end_turn"},
	}
	for _, tt := range tests {
		t.Run(string(tt.input), func(t *testing.T) {
			got := canonicalToAnthropicFinish(tt.input)
			if got != tt.want {
				t.Fatalf("canonicalToAnthropicFinish(%q) = %q, want %q", tt.input, got, tt.want)
			}
		})
	}
}

// --- extractAnthropicToolResultContent ---

func TestExtractAnthropicToolResultContent(t *testing.T) {
	tests := []struct {
		name  string
		input json.RawMessage
		want  string
	}{
		{
			name:  "raw JSON string",
			input: json.RawMessage(`"hello world"`),
			want:  "hello world",
		},
		{
			name:  "array of text blocks",
			input: json.RawMessage(`[{"type":"text","text":"line1"},{"type":"text","text":"line2"}]`),
			want:  "line1\nline2",
		},
		{
			name:  "empty input",
			input: nil,
			want:  "",
		},
		{
			name:  "invalid content falls back to raw string",
			input: json.RawMessage(`12345`),
			want:  "12345",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := extractAnthropicToolResultContent(tt.input)
			if got != tt.want {
				t.Fatalf("got %q, want %q", got, tt.want)
			}
		})
	}
}

// --- NewAnthropicStreamState ---

func TestNewAnthropicStreamState(t *testing.T) {
	state := NewAnthropicStreamState()
	if state == nil {
		t.Fatal("expected non-nil state")
	}
	if state.MessageStarted != nil {
		t.Fatalf("MessageStarted should be nil initially, got %+v", state.MessageStarted)
	}
	if state.BlockIndex != 0 {
		t.Fatalf("BlockIndex = %d, want 0", state.BlockIndex)
	}
	if state.InBlock != false {
		t.Fatalf("InBlock = %v, want false", state.InBlock)
	}
}

// --- CanonicalToAnthropicStreamEvents ---

func TestCanonicalToAnthropicStreamEvents_TextDelta(t *testing.T) {
	state := NewAnthropicStreamState()

	// First chunk: message_start + content_block_start + content_block_delta
	chunk1 := &StreamChunk{
		ID:    "msg_1",
		Model: "claude-sonnet-4",
		Index: 0,
		Delta: &ContentBlock{Type: "text", Text: "Hello"},
	}
	events := CanonicalToAnthropicStreamEvents(chunk1, state)

	// Should emit: message_start, content_block_start, content_block_delta
	if len(events) != 3 {
		t.Fatalf("expected 3 events, got %d", len(events))
	}
	if events[0].Type != "message_start" {
		t.Fatalf("event[0] type = %q", events[0].Type)
	}
	if events[0].Message == nil || events[0].Message.ID != "msg_1" {
		t.Fatalf("message_start event missing message: %+v", events[0])
	}
	if events[1].Type != "content_block_start" {
		t.Fatalf("event[1] type = %q", events[1].Type)
	}
	if events[2].Type != "content_block_delta" {
		t.Fatalf("event[2] type = %q", events[2].Type)
	}
	if events[2].Delta == nil || events[2].Delta.Text != "Hello" {
		t.Fatalf("delta text = %+v", events[2].Delta)
	}

	// Second text chunk (same block): only content_block_delta
	chunk2 := &StreamChunk{
		ID:    "msg_1",
		Model: "claude-sonnet-4",
		Index: 0,
		Delta: &ContentBlock{Type: "text", Text: " World"},
	}
	events2 := CanonicalToAnthropicStreamEvents(chunk2, state)
	if len(events2) != 1 {
		t.Fatalf("expected 1 event for continuation, got %d", len(events2))
	}
	if events2[0].Type != "content_block_delta" {
		t.Fatalf("event type = %q", events2[0].Type)
	}
}

func TestCanonicalToAnthropicStreamEvents_ToolCallDelta(t *testing.T) {
	state := NewAnthropicStreamState()

	chunk := &StreamChunk{
		ID:    "msg_2",
		Model: "claude-sonnet-4",
		Index: 0,
		Delta: &ContentBlock{
			Type: "tool_call",
			ToolCall: &ToolCall{
				ID:        "toolu_01",
				Name:      "get_weather",
				Arguments: `{"location":"Tokyo"}`,
			},
		},
	}
	events := CanonicalToAnthropicStreamEvents(chunk, state)

	// Should emit: message_start, content_block_start, content_block_delta
	if len(events) != 3 {
		t.Fatalf("expected 3 events, got %d", len(events))
	}
	if events[1].Type != "content_block_start" {
		t.Fatalf("event[1] type = %q", events[1].Type)
	}
	if events[1].ContentBlock == nil || events[1].ContentBlock.Type != "tool_use" {
		t.Fatalf("content_block type = %+v", events[1].ContentBlock)
	}
	if events[2].Delta.Type != "input_json_delta" {
		t.Fatalf("delta type = %q", events[2].Delta.Type)
	}
}

func TestCanonicalToAnthropicStreamEvents_ThinkingDelta(t *testing.T) {
	state := NewAnthropicStreamState()

	chunk := &StreamChunk{
		ID:    "msg_3",
		Model: "claude-sonnet-4",
		Index: 0,
		Delta: &ContentBlock{
			Type:     "thinking",
			Thinking: "Hmm, let me think...",
		},
	}
	events := CanonicalToAnthropicStreamEvents(chunk, state)

	// Should emit: message_start, content_block_start, content_block_delta
	if len(events) != 3 {
		t.Fatalf("expected 3 events, got %d", len(events))
	}
	if events[1].ContentBlock.Type != "thinking" {
		t.Fatalf("content_block type = %q", events[1].ContentBlock.Type)
	}
	if events[2].Delta.Type != "thinking_delta" {
		t.Fatalf("delta type = %q", events[2].Delta.Type)
	}
	if events[2].Delta.Thinking != "Hmm, let me think..." {
		t.Fatalf("thinking = %q", events[2].Delta.Thinking)
	}
}

func TestCanonicalToAnthropicStreamEvents_Finish(t *testing.T) {
	state := NewAnthropicStreamState()

	// First, start a message with a text delta
	chunk1 := &StreamChunk{
		ID:     "msg_4",
		Model:  "claude-sonnet-4",
		Index:  0,
		Delta:  &ContentBlock{Type: "text", Text: "Hi"},
		Finish: FinishStop,
	}
	events := CanonicalToAnthropicStreamEvents(chunk1, state)

	// Should emit: message_start, content_block_start, content_block_delta,
	//              content_block_stop, message_delta, message_stop
	if len(events) != 6 {
		t.Fatalf("expected 6 events, got %d", len(events))
	}
	if events[3].Type != "content_block_stop" {
		t.Fatalf("event[3] type = %q", events[3].Type)
	}
	if events[4].Type != "message_delta" {
		t.Fatalf("event[4] type = %q", events[4].Type)
	}
	if events[4].Delta.StopReason != "end_turn" {
		t.Fatalf("stop_reason = %q", events[4].Delta.StopReason)
	}
	if events[5].Type != "message_stop" {
		t.Fatalf("event[5] type = %q", events[5].Type)
	}
}

func TestCanonicalToAnthropicStreamEvents_NilDeltaFinish(t *testing.T) {
	state := NewAnthropicStreamState()

	// First start a message
	chunk1 := &StreamChunk{
		ID:     "msg_5",
		Model:  "claude-sonnet-4",
		Index:  0,
		Delta:  &ContentBlock{Type: "text", Text: "Hi"},
	}
	CanonicalToAnthropicStreamEvents(chunk1, state)

	// Now send finish with nil delta
	chunk2 := &StreamChunk{
		ID:     "msg_5",
		Model:  "claude-sonnet-4",
		Index:  0,
		Delta:  nil,
		Finish: FinishStop,
	}
	events := CanonicalToAnthropicStreamEvents(chunk2, state)

	// Should emit: message_delta (with stop), message_stop
	if len(events) != 2 {
		t.Fatalf("expected 2 events, got %d", len(events))
	}
	if events[0].Type != "message_delta" {
		t.Fatalf("event[0] type = %q", events[0].Type)
	}
	if events[0].Delta.StopReason != "end_turn" {
		t.Fatalf("stop_reason = %q", events[0].Delta.StopReason)
	}
	if events[1].Type != "message_stop" {
		t.Fatalf("event[1] type = %q", events[1].Type)
	}
}

func TestCanonicalToAnthropicStreamEvents_EmptyTextDelta(t *testing.T) {
	state := NewAnthropicStreamState()

	chunk := &StreamChunk{
		ID:     "msg_6",
		Model:  "claude-sonnet-4",
		Index:  0,
		Delta:  &ContentBlock{Type: "text", Text: ""},
	}
	events := CanonicalToAnthropicStreamEvents(chunk, state)

	// Should still emit start and delta even with empty text
	if len(events) != 3 {
		t.Fatalf("expected 3 events, got %d", len(events))
	}
	if events[2].Delta.Text != "" {
		t.Fatalf("delta text = %q, want empty", events[2].Delta.Text)
	}
}

func TestCanonicalToAnthropicStreamEvents_MultipleBlocks(t *testing.T) {
	state := NewAnthropicStreamState()

	// First block: text with finish
	chunk1 := &StreamChunk{
		ID:     "msg_7",
		Model:  "claude-sonnet-4",
		Index:  0,
		Delta:  &ContentBlock{Type: "text", Text: "Hello"},
		Finish: FinishStop,
	}
	events1 := CanonicalToAnthropicStreamEvents(chunk1, state)
	// message_start + content_block_start + content_block_delta + content_block_stop + message_delta + message_stop
	if len(events1) != 6 {
		t.Fatalf("expected 6 events, got %d", len(events1))
	}
	// After finish, BlockIndex should be incremented and InBlock reset
	if state.BlockIndex != 1 {
		t.Fatalf("BlockIndex = %d, want 1", state.BlockIndex)
	}
	if state.InBlock != false {
		t.Fatalf("InBlock = %v, want false", state.InBlock)
	}
}

// --- extractAnthropicSystem additional tests ---

func TestExtractAnthropicSystem_TextBlocks(t *testing.T) {
	raw := json.RawMessage(`[{"type":"text","text":"Part 1"},{"type":"text","text":"Part 2"}]`)
	got := extractAnthropicSystem(raw)
	if got != "Part 1\nPart 2" {
		t.Fatalf("got %q, want %q", got, "Part 1\nPart 2")
	}
}

func TestExtractAnthropicSystem_Empty(t *testing.T) {
	got := extractAnthropicSystem(nil)
	if got != "" {
		t.Fatalf("got %q, want empty", got)
	}
}

func TestExtractAnthropicSystem_RawFallback(t *testing.T) {
	raw := json.RawMessage(`123`)
	got := extractAnthropicSystem(raw)
	if got != "123" {
		t.Fatalf("got %q, want %q", got, "123")
	}
}

// --- anthropicRoleToCanonical ---

func TestAnthropicRoleToCanonical(t *testing.T) {
	tests := []struct {
		input string
		want  Role
	}{
		{"user", RoleUser},
		{"assistant", RoleAssistant},
		{"system", RoleUser}, // default
		{"", RoleUser},       // default
	}
	for _, tt := range tests {
		t.Run(tt.input, func(t *testing.T) {
			got := anthropicRoleToCanonical(tt.input)
			if got != tt.want {
				t.Fatalf("anthropicRoleToCanonical(%q) = %q, want %q", tt.input, got, tt.want)
			}
		})
	}
}

// --- AnthropicToCanonical additional edge cases ---

func TestAnthropicToCanonical_SystemTextBlocks(t *testing.T) {
	blocks := []map[string]string{
		{"type": "text", "text": "Part 1"},
		{"type": "text", "text": "Part 2"},
	}
	sysRaw, _ := json.Marshal(blocks)
	ar := &AnthropicRequest{
		Model:     "claude-sonnet-4",
		MaxTokens: 1024,
		System:    sysRaw,
		Messages: []AnthropicMessage{
			{Role: "user", Content: json.RawMessage(`"Hi"`)},
		},
	}
	req, err := AnthropicToCanonical(ar)
	if err != nil {
		t.Fatal(err)
	}
	if req.System != "Part 1\nPart 2" {
		t.Fatalf("system = %q", req.System)
	}
}

func TestAnthropicToCanonical_Thinking(t *testing.T) {
	ar := &AnthropicRequest{
		Model:     "claude-sonnet-4",
		MaxTokens: 1024,
		Messages: []AnthropicMessage{
			{Role: "user", Content: json.RawMessage(`"Think about it"`)},
		},
		Thinking: &AnthropicThinking{
			Type:         "enabled",
			BudgetTokens: 5000,
		},
	}
	req, err := AnthropicToCanonical(ar)
	if err != nil {
		t.Fatal(err)
	}
	if req.ThinkingBudget != 5000 {
		t.Fatalf("thinking_budget = %d, want 5000", req.ThinkingBudget)
	}
}

func TestAnthropicToCanonical_Metadata(t *testing.T) {
	ar := &AnthropicRequest{
		Model:     "claude-sonnet-4",
		MaxTokens: 1024,
		Messages: []AnthropicMessage{
			{Role: "user", Content: json.RawMessage(`"Hi"`)},
		},
		Metadata: &AnthropicMetadata{UserID: "user123"},
	}
	req, err := AnthropicToCanonical(ar)
	if err != nil {
		t.Fatal(err)
	}
	if req.Metadata == nil || req.Metadata["user_id"] != "user123" {
		t.Fatalf("metadata = %+v", req.Metadata)
	}
}

func TestAnthropicToCanonical_StopSeqs(t *testing.T) {
	ar := &AnthropicRequest{
		Model:     "claude-sonnet-4",
		MaxTokens: 1024,
		Messages: []AnthropicMessage{
			{Role: "user", Content: json.RawMessage(`"Hi"`)},
		},
		StopSeqs: []string{"END"},
	}
	req, err := AnthropicToCanonical(ar)
	if err != nil {
		t.Fatal(err)
	}
	if len(req.StopSeqs) != 1 || req.StopSeqs[0] != "END" {
		t.Fatalf("stop_seqs = %+v", req.StopSeqs)
	}
}

func TestAnthropicToCanonical_ToolChoice(t *testing.T) {
	ar := &AnthropicRequest{
		Model:     "claude-sonnet-4",
		MaxTokens: 1024,
		Messages: []AnthropicMessage{
			{Role: "user", Content: json.RawMessage(`"Hi"`)},
		},
		ToolChoice: "auto",
	}
	req, err := AnthropicToCanonical(ar)
	if err != nil {
		t.Fatal(err)
	}
	if req.ToolChoice == nil || req.ToolChoice.Type != "auto" {
		t.Fatalf("tool_choice = %+v", req.ToolChoice)
	}
}

func TestAnthropicToCanonical_ImageURL(t *testing.T) {
	blocks := []AnthropicContentBlock{
		{
			Type: "image",
			Source: &AnthropicSource{
				Type: "url",
				URL:  "https://example.com/img.png",
			},
		},
	}
	content, _ := json.Marshal(blocks)
	ar := &AnthropicRequest{
		Model:     "claude-sonnet-4",
		MaxTokens: 1024,
		Messages: []AnthropicMessage{
			{Role: "user", Content: content},
		},
	}
	req, err := AnthropicToCanonical(ar)
	if err != nil {
		t.Fatal(err)
	}
	img := req.Messages[0].Content[0].Image
	if img.SourceType != "url" || img.URL != "https://example.com/img.png" {
		t.Fatalf("image = %+v", img)
	}
}

func TestAnthropicToCanonical_ThinkingBlock(t *testing.T) {
	blocks := []AnthropicContentBlock{
		{
			Type:      "thinking",
			Thinking:  "I am thinking...",
			Signature: "sig_123",
		},
	}
	content, _ := json.Marshal(blocks)
	ar := &AnthropicRequest{
		Model:     "claude-sonnet-4",
		MaxTokens: 1024,
		Messages: []AnthropicMessage{
			{Role: "assistant", Content: content},
		},
	}
	req, err := AnthropicToCanonical(ar)
	if err != nil {
		t.Fatal(err)
	}
	thinkBlock := req.Messages[0].Content[0]
	if thinkBlock.Type != "thinking" {
		t.Fatalf("type = %q", thinkBlock.Type)
	}
	if thinkBlock.Thinking != "I am thinking..." {
		t.Fatalf("thinking = %q", thinkBlock.Thinking)
	}
	if thinkBlock.Signature != "sig_123" {
		t.Fatalf("signature = %q", thinkBlock.Signature)
	}
}

func TestAnthropicToCanonical_UnsupportedContent(t *testing.T) {
	ar := &AnthropicRequest{
		Model:     "claude-sonnet-4",
		MaxTokens: 1024,
		Messages: []AnthropicMessage{
			{Role: "user", Content: json.RawMessage(`123`)},
		},
	}
	_, err := AnthropicToCanonical(ar)
	if err == nil {
		t.Fatal("expected error for unsupported content")
	}
}

// --- CanonicalToAnthropicResponse edge cases ---

func TestCanonicalToAnthropicResponse_Thinking(t *testing.T) {
	resp := &Response{
		ID:    "msg_think",
		Model: "claude-sonnet-4",
		Choices: []Choice{{
			Index: 0,
			Message: Message{
				Role: RoleAssistant,
				Content: []ContentBlock{{
					Type:      "thinking",
					Thinking:  "Let me reason...",
					Signature: "sig_abc",
				}},
			},
			FinishReason: FinishStop,
		}},
		Usage: Usage{},
	}
	ar := CanonicalToAnthropicResponse(resp)
	if len(ar.Content) != 1 {
		t.Fatal("expected 1 content block")
	}
	if ar.Content[0].Type != "thinking" {
		t.Fatalf("type = %q", ar.Content[0].Type)
	}
	if ar.Content[0].Thinking != "Let me reason..." {
		t.Fatalf("thinking = %q", ar.Content[0].Thinking)
	}
	if ar.Content[0].Signature != "sig_abc" {
		t.Fatalf("signature = %q", ar.Content[0].Signature)
	}
}

func TestCanonicalToAnthropicResponse_EmptyContent(t *testing.T) {
	resp := &Response{
		ID:    "msg_empty",
		Model: "claude-sonnet-4",
		Choices: []Choice{{
			Index:        0,
			Message:      Message{Role: RoleAssistant, Content: []ContentBlock{}},
			FinishReason: FinishStop,
		}},
		Usage: Usage{},
	}
	ar := CanonicalToAnthropicResponse(resp)
	if len(ar.Content) != 1 {
		t.Fatalf("expected 1 fallback content block, got %d", len(ar.Content))
	}
	if ar.Content[0].Type != "text" || ar.Content[0].Text != "" {
		t.Fatalf("fallback content = %+v", ar.Content[0])
	}
}

func TestCanonicalToAnthropicResponse_ToolCallInvalidArgs(t *testing.T) {
	resp := &Response{
		ID:    "msg_bad_args",
		Model: "claude-sonnet-4",
		Choices: []Choice{{
			Index: 0,
			Message: Message{
				Role: RoleAssistant,
				Content: []ContentBlock{{
					Type: "tool_call",
					ToolCall: &ToolCall{
						ID:        "toolu_bad",
						Name:      "bad_fn",
						Arguments: `not valid json`,
					},
				}},
			},
			FinishReason: FinishToolCall,
		}},
		Usage: Usage{},
	}
	ar := CanonicalToAnthropicResponse(resp)
	if len(ar.Content) != 1 {
		t.Fatal("expected 1 content block")
	}
	if ar.Content[0].Type != "tool_use" {
		t.Fatalf("type = %q", ar.Content[0].Type)
	}
	// When args are invalid JSON, they should be passed as raw
	if string(ar.Content[0].Input) != "not valid json" {
		t.Fatalf("input = %q", string(ar.Content[0].Input))
	}
}

func TestCanonicalToAnthropicResponse_ToolCallEmptyArgs(t *testing.T) {
	resp := &Response{
		ID:    "msg_empty_args",
		Model: "claude-sonnet-4",
		Choices: []Choice{{
			Index: 0,
			Message: Message{
				Role: RoleAssistant,
				Content: []ContentBlock{{
					Type: "tool_call",
					ToolCall: &ToolCall{
						ID:        "toolu_empty",
						Name:      "empty_fn",
						Arguments: "",
					},
				}},
			},
			FinishReason: FinishToolCall,
		}},
		Usage: Usage{},
	}
	ar := CanonicalToAnthropicResponse(resp)
	// Empty args should result in empty object
	if string(ar.Content[0].Input) != `{}` {
		t.Fatalf("input = %q", string(ar.Content[0].Input))
	}
}

// --- parseAnthropicContent additional tests ---

func TestParseAnthropicContent_Empty(t *testing.T) {
	blocks, err := parseAnthropicContent(nil, "user")
	if err != nil {
		t.Fatal(err)
	}
	if len(blocks) != 1 || blocks[0].Text != "" {
		t.Fatalf("blocks = %+v", blocks)
	}
}

func TestParseAnthropicContent_EmptyBlocks(t *testing.T) {
	raw := json.RawMessage(`[]`)
	blocks, err := parseAnthropicContent(raw, "user")
	if err != nil {
		t.Fatal(err)
	}
	if len(blocks) != 1 || blocks[0].Text != "" {
		t.Fatalf("blocks = %+v", blocks)
	}
}

// =============================================================================
// gemini.go tests
// =============================================================================

// --- canonicalToGeminiFinish ---

func TestCanonicalToGeminiFinish(t *testing.T) {
	tests := []struct {
		input FinishReason
		want  string
	}{
		{FinishStop, "STOP"},
		{FinishLength, "MAX_TOKENS"},
		{FinishToolCall, "STOP"},
		{FinishSafety, "SAFETY"},
		{FinishReason("unknown"), "STOP"},
		{FinishReason(""), "STOP"},
	}
	for _, tt := range tests {
		t.Run(string(tt.input), func(t *testing.T) {
			got := canonicalToGeminiFinish(tt.input)
			if got != tt.want {
				t.Fatalf("canonicalToGeminiFinish(%q) = %q, want %q", tt.input, got, tt.want)
			}
		})
	}
}

// --- CanonicalToGeminiStreamChunk ---

func TestCanonicalToGeminiStreamChunk_TextDelta(t *testing.T) {
	chunk := &StreamChunk{
		ID:     "chunk-1",
		Model:  "gemini-2.5-flash",
		Index:  0,
		Delta:  &ContentBlock{Type: "text", Text: "Hello"},
		Finish: "",
	}
	got := CanonicalToGeminiStreamChunk(chunk)
	if len(got.Candidates) != 1 {
		t.Fatal("expected 1 candidate")
	}
	if got.Candidates[0].Content.Parts[0].Text != "Hello" {
		t.Fatalf("text = %q", got.Candidates[0].Content.Parts[0].Text)
	}
	if got.Candidates[0].FinishReason != "" {
		t.Fatalf("finish_reason should be empty, got %q", got.Candidates[0].FinishReason)
	}
}

func TestCanonicalToGeminiStreamChunk_WithFinish(t *testing.T) {
	chunk := &StreamChunk{
		ID:     "chunk-2",
		Model:  "gemini-2.5-flash",
		Index:  0,
		Delta:  &ContentBlock{Type: "text", Text: "Hi"},
		Finish: FinishStop,
	}
	got := CanonicalToGeminiStreamChunk(chunk)
	if got.Candidates[0].FinishReason != "STOP" {
		t.Fatalf("finish_reason = %q", got.Candidates[0].FinishReason)
	}
}

func TestCanonicalToGeminiStreamChunk_NilDelta(t *testing.T) {
	chunk := &StreamChunk{
		ID:     "chunk-3",
		Model:  "gemini-2.5-flash",
		Index:  0,
		Delta:  nil,
	}
	got := CanonicalToGeminiStreamChunk(chunk)
	// Should have empty text part as fallback
	if got.Candidates[0].Content.Parts[0].Text != "" {
		t.Fatalf("text = %q, want empty", got.Candidates[0].Content.Parts[0].Text)
	}
}

func TestCanonicalToGeminiStreamChunk_ToolCallDelta(t *testing.T) {
	chunk := &StreamChunk{
		ID:    "chunk-4",
		Model: "gemini-2.5-flash",
		Index: 0,
		Delta: &ContentBlock{
			Type: "tool_call",
			ToolCall: &ToolCall{
				ID:        "call_1",
				Name:      "search",
				Arguments: `{"q":"test"}`,
			},
		},
	}
	got := CanonicalToGeminiStreamChunk(chunk)
	if got.Candidates[0].Content.Parts[0].FunctionCall == nil {
		t.Fatal("expected FunctionCall part")
	}
	if got.Candidates[0].Content.Parts[0].FunctionCall.Name != "search" {
		t.Fatalf("name = %q", got.Candidates[0].Content.Parts[0].FunctionCall.Name)
	}
}

// --- canonicalBlockToGeminiParts additional tests ---

func TestCanonicalBlockToGeminiParts_Image(t *testing.T) {
	block := ContentBlock{
		Type: "image",
		Image: &ImageData{
			SourceType: "base64",
			Data:       "iVBORw0KGgo=",
			MIMEType:   "image/png",
		},
	}
	parts := canonicalBlockToGeminiParts(block)
	if len(parts) != 1 {
		t.Fatalf("expected 1 part, got %d", len(parts))
	}
	if parts[0].InlineData == nil {
		t.Fatal("expected InlineData")
	}
	if parts[0].InlineData.Data != "iVBORw0KGgo=" {
		t.Fatalf("data = %q", parts[0].InlineData.Data)
	}
}

func TestCanonicalBlockToGeminiParts_ToolResult(t *testing.T) {
	block := ContentBlock{
		Type: "tool_result",
		ToolResult: &ToolResult{
			ToolCallID: "call_1",
			Content:    `{"result":"ok"}`,
		},
	}
	parts := canonicalBlockToGeminiParts(block)
	if len(parts) != 1 {
		t.Fatalf("expected 1 part, got %d", len(parts))
	}
	if parts[0].FunctionResponse == nil {
		t.Fatal("expected FunctionResponse")
	}
	if parts[0].FunctionResponse.ID != "call_1" {
		t.Fatalf("id = %q", parts[0].FunctionResponse.ID)
	}
}

func TestCanonicalBlockToGeminiParts_Thinking(t *testing.T) {
	block := ContentBlock{
		Type:     "thinking",
		Thinking: "Let me think about this...",
	}
	parts := canonicalBlockToGeminiParts(block)
	if len(parts) != 1 {
		t.Fatalf("expected 1 part, got %d", len(parts))
	}
	if parts[0].Text != "Let me think about this..." {
		t.Fatalf("text = %q", parts[0].Text)
	}
}

func TestCanonicalBlockToGeminiParts_UnknownType(t *testing.T) {
	block := ContentBlock{Type: "unknown"}
	parts := canonicalBlockToGeminiParts(block)
	if len(parts) != 1 {
		t.Fatalf("expected 1 part, got %d", len(parts))
	}
	if parts[0].Text != "" {
		t.Fatalf("expected empty fallback text, got %q", parts[0].Text)
	}
}

func TestCanonicalBlockToGeminiParts_ImageNil(t *testing.T) {
	block := ContentBlock{Type: "image", Image: nil}
	parts := canonicalBlockToGeminiParts(block)
	// Should return fallback empty text
	if len(parts) != 1 || parts[0].Text != "" {
		t.Fatalf("expected fallback part, got %+v", parts)
	}
}

func TestCanonicalBlockToGeminiParts_ToolCallNil(t *testing.T) {
	block := ContentBlock{Type: "tool_call", ToolCall: nil}
	parts := canonicalBlockToGeminiParts(block)
	// Should return fallback empty text
	if len(parts) != 1 || parts[0].Text != "" {
		t.Fatalf("expected fallback part, got %+v", parts)
	}
}

func TestCanonicalBlockToGeminiParts_ToolResultNil(t *testing.T) {
	block := ContentBlock{Type: "tool_result", ToolResult: nil}
	parts := canonicalBlockToGeminiParts(block)
	// Should return fallback empty text
	if len(parts) != 1 || parts[0].Text != "" {
		t.Fatalf("expected fallback part, got %+v", parts)
	}
}

// --- geminiRoleToCanonical ---

func TestGeminiRoleToCanonical(t *testing.T) {
	tests := []struct {
		input string
		want  Role
	}{
		{"model", RoleAssistant},
		{"user", RoleUser},
		{"MODEL", RoleAssistant}, // case-insensitive
		{"", RoleUser},           // default
		{"system", RoleUser},     // default
	}
	for _, tt := range tests {
		t.Run(tt.input, func(t *testing.T) {
			got := geminiRoleToCanonical(tt.input)
			if got != tt.want {
				t.Fatalf("geminiRoleToCanonical(%q) = %q, want %q", tt.input, got, tt.want)
			}
		})
	}
}

// --- GeminiToCanonical additional edge cases ---

func TestGeminiToCanonical_GenerationConfig(t *testing.T) {
	temp := 0.5
	topP := 0.9
	gr := &GeminiRequest{
		Contents: []GeminiContent{
			{Role: "user", Parts: []GeminiPart{{Text: "Hi"}}},
		},
		GenerationConfig: &GeminiGenerationConfig{
			Temperature:     &temp,
			TopP:            &topP,
			MaxOutputTokens: 200,
			StopSequences:   []string{"END"},
		},
	}
	req, err := GeminiToCanonical(gr, "gemini-2.5-flash")
	if err != nil {
		t.Fatal(err)
	}
	if req.Temperature == nil || *req.Temperature != 0.5 {
		t.Fatalf("temperature = %+v", req.Temperature)
	}
	if req.TopP == nil || *req.TopP != 0.9 {
		t.Fatalf("top_p = %+v", req.TopP)
	}
	if req.MaxTokens != 200 {
		t.Fatalf("max_tokens = %d", req.MaxTokens)
	}
	if len(req.StopSeqs) != 1 || req.StopSeqs[0] != "END" {
		t.Fatalf("stop_seqs = %+v", req.StopSeqs)
	}
}

func TestGeminiToCanonical_ToolConfigAny(t *testing.T) {
	gr := &GeminiRequest{
		Contents: []GeminiContent{
			{Role: "user", Parts: []GeminiPart{{Text: "Hi"}}},
		},
		ToolConfig: &GeminiToolConfig{
			FunctionCallingConfig: &GeminiFunctionCallingConfig{
				Mode:                 "ANY",
				AllowedFunctionNames: []string{"search"},
			},
		},
	}
	req, err := GeminiToCanonical(gr, "gemini-2.5-flash")
	if err != nil {
		t.Fatal(err)
	}
	if req.ToolChoice == nil || req.ToolChoice.Type != "required" {
		t.Fatalf("tool_choice = %+v", req.ToolChoice)
	}
	if req.ToolChoice.Name != "search" {
		t.Fatalf("tool_choice name = %q", req.ToolChoice.Name)
	}
}

func TestGeminiToCanonical_ToolConfigNone(t *testing.T) {
	gr := &GeminiRequest{
		Contents: []GeminiContent{
			{Role: "user", Parts: []GeminiPart{{Text: "Hi"}}},
		},
		ToolConfig: &GeminiToolConfig{
			FunctionCallingConfig: &GeminiFunctionCallingConfig{
				Mode: "NONE",
			},
		},
	}
	req, err := GeminiToCanonical(gr, "gemini-2.5-flash")
	if err != nil {
		t.Fatal(err)
	}
	if req.ToolChoice == nil || req.ToolChoice.Type != "none" {
		t.Fatalf("tool_choice = %+v", req.ToolChoice)
	}
}

func TestGeminiToCanonical_InlineData(t *testing.T) {
	gr := &GeminiRequest{
		Contents: []GeminiContent{
			{
				Role: "user",
				Parts: []GeminiPart{{
					InlineData: &GeminiInlineData{
						Data:     "iVBORw0KGgo=",
						MIMEType: "image/png",
					},
				}},
			},
		},
	}
	req, err := GeminiToCanonical(gr, "gemini-2.5-flash")
	if err != nil {
		t.Fatal(err)
	}
	img := req.Messages[0].Content[0]
	if img.Type != "image" {
		t.Fatalf("type = %q", img.Type)
	}
	if img.Image.Data != "iVBORw0KGgo=" {
		t.Fatalf("data = %q", img.Image.Data)
	}
	if img.Image.MIMEType != "image/png" {
		t.Fatalf("mime = %q", img.Image.MIMEType)
	}
}

func TestGeminiToCanonical_EmptyPart(t *testing.T) {
	gr := &GeminiRequest{
		Contents: []GeminiContent{
			{Role: "user", Parts: []GeminiPart{{}}},
		},
	}
	req, err := GeminiToCanonical(gr, "gemini-2.5-flash")
	if err != nil {
		t.Fatal(err)
	}
	// Empty part should produce a text block with empty text
	if len(req.Messages[0].Content) != 1 {
		t.Fatalf("expected 1 block, got %d", len(req.Messages[0].Content))
	}
	if req.Messages[0].Content[0].Type != "text" {
		t.Fatalf("type = %q", req.Messages[0].Content[0].Type)
	}
}

// =============================================================================
// canonical.go type tests (ensuring struct initialization and JSON behavior)
// =============================================================================

func TestCanonicalRequest_EmptyMessages(t *testing.T) {
	or := &OpenAIRequest{
		Model:    "gpt-4.1",
		Messages: []OpenAIMessage{},
	}
	req, err := OpenAIToCanonical(or)
	if err != nil {
		t.Fatal(err)
	}
	if len(req.Messages) != 0 {
		t.Fatalf("expected 0 messages, got %d", len(req.Messages))
	}
}

func TestCanonicalRequest_SystemUserAssistantMessages(t *testing.T) {
	or := &OpenAIRequest{
		Model: "gpt-4.1",
		Messages: []OpenAIMessage{
			{Role: "system", Content: json.RawMessage(`"Be helpful"`)},
			{Role: "user", Content: json.RawMessage(`"Hello"`)},
			{Role: "assistant", Content: json.RawMessage(`"Hi"`)},
			{Role: "user", Content: json.RawMessage(`"How are you?"`)},
		},
	}
	req, err := OpenAIToCanonical(or)
	if err != nil {
		t.Fatal(err)
	}
	if req.System != "Be helpful" {
		t.Fatalf("system = %q", req.System)
	}
	// System message is extracted, so 3 messages remain
	if len(req.Messages) != 3 {
		t.Fatalf("expected 3 messages, got %d", len(req.Messages))
	}
	if req.Messages[0].Role != RoleUser {
		t.Fatalf("msg[0] role = %q", req.Messages[0].Role)
	}
	if req.Messages[0].Content[0].Text != "Hello" {
		t.Fatalf("msg[0] text = %q", req.Messages[0].Content[0].Text)
	}
	if req.Messages[1].Role != RoleAssistant {
		t.Fatalf("msg[1] role = %q", req.Messages[1].Role)
	}
	if req.Messages[1].Content[0].Text != "Hi" {
		t.Fatalf("msg[1] text = %q", req.Messages[1].Content[0].Text)
	}
}

func TestCanonicalRequest_ToolCallAndToolResult(t *testing.T) {
	// Build a conversation with tool_call and tool_result via OpenAI format
	or := &OpenAIRequest{
		Model: "gpt-4.1",
		Messages: []OpenAIMessage{
			{Role: "user", Content: json.RawMessage(`"Search for cats"`)},
			{
				Role:    "assistant",
				Content: json.RawMessage(`null`),
				ToolCalls: []OpenAIToolCall{{
					ID:   "call_search",
					Type: "function",
					Function: OpenAIFuncCall{
						Name:      "web_search",
						Arguments: `{"query":"cats"}`,
					},
				}},
			},
			{
				Role:       "tool",
				Content:    json.RawMessage(`"Found 10 results"`),
				ToolCallID: "call_search",
			},
		},
	}
	req, err := OpenAIToCanonical(or)
	if err != nil {
		t.Fatal(err)
	}
	// Message 1 (assistant): tool_call
	if req.Messages[1].Content[0].Type != "tool_call" {
		t.Fatalf("expected tool_call, got %q", req.Messages[1].Content[0].Type)
	}
	if req.Messages[1].Content[0].ToolCall.ID != "call_search" {
		t.Fatalf("tool_call id = %q", req.Messages[1].Content[0].ToolCall.ID)
	}
	if req.Messages[1].Content[0].ToolCall.Name != "web_search" {
		t.Fatalf("tool_call name = %q", req.Messages[1].Content[0].ToolCall.Name)
	}

	// Message 2 (user): tool_result
	if req.Messages[2].Content[0].Type != "tool_result" {
		t.Fatalf("expected tool_result, got %q", req.Messages[2].Content[0].Type)
	}
	if req.Messages[2].Content[0].ToolResult.ToolCallID != "call_search" {
		t.Fatalf("tool_result id = %q", req.Messages[2].Content[0].ToolResult.ToolCallID)
	}
	if req.Messages[2].Content[0].ToolResult.Content != "Found 10 results" {
		t.Fatalf("tool_result content = %q", req.Messages[2].Content[0].ToolResult.Content)
	}
}

func TestCanonicalRequest_ImageContent(t *testing.T) {
	// OpenAI image content
	content, _ := json.Marshal([]OpenAIContentPart{
		{Type: "text", Text: "Look at this"},
		{Type: "image_url", ImageURL: &OpenAIImageURL{
			URL: "data:image/jpeg;base64,/9j/4AAQ",
		}},
	})
	or := &OpenAIRequest{
		Model:    "gpt-4.1",
		Messages: []OpenAIMessage{{Role: "user", Content: content}},
	}
	req, err := OpenAIToCanonical(or)
	if err != nil {
		t.Fatal(err)
	}
	if len(req.Messages[0].Content) != 2 {
		t.Fatalf("expected 2 blocks, got %d", len(req.Messages[0].Content))
	}
	if req.Messages[0].Content[0].Type != "text" {
		t.Fatalf("block[0] type = %q", req.Messages[0].Content[0].Type)
	}
	if req.Messages[0].Content[1].Type != "image" {
		t.Fatalf("block[1] type = %q", req.Messages[0].Content[1].Type)
	}
	if req.Messages[0].Content[1].Image.SourceType != "base64" {
		t.Fatalf("source_type = %q", req.Messages[0].Content[1].Image.SourceType)
	}
	if req.Messages[0].Content[1].Image.MIMEType != "image/jpeg" {
		t.Fatalf("mime_type = %q", req.Messages[0].Content[1].Image.MIMEType)
	}
	if req.Messages[0].Content[1].Image.Data != "/9j/4AAQ" {
		t.Fatalf("data = %q", req.Messages[0].Content[1].Image.Data)
	}
}

// --- Anthropic tool_call + tool_result via canonical ---

func TestCanonicalRequest_AnthropicToolCallAndResult(t *testing.T) {
	ar := &AnthropicRequest{
		Model:     "claude-sonnet-4",
		MaxTokens: 1024,
		Messages: []AnthropicMessage{
			{Role: "user", Content: json.RawMessage(`"Search for cats"`)},
			{
				Role: "assistant",
				Content: func() json.RawMessage {
					blocks := []AnthropicContentBlock{{
						Type:  "tool_use",
						ID:    "toolu_search",
						Name:  "web_search",
						Input: json.RawMessage(`{"query":"cats"}`),
					}}
					b, _ := json.Marshal(blocks)
					return b
				}(),
			},
			{
				Role: "user",
				Content: func() json.RawMessage {
					blocks := []AnthropicContentBlock{{
						Type:      "tool_result",
						ToolUseID: "toolu_search",
						Content:   json.RawMessage(`"Found 10 results"`),
						IsError:   true,
					}}
					b, _ := json.Marshal(blocks)
					return b
				}(),
			},
		},
	}
	req, err := AnthropicToCanonical(ar)
	if err != nil {
		t.Fatal(err)
	}
	// Message 1 (assistant): tool_call
	if req.Messages[1].Content[0].Type != "tool_call" {
		t.Fatalf("expected tool_call, got %q", req.Messages[1].Content[0].Type)
	}
	if req.Messages[1].Content[0].ToolCall.ID != "toolu_search" {
		t.Fatalf("tool_call id = %q", req.Messages[1].Content[0].ToolCall.ID)
	}

	// Message 2 (user): tool_result with error flag
	if req.Messages[2].Content[0].Type != "tool_result" {
		t.Fatalf("expected tool_result, got %q", req.Messages[2].Content[0].Type)
	}
	if req.Messages[2].Content[0].ToolResult.ToolCallID != "toolu_search" {
		t.Fatalf("tool_result id = %q", req.Messages[2].Content[0].ToolResult.ToolCallID)
	}
	if req.Messages[2].Content[0].ToolResult.Content != "Found 10 results" {
		t.Fatalf("tool_result content = %q", req.Messages[2].Content[0].ToolResult.Content)
	}
	if !req.Messages[2].Content[0].ToolResult.IsError {
		t.Fatal("tool_result is_error should be true")
	}
}

// --- CanonicalToGeminiResponse edge case: no usage ---

func TestCanonicalToGeminiResponse_NoUsage(t *testing.T) {
	resp := &Response{
		ID:    "resp-no-usage",
		Model: "gemini-2.5-flash",
		Choices: []Choice{{
			Index: 0,
			Message: Message{
				Role:    RoleAssistant,
				Content: []ContentBlock{{Type: "text", Text: "Hi"}},
			},
			FinishReason: FinishStop,
		}},
		Usage: Usage{},
	}
	gr := CanonicalToGeminiResponse(resp)
	if gr.UsageMetadata != nil {
		t.Fatalf("expected nil UsageMetadata when no tokens used, got %+v", gr.UsageMetadata)
	}
}
