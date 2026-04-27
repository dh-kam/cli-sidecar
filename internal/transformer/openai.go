package transformer

import (
	"encoding/json"
	"fmt"
	"strings"
)

// --- OpenAI request/response types (wire format) ---

type OpenAIRequest struct {
	Model            string           `json:"model"`
	Messages         []OpenAIMessage  `json:"messages"`
	Temperature      *float64         `json:"temperature,omitempty"`
	TopP             *float64         `json:"top_p,omitempty"`
	MaxTokens        int              `json:"max_completion_tokens,omitempty"`
	Stream           bool             `json:"stream,omitempty"`
	Stop             []string         `json:"stop,omitempty"`
	Tools            []OpenAITool     `json:"tools,omitempty"`
	ToolChoice       interface{}      `json:"tool_choice,omitempty"`
	ResponseFormat   interface{}      `json:"response_format,omitempty"`
}

type OpenAIMessage struct {
	Role       string         `json:"role"`
	Content    json.RawMessage `json:"content"` // string or []OpenAIContentPart
	ToolCalls  []OpenAIToolCall `json:"tool_calls,omitempty"`
	ToolCallID string         `json:"tool_call_id,omitempty"`
}

type OpenAIContentPart struct {
	Type     string            `json:"type"`
	Text     string            `json:"text,omitempty"`
	ImageURL *OpenAIImageURL   `json:"image_url,omitempty"`
}

type OpenAIImageURL struct {
	URL    string `json:"url"`
	Detail string `json:"detail,omitempty"`
}

type OpenAITool struct {
	Type     string         `json:"type"`
	Function OpenAIFunction `json:"function"`
}

type OpenAIFunction struct {
	Name        string      `json:"name"`
	Description string      `json:"description,omitempty"`
	Parameters  interface{} `json:"parameters,omitempty"`
	Strict      bool        `json:"strict,omitempty"`
}

type OpenAIToolCall struct {
	ID       string         `json:"id"`
	Type     string         `json:"type"`
	Function OpenAIFuncCall `json:"function"`
}

type OpenAIFuncCall struct {
	Name      string `json:"name"`
	Arguments string `json:"arguments"`
}

type OpenAIResponse struct {
	ID      string         `json:"id"`
	Object  string         `json:"object"`
	Created int64          `json:"created"`
	Model   string         `json:"model"`
	Choices []OpenAIChoice `json:"choices"`
	Usage   OpenAIUsage    `json:"usage"`
}

type OpenAIChoice struct {
	Index        int            `json:"index"`
	Message      OpenAIMessage  `json:"message"`
	FinishReason string         `json:"finish_reason"`
}

type OpenAIUsage struct {
	PromptTokens     int `json:"prompt_tokens"`
	CompletionTokens int `json:"completion_tokens"`
	TotalTokens      int `json:"total_tokens"`
}

type OpenAIStreamChunk struct {
	ID      string          `json:"id"`
	Object  string          `json:"object"`
	Created int64           `json:"created"`
	Model   string          `json:"model"`
	Choices []OpenAIDelta   `json:"choices"`
}

type OpenAIDelta struct {
	Index        int            `json:"index"`
	Delta        OpenAIDeltaMsg `json:"delta"`
	FinishReason *string        `json:"finish_reason"`
}

type OpenAIDeltaMsg struct {
	Role      string           `json:"role,omitempty"`
	Content   *string          `json:"content,omitempty"`
	ToolCalls []OpenAIToolCall `json:"tool_calls,omitempty"`
}

// OpenAIToCanonical converts an OpenAI Chat Completions request to canonical form.
func OpenAIToCanonical(or *OpenAIRequest) (*Request, error) {
	req := &Request{
		Model:       or.Model,
		Messages:    make([]Message, 0),
		Stream:      or.Stream,
		Temperature: or.Temperature,
		TopP:        or.TopP,
	}
	if or.MaxTokens > 0 {
		req.MaxTokens = or.MaxTokens
	}
	if len(or.Stop) > 0 {
		req.StopSeqs = or.Stop
	}

	// Tools
	for _, t := range or.Tools {
		req.Tools = append(req.Tools, ToolDefinition{
			Name:        t.Function.Name,
			Description: t.Function.Description,
			Parameters:  t.Function.Parameters,
			Strict:      t.Function.Strict,
		})
	}

	// Tool choice
	if or.ToolChoice != nil {
		tc := parseOpenAIToolChoice(or.ToolChoice)
		req.ToolChoice = tc
	}

	// Messages
	for _, m := range or.Messages {
		role := openAIRoleToCanonical(m.Role)
		msg := Message{Role: role}

		// Handle tool result messages (role == "tool")
		if m.Role == "tool" {
			msg.Role = RoleUser
			content := ""
			if len(m.Content) > 0 {
				content = string(m.Content)
				// Unquote if it's a JSON string
				var s string
				if json.Unmarshal(m.Content, &s) == nil {
					content = s
				}
			}
			msg.Content = []ContentBlock{{
				Type: "tool_result",
				ToolResult: &ToolResult{
					ToolCallID: m.ToolCallID,
					Content:    content,
				},
			}}
			req.Messages = append(req.Messages, msg)
			continue
		}

		// Handle assistant messages with tool_calls
		if m.Role == "assistant" && len(m.ToolCalls) > 0 {
			// First add text content if present
			if len(m.Content) > 0 {
				text := extractOpenAIText(m.Content)
				if text != "" {
					msg.Content = append(msg.Content, ContentBlock{Type: "text", Text: text})
				}
			}
			for _, tc := range m.ToolCalls {
				msg.Content = append(msg.Content, ContentBlock{
					Type: "tool_call",
					ToolCall: &ToolCall{
						ID:        tc.ID,
						Name:      tc.Function.Name,
						Arguments: tc.Function.Arguments,
					},
				})
			}
			req.Messages = append(req.Messages, msg)
			continue
		}

		// System message → system field
		if m.Role == "system" || m.Role == "developer" {
			text := extractOpenAIText(m.Content)
			if req.System == "" {
				req.System = text
			} else {
				req.System += "\n" + text
			}
			continue
		}

		// Regular content (string or array)
		blocks, err := parseOpenAIContent(m.Content)
		if err != nil {
			return nil, fmt.Errorf("parsing message content: %w", err)
		}
		msg.Content = blocks
		req.Messages = append(req.Messages, msg)
	}

	return req, nil
}

// CanonicalToOpenAIResponse converts a canonical response to OpenAI wire format.
func CanonicalToOpenAIResponse(resp *Response) *OpenAIResponse {
	choices := make([]OpenAIChoice, len(resp.Choices))
	for i, ch := range resp.Choices {
		msg := OpenAIMessage{Role: "assistant"}
		var texts []string
		var toolCalls []OpenAIToolCall

		for _, block := range ch.Message.Content {
			switch block.Type {
			case "text":
				texts = append(texts, block.Text)
			case "tool_call":
				if block.ToolCall != nil {
					toolCalls = append(toolCalls, OpenAIToolCall{
						ID:   block.ToolCall.ID,
						Type: "function",
						Function: OpenAIFuncCall{
							Name:      block.ToolCall.Name,
							Arguments: block.ToolCall.Arguments,
						},
					})
				}
			}
		}

		if len(toolCalls) > 0 {
			msg.ToolCalls = toolCalls
			if len(texts) > 0 {
				content, _ := json.Marshal(strings.Join(texts, ""))
				msg.Content = content
			}
		} else if len(texts) > 0 {
			content, _ := json.Marshal(strings.Join(texts, ""))
			msg.Content = content
		} else {
			msg.Content = json.RawMessage(`null`)
		}

		choices[i] = OpenAIChoice{
			Index:        ch.Index,
			Message:      msg,
			FinishReason: canonicalToOpenAIFinish(ch.FinishReason),
		}
	}

	return &OpenAIResponse{
		ID:      resp.ID,
		Object:  "chat.completion",
		Model:   resp.Model,
		Choices: choices,
		Usage: OpenAIUsage{
			PromptTokens:     resp.Usage.InputTokens,
			CompletionTokens: resp.Usage.OutputTokens,
			TotalTokens:      resp.Usage.InputTokens + resp.Usage.OutputTokens,
		},
	}
}

// CanonicalToOpenAIStreamChunk converts a canonical stream chunk to OpenAI SSE format.
func CanonicalToOpenAIStreamChunk(chunk *StreamChunk) *OpenAIStreamChunk {
	delta := OpenAIDeltaMsg{}
	if chunk.Delta != nil {
		switch chunk.Delta.Type {
		case "text":
			delta.Content = &chunk.Delta.Text
		case "tool_call":
			if chunk.Delta.ToolCall != nil {
				delta.ToolCalls = []OpenAIToolCall{{
					ID:   chunk.Delta.ToolCall.ID,
					Type: "function",
					Function: OpenAIFuncCall{
						Name:      chunk.Delta.ToolCall.Name,
						Arguments: chunk.Delta.ToolCall.Arguments,
					},
				}}
			}
		}
	}
	if chunk.Delta == nil {
		delta.Role = "assistant"
	}

	finish := ""
	if chunk.Finish != "" {
		finish = canonicalToOpenAIFinish(chunk.Finish)
	}
	return &OpenAIStreamChunk{
		ID:     chunk.ID,
		Object: "chat.completion.chunk",
		Model:  chunk.Model,
		Choices: []OpenAIDelta{{
			Index:        chunk.Index,
			Delta:        delta,
			FinishReason: ptrStr(finish),
		}},
	}
}

// --- helpers ---

func openAIRoleToCanonical(role string) Role {
	switch role {
	case "system", "developer":
		return RoleSystem
	case "user":
		return RoleUser
	case "assistant":
		return RoleAssistant
	default:
		return RoleUser
	}
}

func parseOpenAIToolChoice(raw interface{}) *ToolChoice {
	switch v := raw.(type) {
	case string:
		mode := v
		if v == "required" {
			mode = "required"
		}
		return &ToolChoice{Type: mode}
	case map[string]interface{}:
		t, _ := v["type"].(string)
		tc := &ToolChoice{Type: t}
		if fn, ok := v["function"]; ok {
			if fnMap, ok := fn.(map[string]interface{}); ok {
				if name, ok := fnMap["name"].(string); ok {
					tc.Name = name
				}
			}
		}
		return tc
	}
	return nil
}

func extractOpenAIText(raw json.RawMessage) string {
	if len(raw) == 0 {
		return ""
	}
	// Try string
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return s
	}
	// Try array of parts
	var parts []OpenAIContentPart
	if json.Unmarshal(raw, &parts) == nil {
		var texts []string
		for _, p := range parts {
			if p.Type == "text" {
				texts = append(texts, p.Text)
			}
		}
		return strings.Join(texts, "")
	}
	return string(raw)
}

func parseOpenAIContent(raw json.RawMessage) ([]ContentBlock, error) {
	if len(raw) == 0 {
		return []ContentBlock{{Type: "text", Text: ""}}, nil
	}

	// Try plain string
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return []ContentBlock{{Type: "text", Text: s}}, nil
	}

	// Try array of content parts
	var parts []OpenAIContentPart
	if json.Unmarshal(raw, &parts) == nil {
		var blocks []ContentBlock
		for _, p := range parts {
			switch p.Type {
			case "text":
				blocks = append(blocks, ContentBlock{Type: "text", Text: p.Text})
			case "image_url":
				if p.ImageURL != nil {
					blocks = append(blocks, ContentBlock{
						Type: "image",
						Image: parseOpenAIImageURL(p.ImageURL.URL),
					})
				}
			}
		}
		if len(blocks) == 0 {
			blocks = append(blocks, ContentBlock{Type: "text", Text: ""})
		}
		return blocks, nil
	}

	return nil, fmt.Errorf("unsupported content format: %s", string(raw))
}

func parseOpenAIImageURL(url string) *ImageData {
	if strings.HasPrefix(url, "data:") {
		// data:image/png;base64,iVBOR...
		parts := strings.SplitN(url, ",", 2)
		if len(parts) == 2 {
			mime := strings.TrimSuffix(strings.TrimPrefix(parts[0], "data:"), ";base64")
			return &ImageData{
				SourceType: "base64",
				Data:       parts[1],
				MIMEType:   mime,
			}
		}
	}
	return &ImageData{
		SourceType: "url",
		URL:        url,
	}
}

func canonicalToOpenAIFinish(fr FinishReason) string {
	switch fr {
	case FinishStop:
		return "stop"
	case FinishLength:
		return "length"
	case FinishToolCall:
		return "tool_calls"
	case FinishSafety:
		return "content_filter"
	default:
		return "stop"
	}
}

func ptrStr(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}
