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
// It first checks for an X-Instance header, then falls back to service-based routing.
func (s *GinServer) ginSelectToolForModel(c *gin.Context, model string) (string, bool) {
	// 1. Explicit instance selection via header
	if instance := c.GetHeader("X-Instance"); instance != "" {
		a, err := s.registry.Get(instance)
		if err != nil {
			c.JSON(http.StatusNotFound, errorResponse{
				Error: "instance not found: " + instance, Code: "instance_not_found", Status: http.StatusNotFound,
			})
			return "", false
		}
		if !a.Available() {
			c.JSON(http.StatusServiceUnavailable, errorResponse{
				Error: "instance not available: " + instance, Code: "instance_unavailable", Status: http.StatusServiceUnavailable,
			})
			return "", false
		}
		return instance, true
	}

	// 2. Resolve service from model name
	service := s.resolveService(model)
	if service == "" {
		c.JSON(http.StatusServiceUnavailable, errorResponse{
			Error: "no available sidecar tool for model: " + model, Code: "no_available_tool", Status: http.StatusServiceUnavailable,
		})
		return "", false
	}

	// 3. Select instance from service pool
	name, err := s.registry.SelectByService(service, s.options.ToolSelectionStrategy)
	if err != nil {
		c.JSON(http.StatusServiceUnavailable, errorResponse{
			Error: err.Error(), Code: "no_available_tool", Status: http.StatusServiceUnavailable,
		})
		return "", false
	}
	return name, true
}

// resolveService maps a model name to a service type using ModelServiceMap.
func (s *GinServer) resolveService(model string) string {
	lower := strings.ToLower(model)
	for pattern, service := range s.options.ModelServiceMap {
		if strings.Contains(lower, pattern) {
			return service
		}
	}
	return ""
}

// ginWriteSSE writes a Server-Sent Event to the gin response writer.
func ginWriteSSE(c *gin.Context, data interface{}) {
	encoded, err := json.Marshal(data)
	if err != nil {
		return
	}
	fmt.Fprintf(c.Writer, "data: %s\n\n", encoded)
}

