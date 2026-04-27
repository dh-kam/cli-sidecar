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

// POST /anthropic/v1/messages
func (s *GinServer) ginHandleAnthropicMessages(c *gin.Context) {
	var areq transformer.AnthropicRequest
	body, err := s.ginReadBodyAnthropic(c)
	if err != nil {
		return
	}
	if err := json.Unmarshal(body, &areq); err != nil {
		ginWriteAnthropicError(c, http.StatusBadRequest, "invalid_request_error", "invalid JSON: "+err.Error())
		return
	}

	creq, err := transformer.AnthropicToCanonical(&areq)
	if err != nil {
		ginWriteAnthropicError(c, http.StatusBadRequest, "invalid_request_error", err.Error())
		return
	}

	prompt := canonicalToPrompt(creq)
	if strings.TrimSpace(prompt) == "" {
		ginWriteAnthropicError(c, http.StatusBadRequest, "invalid_request_error", "messages must include at least one text content")
		return
	}

	tool, ok := s.ginSelectToolForModel(c, creq.Model)
	if !ok {
		return
	}

	if areq.Stream {
		s.ginHandleAnthropicStream(c, tool, prompt, creq.Model)
	} else {
		s.ginHandleAnthropicUnary(c, tool, prompt, creq.Model)
	}
}

func (s *GinServer) ginHandleAnthropicUnary(c *gin.Context, tool, prompt, model string) {
	if !s.ginAcquireRunSlot(c) {
		return
	}
	defer s.releaseRunSlot()

	sess, err := s.sessionMgr.Create(tool, prompt)
	if err != nil {
		ginWriteAnthropicError(c, http.StatusBadRequest, "invalid_request_error", err.Error())
		return
	}

	current, err := s.sessionMgr.Wait(c.Request.Context(), sess.ID)
	if err != nil {
		s.sessionMgr.Cancel(sess.ID)
		ginWriteAnthropicError(c, http.StatusGatewayTimeout, "timeout_error", "request cancelled")
		return
	}
	if current.Error != "" {
		ginWriteAnthropicError(c, http.StatusInternalServerError, "api_error", current.Error)
		return
	}

	resp := &transformer.Response{
		ID:    fmt.Sprintf("msg_%d", time.Now().UnixNano()),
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
	c.JSON(http.StatusOK, transformer.CanonicalToAnthropicResponse(resp))
}

func (s *GinServer) ginHandleAnthropicStream(c *gin.Context, tool, prompt, model string) {
	if !s.ginAcquireRunSlot(c) {
		return
	}
	defer s.releaseRunSlot()

	sessionID, ch, err := s.sessionMgr.Stream(tool, prompt)
	if err != nil {
		ginWriteAnthropicError(c, http.StatusBadRequest, "invalid_request_error", err.Error())
		return
	}

	c.Writer.Header().Set("Content-Type", "text/event-stream")
	c.Writer.Header().Set("Cache-Control", "no-cache")
	c.Writer.Header().Set("Connection", "keep-alive")
	c.Writer.Header().Set("X-Session-ID", sessionID)
	c.Writer.WriteHeader(http.StatusOK)

	state := transformer.NewAnthropicStreamState()
	chunkIdx := 0

	for {
		select {
		case <-c.Request.Context().Done():
			s.sessionMgr.Cancel(sessionID)
			return
		case chunk, ok := <-ch:
			if !ok {
				return
			}
			if chunk.Error != "" {
				ginWriteSSE(c, gin.H{
					"type":  "error",
					"error": gin.H{"type": "api_error", "message": chunk.Error},
				})
				c.Writer.Flush()
				return
			}
			if chunk.Text != "" {
				streamChunk := &transformer.StreamChunk{
					ID:    fmt.Sprintf("msg_%d", time.Now().UnixNano()),
					Model: model,
					Index: chunkIdx,
					Delta: &transformer.ContentBlock{Type: "text", Text: chunk.Text},
				}
				events := transformer.CanonicalToAnthropicStreamEvents(streamChunk, state)
				for _, evt := range events {
					ginWriteSSE(c, evt)
				}
				c.Writer.Flush()
			}
			if chunk.Done {
				finishChunk := &transformer.StreamChunk{
					ID:     fmt.Sprintf("msg_%d", time.Now().UnixNano()),
					Model:  model,
					Finish: transformer.FinishStop,
				}
				events := transformer.CanonicalToAnthropicStreamEvents(finishChunk, state)
				for _, evt := range events {
					ginWriteSSE(c, evt)
				}
				c.Writer.Flush()
				return
			}
		}
	}
}

func (s *GinServer) ginReadBodyAnthropic(c *gin.Context) ([]byte, error) {
	limited := http.MaxBytesReader(c.Writer, c.Request.Body, s.options.MaxRequestBytes)
	body, err := io.ReadAll(limited)
	if err != nil {
		var maxBytesErr *http.MaxBytesError
		if errors.As(err, &maxBytesErr) {
			ginWriteAnthropicError(c, http.StatusRequestEntityTooLarge, "request_too_large", "request body is too large")
			return nil, err
		}
		ginWriteAnthropicError(c, http.StatusBadRequest, "read_error", err.Error())
		return nil, err
	}
	return body, nil
}

func ginWriteAnthropicError(c *gin.Context, status int, errType, msg string) {
	c.JSON(status, gin.H{
		"type":  "error",
		"error": gin.H{"type": errType, "message": msg},
	})
}
