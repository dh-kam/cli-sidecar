package transformer

import (
	"encoding/json"
	"fmt"
	"strings"
)

// --- Anthropic request/response types (wire format) ---

type AnthropicRequest struct {
	Model       string              `json:"model"`
	MaxTokens   int                 `json:"max_tokens"`
	Messages    []AnthropicMessage  `json:"messages"`
	System      json.RawMessage     `json:"system,omitempty"` // string or []AnthropicTextBlock
	Temperature *float64            `json:"temperature,omitempty"`
	TopP        *float64            `json:"top_p,omitempty"`
	TopK        *int                `json:"top_k,omitempty"`
	Stream      bool                `json:"stream,omitempty"`
	StopSeqs    []string            `json:"stop_sequences,omitempty"`
	Tools       []AnthropicTool     `json:"tools,omitempty"`
	ToolChoice  interface{}         `json:"tool_choice,omitempty"`
	Thinking    *AnthropicThinking  `json:"thinking,omitempty"`
	Metadata    *AnthropicMetadata  `json:"metadata,omitempty"`
}

type AnthropicMessage struct {
	Role    string             `json:"role"`
	Content json.RawMessage    `json:"content"` // string or []AnthropicContentBlock
}

type AnthropicContentBlock struct {
	Type  string          `json:"type"`
	Text  string          `json:"text,omitempty"`

	// Image
	Source *AnthropicSource `json:"source,omitempty"`

	// Tool use
	ID    string          `json:"id,omitempty"`
	Name  string          `json:"name,omitempty"`
	Input json.RawMessage `json:"input,omitempty"`

	// Tool result
	ToolUseID string          `json:"tool_use_id,omitempty"`
	Content   json.RawMessage `json:"content,omitempty"` // string or []block
	IsError   bool            `json:"is_error,omitempty"`

	// Thinking
	Thinking  string `json:"thinking,omitempty"`
	Signature string `json:"signature,omitempty"`
}

type AnthropicSource struct {
	Type      string `json:"type"`
	MediaType string `json:"media_type,omitempty"`
	Data      string `json:"data,omitempty"`
	URL       string `json:"url,omitempty"`
}

type AnthropicTool struct {
	Name        string          `json:"name"`
	Description string          `json:"description,omitempty"`
	InputSchema json.RawMessage `json:"input_schema,omitempty"`
}

type AnthropicThinking struct {
	Type         string `json:"type"`
	BudgetTokens int    `json:"budget_tokens,omitempty"`
}

type AnthropicMetadata struct {
	UserID string `json:"user_id,omitempty"`
}

type AnthropicToolChoice struct {
	Type                  string `json:"type"`
	Name                  string `json:"name,omitempty"`
	DisableParallelToolUse bool  `json:"disable_parallel_tool_use,omitempty"`
}

type AnthropicResponse struct {
	ID           string                  `json:"id"`
	Type         string                  `json:"type"`
	Role         string                  `json:"role"`
	Model        string                  `json:"model"`
	Content      []AnthropicContentBlock `json:"content"`
	StopReason   string                  `json:"stop_reason"`
	StopSequence *string                 `json:"stop_sequence,omitempty"`
	Usage        AnthropicUsage          `json:"usage"`
}

type AnthropicUsage struct {
	InputTokens  int `json:"input_tokens"`
	OutputTokens int `json:"output_tokens"`
}

// Anthropic stream event types

type AnthropicStreamEvent struct {
	Type         string                   `json:"type"`
	Message      *AnthropicResponse       `json:"message,omitempty"`
	Index        int                      `json:"index,omitempty"`
	ContentBlock *AnthropicContentBlock   `json:"content_block,omitempty"`
	Delta        *AnthropicStreamDelta    `json:"delta,omitempty"`
	Usage        *AnthropicStreamUsage    `json:"usage,omitempty"`
}

type AnthropicStreamDelta struct {
	Type         string `json:"type"`
	Text         string `json:"text,omitempty"`
	PartialJSON  string `json:"partial_json,omitempty"`
	StopReason   string `json:"stop_reason,omitempty"`
	Thinking     string `json:"thinking,omitempty"`
	Signature    string `json:"signature,omitempty"`
}

type AnthropicStreamUsage struct {
	OutputTokens int `json:"output_tokens"`
}

// AnthropicToCanonical converts an Anthropic Messages request to canonical form.
func AnthropicToCanonical(ar *AnthropicRequest) (*Request, error) {
	req := &Request{
		Model:       ar.Model,
		Messages:    make([]Message, 0),
		Stream:      ar.Stream,
		Temperature: ar.Temperature,
		TopP:        ar.TopP,
	}
	if ar.MaxTokens > 0 {
		req.MaxTokens = ar.MaxTokens
	}
	if len(ar.StopSeqs) > 0 {
		req.StopSeqs = ar.StopSeqs
	}

	// System prompt (top-level, not in messages)
	if len(ar.System) > 0 {
		req.System = extractAnthropicSystem(ar.System)
	}

	// Thinking
	if ar.Thinking != nil && ar.Thinking.Type == "enabled" {
		req.ThinkingBudget = ar.Thinking.BudgetTokens
	}

	// Metadata
	if ar.Metadata != nil && ar.Metadata.UserID != "" {
		req.Metadata = map[string]string{"user_id": ar.Metadata.UserID}
	}

	// Tools
	for _, t := range ar.Tools {
		var schema interface{}
		if len(t.InputSchema) > 0 {
			json.Unmarshal(t.InputSchema, &schema)
		}
		req.Tools = append(req.Tools, ToolDefinition{
			Name:        t.Name,
			Description: t.Description,
			Parameters:  schema,
		})
	}

	// Tool choice
	if ar.ToolChoice != nil {
		tc := parseAnthropicToolChoice(ar.ToolChoice)
		req.ToolChoice = tc
	}

	// Messages
	for _, m := range ar.Messages {
		role := anthropicRoleToCanonical(m.Role)
		blocks, err := parseAnthropicContent(m.Content, m.Role)
		if err != nil {
			return nil, fmt.Errorf("parsing message content: %w", err)
		}
		req.Messages = append(req.Messages, Message{Role: role, Content: blocks})
	}

	return req, nil
}

// CanonicalToAnthropicResponse converts a canonical response to Anthropic wire format.
func CanonicalToAnthropicResponse(resp *Response) *AnthropicResponse {
	content := make([]AnthropicContentBlock, 0)
	var stopReason string

	for _, ch := range resp.Choices {
		stopReason = canonicalToAnthropicFinish(ch.FinishReason)
		for _, block := range ch.Message.Content {
			switch block.Type {
			case "text":
				content = append(content, AnthropicContentBlock{
					Type: "text",
					Text: block.Text,
				})
			case "tool_call":
				if block.ToolCall != nil {
					input, _ := json.Marshal(map[string]interface{}{})
					if block.ToolCall.Arguments != "" {
						var parsed interface{}
						if json.Unmarshal([]byte(block.ToolCall.Arguments), &parsed) == nil {
							input, _ = json.Marshal(parsed)
						} else {
							input = json.RawMessage(block.ToolCall.Arguments)
						}
					}
					content = append(content, AnthropicContentBlock{
						Type:  "tool_use",
						ID:    block.ToolCall.ID,
						Name:  block.ToolCall.Name,
						Input: input,
					})
				}
			case "thinking":
				content = append(content, AnthropicContentBlock{
					Type:      "thinking",
					Thinking:  block.Thinking,
					Signature: block.Signature,
				})
			}
		}
	}

	if len(content) == 0 {
		content = append(content, AnthropicContentBlock{Type: "text", Text: ""})
	}

	return &AnthropicResponse{
		ID:         resp.ID,
		Type:       "message",
		Role:       "assistant",
		Model:      resp.Model,
		Content:    content,
		StopReason: stopReason,
		Usage: AnthropicUsage{
			InputTokens:  resp.Usage.InputTokens,
			OutputTokens: resp.Usage.OutputTokens,
		},
	}
}

// CanonicalToAnthropicStreamEvents converts a canonical stream chunk to Anthropic SSE events.
// Returns one or more events (Anthropic streaming has multiple event types per logical chunk).
func CanonicalToAnthropicStreamEvents(chunk *StreamChunk, state *AnthropicStreamState) []AnthropicStreamEvent {
	var events []AnthropicStreamEvent

	if state.MessageStarted == nil {
		state.MessageStarted = &AnthropicResponse{
			ID:    chunk.ID,
			Type:  "message",
			Role:  "assistant",
			Model: chunk.Model,
			Usage: AnthropicUsage{},
		}
		events = append(events, AnthropicStreamEvent{
			Type:    "message_start",
			Message: state.MessageStarted,
		})
	}

	if chunk.Delta == nil {
		// Finish
		stopReason := ""
		if chunk.Finish != "" {
			stopReason = canonicalToAnthropicFinish(chunk.Finish)
		}
		events = append(events, AnthropicStreamEvent{
			Type: "message_delta",
			Delta: &AnthropicStreamDelta{
				Type:       "message_delta",
				StopReason: stopReason,
			},
			Usage: &AnthropicStreamUsage{
				OutputTokens: 0,
			},
		})
		events = append(events, AnthropicStreamEvent{Type: "message_stop"})
		return events
	}

	blockIndex := state.BlockIndex

	switch chunk.Delta.Type {
	case "text":
		if !state.InBlock {
			events = append(events, AnthropicStreamEvent{
				Type:  "content_block_start",
				Index: blockIndex,
				ContentBlock: &AnthropicContentBlock{
					Type: "text",
					Text: "",
				},
			})
			state.InBlock = true
		}
		events = append(events, AnthropicStreamEvent{
			Type:  "content_block_delta",
			Index: blockIndex,
			Delta: &AnthropicStreamDelta{
				Type: "text_delta",
				Text: chunk.Delta.Text,
			},
		})

	case "tool_call":
		if !state.InBlock {
			input := json.RawMessage("{}")
			events = append(events, AnthropicStreamEvent{
				Type:  "content_block_start",
				Index: blockIndex,
				ContentBlock: &AnthropicContentBlock{
					Type:  "tool_use",
					ID:    chunk.Delta.ToolCall.ID,
					Name:  chunk.Delta.ToolCall.Name,
					Input: input,
				},
			})
			state.InBlock = true
		}
		events = append(events, AnthropicStreamEvent{
			Type:  "content_block_delta",
			Index: blockIndex,
			Delta: &AnthropicStreamDelta{
				Type:        "input_json_delta",
				PartialJSON: chunk.Delta.ToolCall.Arguments,
			},
		})

	case "thinking":
		if !state.InBlock {
			events = append(events, AnthropicStreamEvent{
				Type:  "content_block_start",
				Index: blockIndex,
				ContentBlock: &AnthropicContentBlock{
					Type: "thinking",
				},
			})
			state.InBlock = true
		}
		events = append(events, AnthropicStreamEvent{
			Type:  "content_block_delta",
			Index: blockIndex,
			Delta: &AnthropicStreamDelta{
				Type:     "thinking_delta",
				Thinking: chunk.Delta.Thinking,
			},
		})
	}

	// Check for finish
	if chunk.Finish != "" {
		events = append(events, AnthropicStreamEvent{
			Type:  "content_block_stop",
			Index: blockIndex,
		})
		state.BlockIndex++
		state.InBlock = false

		stopReason := canonicalToAnthropicFinish(chunk.Finish)
		events = append(events, AnthropicStreamEvent{
			Type: "message_delta",
			Delta: &AnthropicStreamDelta{
				StopReason: stopReason,
			},
			Usage: &AnthropicStreamUsage{},
		})
		events = append(events, AnthropicStreamEvent{Type: "message_stop"})
	}

	return events
}

// AnthropicStreamState tracks state for Anthropic SSE streaming.
type AnthropicStreamState struct {
	MessageStarted *AnthropicResponse
	BlockIndex     int
	InBlock        bool
}

// NewAnthropicStreamState creates a new stream state.
func NewAnthropicStreamState() *AnthropicStreamState {
	return &AnthropicStreamState{}
}

// --- helpers ---

func anthropicRoleToCanonical(role string) Role {
	switch role {
	case "user":
		return RoleUser
	case "assistant":
		return RoleAssistant
	default:
		return RoleUser
	}
}

func extractAnthropicSystem(raw json.RawMessage) string {
	if len(raw) == 0 {
		return ""
	}
	// Try string
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return s
	}
	// Try array of text blocks
	var blocks []struct {
		Type string `json:"type"`
		Text string `json:"text"`
	}
	if json.Unmarshal(raw, &blocks) == nil {
		var texts []string
		for _, b := range blocks {
			if b.Type == "text" {
				texts = append(texts, b.Text)
			}
		}
		return strings.Join(texts, "\n")
	}
	return string(raw)
}

func parseAnthropicContent(raw json.RawMessage, role string) ([]ContentBlock, error) {
	if len(raw) == 0 {
		return []ContentBlock{{Type: "text", Text: ""}}, nil
	}

	// Try plain string
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return []ContentBlock{{Type: "text", Text: s}}, nil
	}

	// Try array of content blocks
	var blocks []AnthropicContentBlock
	if json.Unmarshal(raw, &blocks) == nil {
		var result []ContentBlock
		for _, b := range blocks {
			switch b.Type {
			case "text":
				result = append(result, ContentBlock{Type: "text", Text: b.Text})

			case "image":
				if b.Source != nil {
					img := &ImageData{}
					switch b.Source.Type {
					case "base64":
						img.SourceType = "base64"
						img.Data = b.Source.Data
						img.MIMEType = b.Source.MediaType
					case "url":
						img.SourceType = "url"
						img.URL = b.Source.URL
					}
					result = append(result, ContentBlock{Type: "image", Image: img})
				}

			case "tool_use":
				args := string(b.Input)
				result = append(result, ContentBlock{
					Type: "tool_call",
					ToolCall: &ToolCall{
						ID:        b.ID,
						Name:      b.Name,
						Arguments: args,
					},
				})

			case "tool_result":
				content := extractAnthropicToolResultContent(b.Content)
				result = append(result, ContentBlock{
					Type: "tool_result",
					ToolResult: &ToolResult{
						ToolCallID: b.ToolUseID,
						Content:    content,
						IsError:    b.IsError,
					},
				})

			case "thinking":
				result = append(result, ContentBlock{
					Type:       "thinking",
					Thinking:   b.Thinking,
					Signature:  b.Signature,
				})
			}
		}
		if len(result) == 0 {
			result = append(result, ContentBlock{Type: "text", Text: ""})
		}
		return result, nil
	}

	return nil, fmt.Errorf("unsupported anthropic content format: %s", string(raw))
}

func extractAnthropicToolResultContent(raw json.RawMessage) string {
	if len(raw) == 0 {
		return ""
	}
	// Try string
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return s
	}
	// Try array of text blocks
	var blocks []struct {
		Type string `json:"type"`
		Text string `json:"text"`
	}
	if json.Unmarshal(raw, &blocks) == nil {
		var texts []string
		for _, b := range blocks {
			texts = append(texts, b.Text)
		}
		return strings.Join(texts, "\n")
	}
	return string(raw)
}

func parseAnthropicToolChoice(raw interface{}) *ToolChoice {
	switch v := raw.(type) {
	case string:
		return &ToolChoice{Type: v}
	case map[string]interface{}:
		t, _ := v["type"].(string)
		tc := &ToolChoice{Type: t}
		if name, ok := v["name"].(string); ok {
			tc.Name = name
		}
		return tc
	}
	return nil
}

func canonicalToAnthropicFinish(fr FinishReason) string {
	switch fr {
	case FinishStop:
		return "end_turn"
	case FinishLength:
		return "max_tokens"
	case FinishToolCall:
		return "tool_use"
	case FinishSafety:
		return "refusal"
	default:
		return "end_turn"
	}
}
