package transformer

import (
	"encoding/json"
	"strings"
	"testing"
)

// --- Gemini Transformer Tests ---

func TestGeminiToCanonical_BasicText(t *testing.T) {
	gr := &GeminiRequest{
		Contents: []GeminiContent{
			{Role: "user", Parts: []GeminiPart{{Text: "Hello"}}},
			{Role: "model", Parts: []GeminiPart{{Text: "Hi there!"}}},
			{Role: "user", Parts: []GeminiPart{{Text: "How are you?"}}},
		},
	}
	req, err := GeminiToCanonical(gr, "gemini-2.5-flash")
	if err != nil {
		t.Fatal(err)
	}
	if req.Model != "gemini-2.5-flash" {
		t.Fatalf("model = %q", req.Model)
	}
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
		t.Fatalf("msg[1] role = %q, expected assistant", req.Messages[1].Role)
	}
}

func TestGeminiToCanonical_SystemInstruction(t *testing.T) {
	gr := &GeminiRequest{
		SystemInstruction: &GeminiContent{
			Parts: []GeminiPart{{Text: "You are helpful."}},
		},
		Contents: []GeminiContent{
			{Role: "user", Parts: []GeminiPart{{Text: "Hi"}}},
		},
	}
	req, err := GeminiToCanonical(gr, "gemini-2.5-flash")
	if err != nil {
		t.Fatal(err)
	}
	if req.System != "You are helpful." {
		t.Fatalf("system = %q", req.System)
	}
}

func TestGeminiToCanonical_ToolCalling(t *testing.T) {
	gr := &GeminiRequest{
		Contents: []GeminiContent{
			{Role: "user", Parts: []GeminiPart{{Text: "Weather in Tokyo?"}}},
			{Role: "model", Parts: []GeminiPart{{
				FunctionCall: &GeminiFunctionCall{
					Name: "get_weather",
					Args: map[string]interface{}{"location": "Tokyo"},
					ID:   "call_1",
				},
			}}},
			{Role: "user", Parts: []GeminiPart{{
				FunctionResponse: &GeminiFunctionResponse{
					Name:     "get_weather",
					ID:       "call_1",
					Response: map[string]interface{}{"temp": "22C"},
				},
			}}},
		},
		Tools: []GeminiToolDeclaration{{
			FunctionDeclarations: []GeminiFunctionDecl{{
				Name:        "get_weather",
				Description: "Get weather",
				Parameters: map[string]interface{}{
					"type": "object",
					"properties": map[string]interface{}{
						"location": map[string]interface{}{"type": "string"},
					},
				},
			}},
		}},
	}
	req, err := GeminiToCanonical(gr, "gemini-2.5-flash")
	if err != nil {
		t.Fatal(err)
	}
	if len(req.Tools) != 1 || req.Tools[0].Name != "get_weather" {
		t.Fatalf("tools = %+v", req.Tools)
	}

	// Model message should have tool_call
	if req.Messages[1].Content[0].Type != "tool_call" {
		t.Fatalf("expected tool_call, got %q", req.Messages[1].Content[0].Type)
	}
	if req.Messages[1].Content[0].ToolCall.Name != "get_weather" {
		t.Fatalf("tool name = %q", req.Messages[1].Content[0].ToolCall.Name)
	}
	if !strings.Contains(req.Messages[1].Content[0].ToolCall.Arguments, "Tokyo") {
		t.Fatalf("tool args = %q", req.Messages[1].Content[0].ToolCall.Arguments)
	}

	// User message should have tool_result
	if req.Messages[2].Content[0].Type != "tool_result" {
		t.Fatalf("expected tool_result, got %q", req.Messages[2].Content[0].Type)
	}
	if req.Messages[2].Content[0].ToolResult.ToolCallID != "call_1" {
		t.Fatalf("tool result id = %q", req.Messages[2].Content[0].ToolResult.ToolCallID)
	}
}

func TestCanonicalToGeminiResponse(t *testing.T) {
	temp := 0.7
	resp := &Response{
		ID:    "resp-1",
		Model: "gemini-2.5-flash",
		Choices: []Choice{{
			Index: 0,
			Message: Message{
				Role:    RoleAssistant,
				Content: []ContentBlock{{Type: "text", Text: "Hello!"}},
			},
			FinishReason: FinishStop,
		}},
		Usage: Usage{InputTokens: 10, OutputTokens: 5},
	}
	gr := CanonicalToGeminiResponse(resp)
	if len(gr.Candidates) != 1 {
		t.Fatal("expected 1 candidate")
	}
	if gr.Candidates[0].Content.Parts[0].Text != "Hello!" {
		t.Fatalf("text = %q", gr.Candidates[0].Content.Parts[0].Text)
	}
	if gr.Candidates[0].FinishReason != "STOP" {
		t.Fatalf("finish = %q", gr.Candidates[0].FinishReason)
	}
	if gr.UsageMetadata == nil || gr.UsageMetadata.PromptTokenCount != 10 {
		t.Fatalf("usage = %+v", gr.UsageMetadata)
	}
	_ = temp
}

// --- OpenAI Transformer Tests ---

func TestOpenAIToCanonical_BasicText(t *testing.T) {
	or := &OpenAIRequest{
		Model: "gpt-4.1",
		Messages: []OpenAIMessage{
			{Role: "system", Content: json.RawMessage(`"You are helpful."`)},
			{Role: "user", Content: json.RawMessage(`"Hello"`)},
			{Role: "assistant", Content: json.RawMessage(`"Hi there!"`)},
			{Role: "user", Content: json.RawMessage(`"How are you?"`)},
		},
	}
	req, err := OpenAIToCanonical(or)
	if err != nil {
		t.Fatal(err)
	}
	if req.System != "You are helpful." {
		t.Fatalf("system = %q", req.System)
	}
	if len(req.Messages) != 3 {
		t.Fatalf("expected 3 messages (system extracted), got %d", len(req.Messages))
	}
	if req.Messages[0].Role != RoleUser {
		t.Fatalf("msg[0] role = %q", req.Messages[0].Role)
	}
	if req.Messages[1].Role != RoleAssistant {
		t.Fatalf("msg[1] role = %q", req.Messages[1].Role)
	}
}

func TestOpenAIToCanonical_ImageContent(t *testing.T) {
	content, _ := json.Marshal([]OpenAIContentPart{
		{Type: "text", Text: "Describe this image"},
		{Type: "image_url", ImageURL: &OpenAIImageURL{
			URL: "data:image/png;base64,iVBORw0KGgo=",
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
	if len(req.Messages) != 1 {
		t.Fatal("expected 1 message")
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
		t.Fatalf("image source = %q", req.Messages[0].Content[1].Image.SourceType)
	}
	if req.Messages[0].Content[1].Image.MIMEType != "image/png" {
		t.Fatalf("image mime = %q", req.Messages[0].Content[1].Image.MIMEType)
	}
}

func TestOpenAIToCanonical_ToolCalling(t *testing.T) {
	or := &OpenAIRequest{
		Model: "gpt-4.1",
		Messages: []OpenAIMessage{
			{Role: "user", Content: json.RawMessage(`"Weather?"`)},
			{
				Role:    "assistant",
				Content: json.RawMessage(`null`),
				ToolCalls: []OpenAIToolCall{{
					ID:   "call_abc",
					Type: "function",
					Function: OpenAIFuncCall{
						Name:      "get_weather",
						Arguments: `{"location":"Tokyo"}`,
					},
				}},
			},
			{
				Role:       "tool",
				Content:    json.RawMessage(`"22C sunny"`),
				ToolCallID: "call_abc",
			},
		},
		Tools: []OpenAITool{{
			Type: "function",
			Function: OpenAIFunction{
				Name:        "get_weather",
				Description: "Get weather",
				Parameters: map[string]interface{}{
					"type": "object",
					"properties": map[string]interface{}{
						"location": map[string]interface{}{"type": "string"},
					},
				},
			},
		}},
	}
	req, err := OpenAIToCanonical(or)
	if err != nil {
		t.Fatal(err)
	}
	// Messages: user, assistant(tool_call), user(tool_result)
	if len(req.Messages) != 3 {
		t.Fatalf("expected 3 messages, got %d", len(req.Messages))
	}
	if req.Messages[1].Content[0].Type != "tool_call" {
		t.Fatalf("expected tool_call, got %q", req.Messages[1].Content[0].Type)
	}
	if req.Messages[1].Content[0].ToolCall.ID != "call_abc" {
		t.Fatalf("tool call id = %q", req.Messages[1].Content[0].ToolCall.ID)
	}
	if req.Messages[2].Content[0].Type != "tool_result" {
		t.Fatalf("expected tool_result, got %q", req.Messages[2].Content[0].Type)
	}
	if req.Messages[2].Content[0].ToolResult.ToolCallID != "call_abc" {
		t.Fatalf("tool result id = %q", req.Messages[2].Content[0].ToolResult.ToolCallID)
	}
}

func TestCanonicalToOpenAIResponse(t *testing.T) {
	resp := &Response{
		ID:    "chatcmpl-1",
		Model: "gpt-4.1",
		Choices: []Choice{{
			Index: 0,
			Message: Message{
				Role:    RoleAssistant,
				Content: []ContentBlock{{Type: "text", Text: "Hello!"}},
			},
			FinishReason: FinishStop,
		}},
		Usage: Usage{InputTokens: 10, OutputTokens: 5},
	}
	or := CanonicalToOpenAIResponse(resp)
	if or.Object != "chat.completion" {
		t.Fatalf("object = %q", or.Object)
	}
	if len(or.Choices) != 1 {
		t.Fatal("expected 1 choice")
	}
	var text string
	json.Unmarshal(or.Choices[0].Message.Content, &text)
	if text != "Hello!" {
		t.Fatalf("text = %q", text)
	}
	if or.Choices[0].FinishReason != "stop" {
		t.Fatalf("finish = %q", or.Choices[0].FinishReason)
	}
	if or.Usage.TotalTokens != 15 {
		t.Fatalf("total tokens = %d", or.Usage.TotalTokens)
	}
}

func TestCanonicalToOpenAIResponse_ToolCalls(t *testing.T) {
	resp := &Response{
		ID:    "chatcmpl-2",
		Model: "gpt-4.1",
		Choices: []Choice{{
			Index: 0,
			Message: Message{
				Role: RoleAssistant,
				Content: []ContentBlock{{
					Type: "tool_call",
					ToolCall: &ToolCall{
						ID:        "call_abc",
						Name:      "get_weather",
						Arguments: `{"location":"Tokyo"}`,
					},
				}},
			},
			FinishReason: FinishToolCall,
		}},
	}
	or := CanonicalToOpenAIResponse(resp)
	if len(or.Choices[0].Message.ToolCalls) != 1 {
		t.Fatal("expected 1 tool call")
	}
	tc := or.Choices[0].Message.ToolCalls[0]
	if tc.ID != "call_abc" {
		t.Fatalf("tool call id = %q", tc.ID)
	}
	if tc.Function.Name != "get_weather" {
		t.Fatalf("function name = %q", tc.Function.Name)
	}
	if or.Choices[0].FinishReason != "tool_calls" {
		t.Fatalf("finish = %q", or.Choices[0].FinishReason)
	}
}

// --- Anthropic Transformer Tests ---

func TestAnthropicToCanonical_BasicText(t *testing.T) {
	ar := &AnthropicRequest{
		Model:     "claude-sonnet-4",
		MaxTokens: 1024,
		System:    json.RawMessage(`"You are helpful."`),
		Messages: []AnthropicMessage{
			{Role: "user", Content: json.RawMessage(`"Hello"`)},
			{Role: "assistant", Content: json.RawMessage(`"Hi there!"`)},
			{Role: "user", Content: json.RawMessage(`"How are you?"`)},
		},
	}
	req, err := AnthropicToCanonical(ar)
	if err != nil {
		t.Fatal(err)
	}
	if req.System != "You are helpful." {
		t.Fatalf("system = %q", req.System)
	}
	if req.MaxTokens != 1024 {
		t.Fatalf("max_tokens = %d", req.MaxTokens)
	}
	if len(req.Messages) != 3 {
		t.Fatalf("expected 3 messages, got %d", len(req.Messages))
	}
	if req.Messages[0].Role != RoleUser {
		t.Fatalf("msg[0] role = %q", req.Messages[0].Role)
	}
	if req.Messages[1].Role != RoleAssistant {
		t.Fatalf("msg[1] role = %q", req.Messages[1].Role)
	}
}

func TestAnthropicToCanonical_ImageContent(t *testing.T) {
	content, _ := json.Marshal([]AnthropicContentBlock{
		{Type: "image", Source: &AnthropicSource{
			Type:      "base64",
			MediaType: "image/png",
			Data:      "iVBORw0KGgo=",
		}},
		{Type: "text", Text: "Describe this image"},
	})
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
	if len(req.Messages[0].Content) != 2 {
		t.Fatalf("expected 2 blocks, got %d", len(req.Messages[0].Content))
	}
	if req.Messages[0].Content[0].Type != "image" {
		t.Fatalf("block[0] type = %q", req.Messages[0].Content[0].Type)
	}
	if req.Messages[0].Content[0].Image.Data != "iVBORw0KGgo=" {
		t.Fatalf("image data = %q", req.Messages[0].Content[0].Image.Data)
	}
	if req.Messages[0].Content[1].Type != "text" {
		t.Fatalf("block[1] type = %q", req.Messages[0].Content[1].Type)
	}
}

func TestAnthropicToCanonical_ToolCalling(t *testing.T) {
	toolInput, _ := json.Marshal(map[string]interface{}{
		"type": "object",
		"properties": map[string]interface{}{
			"location": map[string]interface{}{"type": "string"},
		},
	})
	ar := &AnthropicRequest{
		Model:     "claude-sonnet-4",
		MaxTokens: 1024,
		Messages: []AnthropicMessage{
			{Role: "user", Content: json.RawMessage(`"Weather?"`)},
			{
				Role: "assistant",
				Content: func() json.RawMessage {
					blocks := []AnthropicContentBlock{
						{
							Type:  "tool_use",
							ID:    "toolu_01D7",
							Name:  "get_weather",
							Input: json.RawMessage(`{"location":"Tokyo"}`),
						},
					}
					b, _ := json.Marshal(blocks)
					return b
				}(),
			},
			{
				Role: "user",
				Content: func() json.RawMessage {
					blocks := []AnthropicContentBlock{{
						Type:      "tool_result",
						ToolUseID: "toolu_01D7",
						Content:   json.RawMessage(`"22C sunny"`),
					}}
					b, _ := json.Marshal(blocks)
					return b
				}(),
			},
		},
		Tools: []AnthropicTool{{
			Name:        "get_weather",
			Description: "Get weather",
			InputSchema: toolInput,
		}},
	}
	req, err := AnthropicToCanonical(ar)
	if err != nil {
		t.Fatal(err)
	}

	// Messages: user, assistant(tool_call), user(tool_result)
	if len(req.Messages) != 3 {
		t.Fatalf("expected 3 messages, got %d", len(req.Messages))
	}
	if req.Messages[1].Content[0].Type != "tool_call" {
		t.Fatalf("expected tool_call, got %q", req.Messages[1].Content[0].Type)
	}
	if req.Messages[1].Content[0].ToolCall.ID != "toolu_01D7" {
		t.Fatalf("tool call id = %q", req.Messages[1].Content[0].ToolCall.ID)
	}
	if req.Messages[2].Content[0].Type != "tool_result" {
		t.Fatalf("expected tool_result, got %q", req.Messages[2].Content[0].Type)
	}
	if req.Messages[2].Content[0].ToolResult.ToolCallID != "toolu_01D7" {
		t.Fatalf("tool result id = %q", req.Messages[2].Content[0].ToolResult.ToolCallID)
	}
}

func TestCanonicalToAnthropicResponse(t *testing.T) {
	resp := &Response{
		ID:    "msg_123",
		Model: "claude-sonnet-4",
		Choices: []Choice{{
			Index: 0,
			Message: Message{
				Role:    RoleAssistant,
				Content: []ContentBlock{{Type: "text", Text: "Hello!"}},
			},
			FinishReason: FinishStop,
		}},
		Usage: Usage{InputTokens: 10, OutputTokens: 5},
	}
	ar := CanonicalToAnthropicResponse(resp)
	if ar.Type != "message" {
		t.Fatalf("type = %q", ar.Type)
	}
	if ar.Role != "assistant" {
		t.Fatalf("role = %q", ar.Role)
	}
	if len(ar.Content) != 1 || ar.Content[0].Text != "Hello!" {
		t.Fatalf("content = %+v", ar.Content)
	}
	if ar.StopReason != "end_turn" {
		t.Fatalf("stop_reason = %q", ar.StopReason)
	}
}

func TestCanonicalToAnthropicResponse_ToolUse(t *testing.T) {
	resp := &Response{
		ID:    "msg_456",
		Model: "claude-sonnet-4",
		Choices: []Choice{{
			Index: 0,
			Message: Message{
				Role: RoleAssistant,
				Content: []ContentBlock{{
					Type: "tool_call",
					ToolCall: &ToolCall{
						ID:        "toolu_01D7",
						Name:      "get_weather",
						Arguments: `{"location":"Tokyo"}`,
					},
				}},
			},
			FinishReason: FinishToolCall,
		}},
	}
	ar := CanonicalToAnthropicResponse(resp)
	if len(ar.Content) != 1 {
		t.Fatal("expected 1 content block")
	}
	if ar.Content[0].Type != "tool_use" {
		t.Fatalf("type = %q", ar.Content[0].Type)
	}
	if ar.Content[0].ID != "toolu_01D7" {
		t.Fatalf("id = %q", ar.Content[0].ID)
	}
	if ar.Content[0].Name != "get_weather" {
		t.Fatalf("name = %q", ar.Content[0].Name)
	}
	if ar.StopReason != "tool_use" {
		t.Fatalf("stop_reason = %q", ar.StopReason)
	}
}

// --- Cross-format Roundtrip Tests ---

func TestRoundtrip_GeminiToCanonicalToGemini(t *testing.T) {
	gr := &GeminiRequest{
		SystemInstruction: &GeminiContent{
			Parts: []GeminiPart{{Text: "Be helpful."}},
		},
		Contents: []GeminiContent{
			{Role: "user", Parts: []GeminiPart{{Text: "Hello"}}},
			{Role: "model", Parts: []GeminiPart{{Text: "Hi!"}}},
			{Role: "user", Parts: []GeminiPart{{Text: "Bye"}}},
		},
	}
	req, err := GeminiToCanonical(gr, "gemini-2.5-flash")
	if err != nil {
		t.Fatal(err)
	}

	resp := &Response{
		Model: "gemini-2.5-flash",
		Choices: []Choice{{
			Index: 0,
			Message: Message{
				Role:    RoleAssistant,
				Content: []ContentBlock{{Type: "text", Text: "Goodbye!"}},
			},
			FinishReason: FinishStop,
		}},
	}
	resultGR := CanonicalToGeminiResponse(resp)
	if resultGR.Candidates[0].Content.Parts[0].Text != "Goodbye!" {
		t.Fatalf("text = %q", resultGR.Candidates[0].Content.Parts[0].Text)
	}
	_ = req
}

// --- ParseGeminiPath Tests ---

func TestParseGeminiPath(t *testing.T) {
	tests := []struct {
		path      string
		wantModel string
		wantAction string
		wantErr   bool
	}{
		{"/gemini/v1beta/models/gemini-2.5-flash:generateContent", "gemini-2.5-flash", "generateContent", false},
		{"/gemini/v1/models/gemini-pro:streamGenerateContent", "gemini-pro", "streamGenerateContent", false},
		{"/gemini/invalid", "", "", true},
		{"/gemini/v1/models/test", "", "", true},
	}
	for _, tt := range tests {
		model, action, err := ParseGeminiPath(tt.path)
		if (err != nil) != tt.wantErr {
			t.Errorf("ParseGeminiPath(%q) err = %v, wantErr %v", tt.path, err, tt.wantErr)
		}
		if model != tt.wantModel {
			t.Errorf("ParseGeminiPath(%q) model = %q, want %q", tt.path, model, tt.wantModel)
		}
		if action != tt.wantAction {
			t.Errorf("ParseGeminiPath(%q) action = %q, want %q", tt.path, action, tt.wantAction)
		}
	}
}
