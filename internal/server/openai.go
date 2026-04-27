package server

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/Bhattisahb121/cli-sidecar/internal/transformer"
)

// POST /openai/v1/chat/completions
func (s *GinServer) ginHandleOpenAIChatCompletions(c *gin.Context) {
	var oreq transformer.OpenAIRequest
	body, err := s.ginReadBody(c)
	if err != nil {
		return
	}
	if err := json.Unmarshal(body, &oreq); err != nil {
		ginWriteOpenAIError(c, http.StatusBadRequest, "invalid_json", "invalid JSON: "+err.Error())
		return
	}

	creq, err := transformer.OpenAIToCanonical(&oreq)
	if err != nil {
		ginWriteOpenAIError(c, http.StatusBadRequest, "invalid_request", err.Error())
		return
	}

	prompt := canonicalToPrompt(creq)
	if strings.TrimSpace(prompt) == "" {
		ginWriteOpenAIError(c, http.StatusBadRequest, "invalid_request", "messages must include at least one text content")
		return
	}

	tool, ok := s.ginSelectToolForModel(c, creq.Model)
	if !ok {
		return
	}

	if oreq.Stream {
		s.ginHandleOpenAIStream(c, tool, prompt)
	} else {
		s.ginHandleOpenAIUnary(c, tool, prompt, creq.Model)
	}
}

// GET /openai/v1/models
func (s *GinServer) ginHandleOpenAIModels(c *gin.Context) {
	c.JSON(http.StatusOK, gin.H{
		"object": "list",
		"data": []gin.H{
			{"id": "gpt-4.1", "object": "model", "owned_by": "cli-sidecar"},
			{"id": "gpt-4o", "object": "model", "owned_by": "cli-sidecar"},
			{"id": "o3", "object": "model", "owned_by": "cli-sidecar"},
		},
	})
}

func (s *GinServer) ginHandleOpenAIUnary(c *gin.Context, tool, prompt, model string) {
	if !s.ginAcquireRunSlot(c) {
		return
	}
	defer s.releaseRunSlot()

	sess, err := s.sessionMgr.Create(tool, prompt)
	if err != nil {
		ginWriteOpenAIError(c, http.StatusBadRequest, "session_error", err.Error())
		return
	}

	current, err := s.sessionMgr.Wait(c.Request.Context(), sess.ID)
	if err != nil {
		s.sessionMgr.Cancel(sess.ID)
		ginWriteOpenAIError(c, http.StatusGatewayTimeout, "timeout", "request cancelled")
		return
	}
	if current.Error != "" {
		ginWriteOpenAIError(c, http.StatusInternalServerError, "internal_error", current.Error)
		return
	}

	resp := &transformer.Response{
		ID:    fmt.Sprintf("chatcmpl-%d", time.Now().UnixNano()),
		Model: model,
		Choices: []transformer.Choice{{
			Index: 0,
			Message: transformer.Message{
				Role:    transformer.RoleAssistant,
				Content: []transformer.ContentBlock{{Type: "text", Text: current.Output}},
			},
			FinishReason: transformer.FinishStop,
		}},
	}
	c.JSON(http.StatusOK, transformer.CanonicalToOpenAIResponse(resp))
}

func (s *GinServer) ginHandleOpenAIStream(c *gin.Context, tool, prompt string) {
	if !s.ginAcquireRunSlot(c) {
		return
	}
	defer s.releaseRunSlot()

	sessionID, ch, err := s.sessionMgr.Stream(tool, prompt)
	if err != nil {
		ginWriteOpenAIError(c, http.StatusBadRequest, "session_error", err.Error())
		return
	}

	c.Writer.Header().Set("Content-Type", "text/event-stream")
	c.Writer.Header().Set("Cache-Control", "no-cache")
	c.Writer.Header().Set("Connection", "keep-alive")
	c.Writer.Header().Set("X-Session-ID", sessionID)
	c.Writer.WriteHeader(http.StatusOK)

	for {
		select {
		case <-c.Request.Context().Done():
			s.sessionMgr.Cancel(sessionID)
			return
		case chunk, ok := <-ch:
			if !ok {
				fmt.Fprint(c.Writer, "data: [DONE]\n\n")
				c.Writer.Flush()
				return
			}
			if chunk.Error != "" {
				ginWriteSSE(c, gin.H{"error": gin.H{"message": chunk.Error, "type": "internal_error"}})
				c.Writer.Flush()
				return
			}
			if chunk.Text != "" {
				chunkID := fmt.Sprintf("chatcmpl-%d", time.Now().UnixNano())
				schunk := transformer.CanonicalToOpenAIStreamChunk(&transformer.StreamChunk{
					ID:    chunkID,
					Model: "gpt-4.1",
					Delta: &transformer.ContentBlock{Type: "text", Text: chunk.Text},
				})
				ginWriteSSE(c, schunk)
				c.Writer.Flush()
			}
			if chunk.Done {
				schunk := transformer.CanonicalToOpenAIStreamChunk(&transformer.StreamChunk{
					ID:     fmt.Sprintf("chatcmpl-%d", time.Now().UnixNano()),
					Model:  "gpt-4.1",
					Finish: transformer.FinishStop,
				})
				ginWriteSSE(c, schunk)
				c.Writer.Flush()
				fmt.Fprint(c.Writer, "data: [DONE]\n\n")
				c.Writer.Flush()
				return
			}
		}
	}
}

func (s *GinServer) ginReadBody(c *gin.Context) ([]byte, error) {
	limited := http.MaxBytesReader(c.Writer, c.Request.Body, s.options.MaxRequestBytes)
	body, err := io.ReadAll(limited)
	if err != nil {
		var maxBytesErr *http.MaxBytesError
		if errors.As(err, &maxBytesErr) {
			ginWriteOpenAIError(c, http.StatusRequestEntityTooLarge, "request_too_large", "request body is too large")
			return nil, err
		}
		ginWriteOpenAIError(c, http.StatusBadRequest, "read_error", err.Error())
		return nil, err
	}
	return body, nil
}

func ginWriteOpenAIError(c *gin.Context, status int, code, msg string) {
	c.JSON(status, gin.H{
		"error": gin.H{"message": msg, "type": code, "code": code},
	})
}
