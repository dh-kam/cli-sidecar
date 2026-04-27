package server

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"

	"github.com/Bhattisahb121/cli-sidecar/internal/transformer"
)

// canonicalToPrompt serializes a canonical request into a flat text prompt
// suitable for passing to a CLI adapter.
func canonicalToPrompt(req *transformer.Request) string {
	var b strings.Builder

	if req.System != "" {
		b.WriteString("[System]\n")
		b.WriteString(req.System)
		b.WriteString("\n\n")
	}

	for _, msg := range req.Messages {
		role := string(msg.Role)
		switch msg.Role {
		case transformer.RoleSystem:
			role = "System"
		case transformer.RoleUser:
			role = "User"
		case transformer.RoleAssistant:
			role = "Assistant"
		}
		b.WriteString("[")
		b.WriteString(role)
		b.WriteString("]\n")

		for _, block := range msg.Content {
			switch block.Type {
			case "text":
				b.WriteString(block.Text)
			case "image":
				if block.Image != nil {
					b.WriteString("[image: ")
					b.WriteString(block.Image.SourceType)
					b.WriteString("]")
				}
			case "tool_call":
				if block.ToolCall != nil {
					b.WriteString("[tool_call: ")
					b.WriteString(block.ToolCall.Name)
					b.WriteString("(")
					b.WriteString(block.ToolCall.Arguments)
					b.WriteString(")]")
				}
			case "tool_result":
				if block.ToolResult != nil {
					b.WriteString("[tool_result: ")
					b.WriteString(block.ToolResult.Content)
					b.WriteString("]")
				}
			}
		}
		b.WriteString("\n\n")
	}

	return strings.TrimSpace(b.String())
}

// ginSelectToolForModel picks an appropriate adapter tool for the given model name.
func (s *GinServer) ginSelectToolForModel(c *gin.Context, model string) (string, bool) {
	var candidates []string
	if strings.Contains(strings.ToLower(model), "gpt") ||
		strings.Contains(strings.ToLower(model), "o1") ||
		strings.Contains(strings.ToLower(model), "o3") ||
		strings.Contains(strings.ToLower(model), "o4") {
		candidates = []string{"chatgpt", "openai", "chatgpt-tmux"}
	} else if strings.Contains(strings.ToLower(model), "claude") ||
		strings.Contains(strings.ToLower(model), "anthropic") {
		candidates = []string{"claude", "anthropic", "claude-tmux"}
	} else if strings.Contains(strings.ToLower(model), "gemini") {
		candidates = []string{model, "gemini", "gemini-tmux"}
	} else {
		candidates = []string{model, "gemini", "gemini-tmux", "claude", "chatgpt"}
	}

	for _, name := range candidates {
		a, err := s.registry.Get(name)
		if err != nil {
			continue
		}
		if a.Available() {
			return name, true
		}
	}

	c.JSON(http.StatusServiceUnavailable, errorResponse{
		Error: "no available sidecar tool for model: " + model, Code: "no_available_tool", Status: http.StatusServiceUnavailable,
	})
	return "", false
}

// ginWriteSSE writes a Server-Sent Event to the gin response writer.
func ginWriteSSE(c *gin.Context, data interface{}) {
	encoded, err := json.Marshal(data)
	if err != nil {
		return
	}
	fmt.Fprintf(c.Writer, "data: %s\n\n", encoded)
}

