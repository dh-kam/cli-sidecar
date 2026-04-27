package transformer

import (
	"encoding/json"
	"fmt"
	"strings"
)

// --- Gemini request/response types (wire format) ---

type GeminiRequest struct {
	Contents          []GeminiContent         `json:"contents"`
	SystemInstruction *GeminiContent          `json:"systemInstruction,omitempty"`
	GenerationConfig  *GeminiGenerationConfig `json:"generationConfig,omitempty"`
	Tools             []GeminiToolDeclaration `json:"tools,omitempty"`
	ToolConfig        *GeminiToolConfig       `json:"toolConfig,omitempty"`
}

type GeminiContent struct {
	Role  string       `json:"role,omitempty"`
	Parts []GeminiPart `json:"parts"`
}

type GeminiPart struct {
	Text             string                 `json:"text,omitempty"`
	InlineData       *GeminiInlineData      `json:"inlineData,omitempty"`
	FunctionCall     *GeminiFunctionCall     `json:"functionCall,omitempty"`
	FunctionResponse *GeminiFunctionResponse `json:"functionResponse,omitempty"`
}

type GeminiInlineData struct {
	Data     string `json:"data,omitempty"`
	MIMEType string `json:"mimeType,omitempty"`
}

type GeminiFunctionCall struct {
	Name string                 `json:"name"`
	Args map[string]interface{} `json:"args,omitempty"`
	ID   string                 `json:"id,omitempty"`
}

type GeminiFunctionResponse struct {
	Name     string                 `json:"name"`
	ID       string                 `json:"id,omitempty"`
	Response map[string]interface{} `json:"response"`
}

type GeminiGenerationConfig struct {
	Temperature     *float64 `json:"temperature,omitempty"`
	TopP            *float64 `json:"topP,omitempty"`
	TopK            *float64 `json:"topK,omitempty"`
	MaxOutputTokens int      `json:"maxOutputTokens,omitempty"`
	StopSequences   []string `json:"stopSequences,omitempty"`
}

type GeminiToolDeclaration struct {
	FunctionDeclarations []GeminiFunctionDecl `json:"functionDeclarations,omitempty"`
}

type GeminiFunctionDecl struct {
	Name        string      `json:"name"`
	Description string      `json:"description,omitempty"`
	Parameters  interface{} `json:"parameters,omitempty"`
}

type GeminiToolConfig struct {
	FunctionCallingConfig *GeminiFunctionCallingConfig `json:"functionCallingConfig,omitempty"`
}

type GeminiFunctionCallingConfig struct {
	Mode                 string   `json:"mode,omitempty"`
	AllowedFunctionNames []string `json:"allowedFunctionNames,omitempty"`
}

type GeminiResponse struct {
	Candidates    []GeminiCandidate `json:"candidates"`
	UsageMetadata *GeminiUsage      `json:"usageMetadata,omitempty"`
	ModelVersion  string            `json:"modelVersion,omitempty"`
}

type GeminiCandidate struct {
	Content      GeminiContent `json:"content"`
	FinishReason string        `json:"finishReason,omitempty"`
	Index        int           `json:"index"`
}

type GeminiUsage struct {
	PromptTokenCount     int `json:"promptTokenCount,omitempty"`
	CandidatesTokenCount int `json:"candidatesTokenCount,omitempty"`
	TotalTokenCount      int `json:"totalTokenCount,omitempty"`
}

// GeminiToCanonical converts a Gemini API request to canonical form.
func GeminiToCanonical(gr *GeminiRequest, model string) (*Request, error) {
	req := &Request{
		Model:    model,
		Messages: make([]Message, 0),
	}

	// System instruction
	if gr.SystemInstruction != nil {
		var parts []string
		for _, p := range gr.SystemInstruction.Parts {
			if p.Text != "" {
				parts = append(parts, p.Text)
			}
		}
		if len(parts) > 0 {
			req.System = strings.Join(parts, "\n")
		}
	}

	// Generation config
	if gr.GenerationConfig != nil {
		gc := gr.GenerationConfig
		req.Temperature = gc.Temperature
		req.TopP = gc.TopP
		req.MaxTokens = gc.MaxOutputTokens
		if len(gc.StopSequences) > 0 {
			req.StopSeqs = gc.StopSequences
		}
	}

	// Tools
	for _, t := range gr.Tools {
		for _, fd := range t.FunctionDeclarations {
			req.Tools = append(req.Tools, ToolDefinition{
				Name:        fd.Name,
				Description: fd.Description,
				Parameters:  fd.Parameters,
			})
		}
	}

	// Tool config
	if gr.ToolConfig != nil && gr.ToolConfig.FunctionCallingConfig != nil {
		fcc := gr.ToolConfig.FunctionCallingConfig
		mode := "auto"
		switch fcc.Mode {
		case "ANY":
			mode = "required"
		case "NONE":
			mode = "none"
		}
		tc := &ToolChoice{Type: mode}
		if len(fcc.AllowedFunctionNames) == 1 {
			tc.Name = fcc.AllowedFunctionNames[0]
		}
		req.ToolChoice = tc
	}

	// Contents → Messages
	for _, c := range gr.Contents {
		role := geminiRoleToCanonical(c.Role)
		msg := Message{Role: role}
		for _, p := range c.Parts {
			blocks, err := geminiPartToBlocks(p)
			if err != nil {
				return nil, err
			}
			msg.Content = append(msg.Content, blocks...)
		}
		req.Messages = append(req.Messages, msg)
	}

	return req, nil
}

// CanonicalToGeminiResponse converts a canonical response to Gemini wire format.
func CanonicalToGeminiResponse(resp *Response) *GeminiResponse {
	gr := &GeminiResponse{
		Candidates: make([]GeminiCandidate, len(resp.Choices)),
	}
	if resp.Usage.InputTokens > 0 || resp.Usage.OutputTokens > 0 {
		gr.UsageMetadata = &GeminiUsage{
			PromptTokenCount:     resp.Usage.InputTokens,
			CandidatesTokenCount: resp.Usage.OutputTokens,
			TotalTokenCount:      resp.Usage.InputTokens + resp.Usage.OutputTokens,
		}
	}
	gr.ModelVersion = resp.Model

	for i, ch := range resp.Choices {
		cand := GeminiCandidate{
			Content: GeminiContent{
				Role:  "model",
				Parts: make([]GeminiPart, 0),
			},
			FinishReason: canonicalToGeminiFinish(ch.FinishReason),
			Index:        ch.Index,
		}
		for _, block := range ch.Message.Content {
			parts := canonicalBlockToGeminiParts(block)
			cand.Content.Parts = append(cand.Content.Parts, parts...)
		}
		if len(cand.Content.Parts) == 0 {
			cand.Content.Parts = append(cand.Content.Parts, GeminiPart{Text: ""})
		}
		gr.Candidates[i] = cand
	}

	return gr
}

// CanonicalToGeminiStreamChunk converts a canonical stream chunk to Gemini SSE format.
func CanonicalToGeminiStreamChunk(chunk *StreamChunk) *GeminiResponse {
	parts := make([]GeminiPart, 0)
	if chunk.Delta != nil {
		parts = canonicalBlockToGeminiParts(*chunk.Delta)
	}
	if len(parts) == 0 {
		parts = append(parts, GeminiPart{Text: ""})
	}
	finish := ""
	if chunk.Finish != "" {
		finish = canonicalToGeminiFinish(chunk.Finish)
	}
	return &GeminiResponse{
		Candidates: []GeminiCandidate{
			{
				Content:      GeminiContent{Role: "model", Parts: parts},
				FinishReason: finish,
				Index:        chunk.Index,
			},
		},
	}
}

// --- helpers ---

func geminiRoleToCanonical(role string) Role {
	switch strings.ToLower(role) {
	case "model":
		return RoleAssistant
	case "user":
		return RoleUser
	default:
		return RoleUser
	}
}

func geminiPartToBlocks(p GeminiPart) ([]ContentBlock, error) {
	var blocks []ContentBlock

	if p.Text != "" {
		blocks = append(blocks, ContentBlock{Type: "text", Text: p.Text})
	}

	if p.InlineData != nil && p.InlineData.Data != "" {
		blocks = append(blocks, ContentBlock{
			Type: "image",
			Image: &ImageData{
				SourceType: "base64",
				Data:       p.InlineData.Data,
				MIMEType:   p.InlineData.MIMEType,
			},
		})
	}

	if p.FunctionCall != nil {
		args, _ := json.Marshal(p.FunctionCall.Args)
		blocks = append(blocks, ContentBlock{
			Type: "tool_call",
			ToolCall: &ToolCall{
				ID:        p.FunctionCall.ID,
				Name:      p.FunctionCall.Name,
				Arguments: string(args),
			},
		})
	}

	if p.FunctionResponse != nil {
		resp, _ := json.Marshal(p.FunctionResponse.Response)
		blocks = append(blocks, ContentBlock{
			Type: "tool_result",
			ToolResult: &ToolResult{
				ToolCallID: p.FunctionResponse.ID,
				Content:    string(resp),
			},
		})
	}

	if len(blocks) == 0 {
		blocks = append(blocks, ContentBlock{Type: "text", Text: ""})
	}
	return blocks, nil
}

func canonicalBlockToGeminiParts(block ContentBlock) []GeminiPart {
	switch block.Type {
	case "text":
		return []GeminiPart{{Text: block.Text}}
	case "image":
		if block.Image != nil {
			return []GeminiPart{{
				InlineData: &GeminiInlineData{
					Data:     block.Image.Data,
					MIMEType: block.Image.MIMEType,
				},
			}}
		}
	case "tool_call":
		if block.ToolCall != nil {
			var args map[string]interface{}
			json.Unmarshal([]byte(block.ToolCall.Arguments), &args)
			return []GeminiPart{{
				FunctionCall: &GeminiFunctionCall{
					Name: block.ToolCall.Name,
					Args: args,
					ID:   block.ToolCall.ID,
				},
			}}
		}
	case "tool_result":
		if block.ToolResult != nil {
			var resp map[string]interface{}
			json.Unmarshal([]byte(block.ToolResult.Content), &resp)
			return []GeminiPart{{
				FunctionResponse: &GeminiFunctionResponse{
					Name:     "", // filled from tool_call_id context
					ID:       block.ToolResult.ToolCallID,
					Response: resp,
				},
			}}
		}
	case "thinking":
		return []GeminiPart{{Text: block.Thinking}}
	}
	return []GeminiPart{{Text: ""}}
}

func canonicalToGeminiFinish(fr FinishReason) string {
	switch fr {
	case FinishStop:
		return "STOP"
	case FinishLength:
		return "MAX_TOKENS"
	case FinishToolCall:
		return "STOP"
	case FinishSafety:
		return "SAFETY"
	default:
		return "STOP"
	}
}

// ParseGeminiPath extracts model name and action from a Gemini API path.
// Expected format: /gemini/{version}/models/{model}:{action}
func ParseGeminiPath(path string) (model, action string, err error) {
	// Strip /gemini/ prefix
	p := strings.TrimPrefix(path, "/gemini/")
	// Find /models/ segment
	idx := strings.Index(p, "/models/")
	if idx < 0 {
		return "", "", fmt.Errorf("invalid gemini path: %s", path)
	}
	rest := p[idx+len("/models/"):]
	// Split on :
	colon := strings.Index(rest, ":")
	if colon < 0 {
		return "", "", fmt.Errorf("invalid gemini path (missing action): %s", path)
	}
	model = rest[:colon]
	action = rest[colon+1:]
	return model, action, nil
}
