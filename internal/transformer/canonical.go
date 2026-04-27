// Package transformer provides conversion between Gemini, OpenAI, and Anthropic
// API formats using a canonical intermediate representation.
package transformer

// --- Canonical Types ---
//
// The canonical model captures the union of all three API formats.
// Each format-specific transformer converts to/from this model.

// Role represents the role of a message author.
type Role string

const (
	RoleSystem    Role = "system"
	RoleUser      Role = "user"
	RoleAssistant Role = "assistant"
)

// FinishReason represents why the model stopped generating.
type FinishReason string

const (
	FinishStop      FinishReason = "stop"
	FinishLength    FinishReason = "length"
	FinishToolCall  FinishReason = "tool_call"
	FinishSafety    FinishReason = "safety"
)

// Message is a single turn in a conversation.
type Message struct {
	Role    Role          `json:"role"`
	Content []ContentBlock `json:"content"`
}

// ContentBlock is a typed content element. Only one field should be set.
type ContentBlock struct {
	Type string `json:"type"` // "text", "image", "tool_call", "tool_result", "thinking"

	// Text content
	Text string `json:"text,omitempty"`

	// Image content
	Image *ImageData `json:"image,omitempty"`

	// Tool call (assistant)
	ToolCall *ToolCall `json:"tool_call,omitempty"`

	// Tool result (user)
	ToolResult *ToolResult `json:"tool_result,omitempty"`

	// Thinking (extended thinking / chain of thought)
	Thinking   string `json:"thinking,omitempty"`
	Signature  string `json:"signature,omitempty"`
}

// ImageData represents an image in a message.
type ImageData struct {
	// Source type: "base64" or "url"
	SourceType string `json:"source_type"`
	// Raw base64 data (no data: prefix). Used when SourceType == "base64".
	Data string `json:"data,omitempty"`
	// MIME type (e.g. "image/png")
	MIMEType string `json:"mime_type,omitempty"`
	// URL. Used when SourceType == "url".
	URL string `json:"url,omitempty"`
}

// ToolCall represents a tool/function call from the assistant.
type ToolCall struct {
	ID        string         `json:"id"`
	Name      string         `json:"name"`
	Arguments string         `json:"arguments"` // JSON string
}

// ToolResult represents the result of a tool call.
type ToolResult struct {
	ToolCallID string `json:"tool_call_id"`
	Content    string `json:"content"` // JSON string or plain text
	IsError    bool   `json:"is_error,omitempty"`
}

// ToolDefinition defines a tool that the model can call.
type ToolDefinition struct {
	Name        string         `json:"name"`
	Description string         `json:"description,omitempty"`
	Parameters  interface{}    `json:"parameters,omitempty"`  // JSON Schema object
	Strict      bool           `json:"strict,omitempty"`
}

// ToolChoice controls tool calling behavior.
type ToolChoice struct {
	Type    string `json:"type"`              // "auto", "any"/"required", "none", "tool"
	Name    string `json:"name,omitempty"`     // when Type == "tool"
}

// Request is the canonical request representation.
type Request struct {
	Model       string           `json:"model"`
	Messages    []Message        `json:"messages"`
	System      string           `json:"system,omitempty"`
	Tools       []ToolDefinition `json:"tools,omitempty"`
	ToolChoice  *ToolChoice      `json:"tool_choice,omitempty"`
	MaxTokens   int              `json:"max_tokens,omitempty"`
	Temperature *float64         `json:"temperature,omitempty"`
	TopP        *float64         `json:"top_p,omitempty"`
	Stream      bool             `json:"stream,omitempty"`
	StopSeqs    []string         `json:"stop_sequences,omitempty"`

	// Thinking/reasoning
	ThinkingBudget int `json:"thinking_budget,omitempty"`

	// Metadata
	Metadata map[string]string `json:"metadata,omitempty"`
}

// Response is the canonical response representation.
type Response struct {
	ID      string         `json:"id"`
	Model   string         `json:"model"`
	Choices []Choice       `json:"choices"`
	Usage   Usage          `json:"usage"`
}

// Choice is a single completion choice.
type Choice struct {
	Index        int            `json:"index"`
	Message      Message        `json:"message"`
	FinishReason FinishReason   `json:"finish_reason"`
}

// Usage represents token usage.
type Usage struct {
	InputTokens  int `json:"input_tokens"`
	OutputTokens int `json:"output_tokens"`
}

// StreamChunk represents a single chunk in a streaming response.
type StreamChunk struct {
	ID      string       `json:"id"`
	Model   string       `json:"model"`
	Index   int          `json:"index"`
	Delta   *ContentBlock `json:"delta,omitempty"`
	Finish  FinishReason  `json:"finish,omitempty"`
	Usage   *Usage        `json:"usage,omitempty"`
}
