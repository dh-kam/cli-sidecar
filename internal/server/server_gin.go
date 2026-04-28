package server

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/Bhattisahb121/cli-sidecar/internal/adapter"
	"github.com/Bhattisahb121/cli-sidecar/internal/mitm"
	"github.com/Bhattisahb121/cli-sidecar/internal/session"
)

// Server is the HTTP API server.
type GinServer struct {
	registry   *adapter.Registry
	sessionMgr *session.Manager
	httpServer *http.Server
	router     *gin.Engine
	options    Options
	runSlots   chan struct{}
	hookEvents *hookEventStore
}

// NewGinServer creates a new Gin-based API server.
func NewGinServer(registry *adapter.Registry, sessionMgr *session.Manager, host string, port int) *GinServer {
	return NewGinServerWithOptions(registry, sessionMgr, host, port, Options{})
}

// NewGinServerWithOptions creates a new Gin-based API server with runtime limits.
func NewGinServerWithOptions(registry *adapter.Registry, sessionMgr *session.Manager, host string, port int, options Options) *GinServer {
	gin.SetMode(gin.ReleaseMode)
	options = normalizeOptions(options)

	s := &GinServer{
		registry:   registry,
		sessionMgr: sessionMgr,
		options:    options,
		runSlots:   make(chan struct{}, options.MaxConcurrentRuns),
		hookEvents: newHookEventStore(options.MaxHookEvents),
	}

	router := gin.New()
	router.Use(gin.Recovery())
	router.Use(s.ginLogMiddleware())
	router.Use(s.ginCorsMiddleware())

	// Health check (no auth)
	router.GET("/health", s.ginHandleHealth)

	// Auth-protected API group
	api := router.Group("/api")
	if options.AuthToken != "" {
		api.Use(s.ginAuthMiddleware())
	}
	{
		api.GET("/tools", s.ginHandleListTools)
		api.POST("/run", s.ginHandleRun)
		api.POST("/stream", s.ginHandleStream)
		api.GET("/sessions", s.ginHandleListSessions)
		api.GET("/sessions/:id", s.ginHandleGetSession)
		api.POST("/sessions/:id/cancel", s.ginHandleCancelSession)
		api.DELETE("/sessions/:id", s.ginHandleDeleteSession)
		api.GET("/hooks/http", s.ginHandleGetHookEvents)
		api.POST("/hooks/http", s.ginHandlePostHookEvent)
		api.DELETE("/hooks/http", s.ginHandleClearHookEvents)
	}

	// Gemini compat
	geminiGroup := router.Group("/gemini")
	if options.AuthToken != "" {
		geminiGroup.Use(s.ginAuthMiddleware())
	}
	geminiGroup.POST("/*path", s.ginHandleGemini)

	// OpenAI compat
	openaiGroup := router.Group("/openai")
	if options.AuthToken != "" {
		openaiGroup.Use(s.ginAuthMiddleware())
	}
	openaiGroup.POST("/v1/chat/completions", s.ginHandleOpenAIChatCompletions)
	openaiGroup.GET("/v1/models", s.ginHandleOpenAIModels)

	// Anthropic compat
	anthropicGroup := router.Group("/anthropic")
	if options.AuthToken != "" {
		anthropicGroup.Use(s.ginAuthMiddleware())
	}
	anthropicGroup.POST("/v1/messages", s.ginHandleAnthropicMessages)

	s.router = router
	s.httpServer = &http.Server{
		Addr:         fmt.Sprintf("%s:%d", host, port),
		Handler:      router,
		ReadTimeout:  30 * time.Second,
		WriteTimeout: 10 * time.Minute,
		IdleTimeout:  60 * time.Second,
	}

	return s
}

// Start starts the HTTP server.
func (s *GinServer) Start() error {
	log.Printf("Starting cli-sidecar on %s", s.httpServer.Addr)
	log.Printf("Available tools: %v", s.registry.ListAvailable())
	return s.httpServer.ListenAndServe()
}

// Shutdown gracefully stops the server.
func (s *GinServer) Shutdown(ctx context.Context) error {
	return s.httpServer.Shutdown(ctx)
}

// Router returns the gin.Engine for testing.
func (s *GinServer) Router() *gin.Engine {
	return s.router
}

// --- Middleware ---

func (s *GinServer) ginLogMiddleware() gin.HandlerFunc {
	return func(c *gin.Context) {
		start := time.Now()
		c.Next()
		log.Printf("%s %s %s", c.Request.Method, c.Request.URL.Path, time.Since(start))
	}
}

func (s *GinServer) ginCorsMiddleware() gin.HandlerFunc {
	return func(c *gin.Context) {
		origin := c.GetHeader("Origin")
		if origin != "" {
			if !isAllowedOriginGin(origin) {
				c.AbortWithStatusJSON(http.StatusForbidden, errorResponse{Error: "origin not allowed", Code: "origin_not_allowed", Status: http.StatusForbidden})
				return
			}
			c.Header("Access-Control-Allow-Origin", origin)
			c.Header("Vary", "Origin")
		}
		c.Header("Access-Control-Allow-Methods", "GET, POST, DELETE, OPTIONS")
		c.Header("Access-Control-Allow-Headers", "Authorization, Content-Type, x-api-key, x-goog-api-key, anthropic-version")

		if c.Request.Method == http.MethodOptions {
			c.AbortWithStatus(http.StatusNoContent)
			return
		}
		c.Next()
	}
}

func (s *GinServer) ginAuthMiddleware() gin.HandlerFunc {
	token := s.options.AuthToken
	return func(c *gin.Context) {
		if c.Request.Method == http.MethodOptions || c.Request.URL.Path == "/health" {
			c.Next()
			return
		}

		// Check query param, x-goog-api-key, x-api-key
		if subtle.ConstantTimeCompare([]byte(c.Query("key")), []byte(token)) == 1 ||
			subtle.ConstantTimeCompare([]byte(c.GetHeader("x-goog-api-key")), []byte(token)) == 1 ||
			subtle.ConstantTimeCompare([]byte(c.GetHeader("x-api-key")), []byte(token)) == 1 {
			c.Next()
			return
		}

		const prefix = "Bearer "
		auth := c.GetHeader("Authorization")
		if !strings.HasPrefix(auth, prefix) {
			c.AbortWithStatusJSON(http.StatusUnauthorized, errorResponse{Error: "missing bearer token", Code: "missing_bearer_token", Status: http.StatusUnauthorized})
			return
		}
		got := strings.TrimPrefix(auth, prefix)
		if subtle.ConstantTimeCompare([]byte(got), []byte(token)) != 1 {
			c.AbortWithStatusJSON(http.StatusUnauthorized, errorResponse{Error: "invalid bearer token", Code: "invalid_bearer_token", Status: http.StatusUnauthorized})
			return
		}
		c.Next()
	}
}

func isAllowedOriginGin(origin string) bool {
	u, err := url.Parse(origin)
	if err != nil {
		return false
	}
	host := u.Hostname()
	return host == "localhost" || host == "127.0.0.1" || host == "::1"
}

// --- Handlers ---

func (s *GinServer) ginHandleHealth(c *gin.Context) {
	c.JSON(http.StatusOK, gin.H{"status": "ok"})
}

// AddMITMEvent adds a captured MITM event to the hook event store.
func (s *GinServer) AddMITMEvent(event mitm.CapturedEvent) {
	var headers json.RawMessage
	if len(event.Headers) > 0 {
		headers, _ = json.Marshal(event.Headers)
	}
	s.hookEvents.add(hookHTTPEvent{
		Time:      event.Time,
		Source:    event.Source,
		Layer:     event.Layer,
		Phase:     event.Phase,
		RequestID: event.RequestID,
		Method:    event.Method,
		URL:       event.URL,
		Status:    event.Status,
		Headers:   headers,
		Body:      event.Body,
		Truncated: event.Truncated,
	})
}

func (s *GinServer) ginHandleListTools(c *gin.Context) {
	tools := make([]toolInfo, 0)
	for _, name := range s.registry.List() {
		a, _ := s.registry.Get(name)
		tools = append(tools, toolInfo{Name: name, Available: a.Available()})
	}
	c.JSON(http.StatusOK, tools)
}

func (s *GinServer) ginHandleRun(c *gin.Context) {
	req, ok := s.ginDecodeRunRequest(c)
	if !ok {
		return
	}
	if !s.ginValidateRunnableTool(c, req.Tool) {
		return
	}
	if !s.ginAcquireRunSlot(c) {
		return
	}
	defer s.releaseRunSlot()

	sess, err := s.sessionMgr.Create(req.Tool, req.Prompt)
	if err != nil {
		c.JSON(http.StatusBadRequest, errorResponse{Error: err.Error(), Code: "unknown_tool", Status: http.StatusBadRequest})
		return
	}

	current, err := s.sessionMgr.Wait(c.Request.Context(), sess.ID)
	if err != nil {
		s.sessionMgr.Cancel(sess.ID)
		c.JSON(http.StatusGatewayTimeout, errorResponse{Error: "request cancelled", Code: "request_cancelled", Status: http.StatusGatewayTimeout})
		return
	}

	c.JSON(http.StatusOK, runResponse{SessionID: current.ID, Tool: current.Tool, Output: current.Output, Error: current.Error})
}

func (s *GinServer) ginHandleStream(c *gin.Context) {
	req, ok := s.ginDecodeRunRequest(c)
	if !ok {
		return
	}
	if !s.ginValidateRunnableTool(c, req.Tool) {
		return
	}
	if !s.ginAcquireRunSlot(c) {
		return
	}
	defer s.releaseRunSlot()

	sessionID, ch, err := s.sessionMgr.Stream(req.Tool, req.Prompt)
	if err != nil {
		c.JSON(http.StatusBadRequest, errorResponse{Error: err.Error(), Code: "unknown_tool", Status: http.StatusBadRequest})
		return
	}

	c.Writer.Header().Set("Content-Type", "text/event-stream")
	c.Writer.Header().Set("Cache-Control", "no-cache")
	c.Writer.Header().Set("Connection", "keep-alive")
	c.Writer.Header().Set("X-Session-ID", sessionID)
	c.Writer.WriteHeader(http.StatusOK)

	fmt.Fprintf(c.Writer, "event: session\ndata: %s\n\n", sessionID)
	c.Writer.Flush()

	ctx := c.Request.Context()
	for {
		select {
		case <-ctx.Done():
			s.sessionMgr.Cancel(sessionID)
			fmt.Fprintf(c.Writer, "event: error\ndata: cancelled\n\n")
			c.Writer.Flush()
			return
		case chunk, ok := <-ch:
			if !ok {
				fmt.Fprintf(c.Writer, "event: done\ndata: complete\n\n")
				c.Writer.Flush()
				return
			}
			if chunk.Error != "" {
				data, _ := json.Marshal(map[string]string{"error": chunk.Error})
				fmt.Fprintf(c.Writer, "event: error\ndata: %s\n\n", data)
				c.Writer.Flush()
				if chunk.Done {
					return
				}
				continue
			}
			if chunk.Done {
				fmt.Fprintf(c.Writer, "event: done\ndata: complete\n\n")
				c.Writer.Flush()
				return
			}
			data, _ := json.Marshal(map[string]string{"text": chunk.Text})
			fmt.Fprintf(c.Writer, "event: token\ndata: %s\n\n", data)
			c.Writer.Flush()
		}
	}
}

// --- Session handlers ---

func (s *GinServer) ginHandleListSessions(c *gin.Context) {
	c.JSON(http.StatusOK, s.sessionMgr.List())
}

func (s *GinServer) ginHandleGetSession(c *gin.Context) {
	sess, err := s.sessionMgr.Get(c.Param("id"))
	if err != nil {
		c.JSON(http.StatusNotFound, errorResponse{Error: err.Error(), Code: "session_not_found", Status: http.StatusNotFound})
		return
	}
	c.JSON(http.StatusOK, sess)
}

func (s *GinServer) ginHandleCancelSession(c *gin.Context) {
	if err := s.sessionMgr.Cancel(c.Param("id")); err != nil {
		c.JSON(http.StatusNotFound, errorResponse{Error: err.Error(), Code: "session_not_found", Status: http.StatusNotFound})
		return
	}
	c.JSON(http.StatusOK, gin.H{"status": "cancelled"})
}

func (s *GinServer) ginHandleDeleteSession(c *gin.Context) {
	if err := s.sessionMgr.Delete(c.Param("id")); err != nil {
		c.JSON(http.StatusNotFound, errorResponse{Error: err.Error(), Code: "session_not_found", Status: http.StatusNotFound})
		return
	}
	c.JSON(http.StatusOK, gin.H{"status": "deleted"})
}

// --- Hook handlers ---

func (s *GinServer) ginHandleGetHookEvents(c *gin.Context) {
	c.JSON(http.StatusOK, s.hookEvents.list())
}

func (s *GinServer) ginHandleClearHookEvents(c *gin.Context) {
	s.hookEvents.clear()
	c.JSON(http.StatusOK, gin.H{"status": "cleared"})
}

func (s *GinServer) ginHandlePostHookEvent(c *gin.Context) {
	limited := http.MaxBytesReader(c.Writer, c.Request.Body, s.options.MaxRequestBytes)
	decoder := json.NewDecoder(limited)
	decoder.DisallowUnknownFields()

	var event hookHTTPEvent
	if err := decoder.Decode(&event); err != nil {
		var maxBytesErr *http.MaxBytesError
		if errors.As(err, &maxBytesErr) {
			c.JSON(http.StatusRequestEntityTooLarge, errorResponse{Error: "hook event is too large", Code: "request_too_large", Status: http.StatusRequestEntityTooLarge})
			return
		}
		c.JSON(http.StatusBadRequest, errorResponse{Error: "invalid hook event: " + err.Error(), Code: "invalid_json", Status: http.StatusBadRequest})
		return
	}
	if event.Time.IsZero() {
		event.Time = time.Now().UTC()
	}
	event = redactHookEvent(event)
	s.hookEvents.add(event)
	c.Status(http.StatusNoContent)
}

// --- Gemini handlers ---

func (s *GinServer) ginHandleGemini(c *gin.Context) {
	fullPath := "/gemini" + c.Param("path")
	model, action, ok := parseGeminiPath(fullPath)
	if !ok {
		c.JSON(http.StatusNotFound, errorResponse{Error: "unknown Gemini endpoint", Code: "unknown_gemini_endpoint", Status: http.StatusNotFound})
		return
	}

	req, prompt, tempFiles, ok := s.ginDecodeGeminiRequest(c)
	if !ok {
		return
	}
	_ = req

	tool, ok := s.ginSelectGeminiTool(c, model)
	if !ok {
		cleanupTempFiles(tempFiles)
		return
	}

	switch action {
	case "generateContent":
		s.ginHandleGeminiGenerateContent(c, tool, prompt, tempFiles)
	case "streamGenerateContent":
		s.ginHandleGeminiStreamGenerateContent(c, tool, prompt, tempFiles)
	default:
		c.JSON(http.StatusNotFound, errorResponse{Error: "unknown Gemini endpoint", Code: "unknown_gemini_endpoint", Status: http.StatusNotFound})
	}
}

func (s *GinServer) ginHandleGeminiGenerateContent(c *gin.Context, tool, prompt string, tempFiles []string) {
	if !s.ginAcquireRunSlot(c) {
		cleanupTempFiles(tempFiles)
		return
	}
	defer s.releaseRunSlot()
	defer cleanupTempFiles(tempFiles)

	sess, err := s.sessionMgr.Create(tool, prompt)
	if err != nil {
		ginWriteGeminiError(c, http.StatusBadRequest, "INVALID_ARGUMENT", err.Error())
		return
	}

	current, err := s.sessionMgr.Wait(c.Request.Context(), sess.ID)
	if err != nil {
		s.sessionMgr.Cancel(sess.ID)
		ginWriteGeminiError(c, http.StatusGatewayTimeout, "DEADLINE_EXCEEDED", "request cancelled")
		return
	}
	if current.Error != "" {
		ginWriteGeminiError(c, http.StatusInternalServerError, "INTERNAL", current.Error)
		return
	}

	c.JSON(http.StatusOK, newGeminiTextResponseWithFinish(current.Output, "STOP"))
}

func (s *GinServer) ginHandleGeminiStreamGenerateContent(c *gin.Context, tool, prompt string, tempFiles []string) {
	if !s.ginAcquireRunSlot(c) {
		cleanupTempFiles(tempFiles)
		return
	}
	defer s.releaseRunSlot()
	defer cleanupTempFiles(tempFiles)

	sessionID, ch, err := s.sessionMgr.Stream(tool, prompt)
	if err != nil {
		ginWriteGeminiError(c, http.StatusBadRequest, "INVALID_ARGUMENT", err.Error())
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
				writeGeminiSSE(c.Writer, newGeminiTextResponseWithFinish("", "STOP"))
				c.Writer.Flush()
				return
			}
			if chunk.Error != "" {
				resp := geminiErrorEnvelope{Error: geminiError{Code: http.StatusInternalServerError, Message: chunk.Error, Status: "INTERNAL"}}
				writeGeminiSSE(c.Writer, resp)
				c.Writer.Flush()
				return
			}
			if chunk.Text != "" {
				writeGeminiSSE(c.Writer, newGeminiTextResponse(chunk.Text))
				c.Writer.Flush()
			}
			if chunk.Done {
				writeGeminiSSE(c.Writer, newGeminiTextResponseWithFinish("", "STOP"))
				c.Writer.Flush()
				return
			}
		}
	}
}

func (s *GinServer) ginDecodeGeminiRequest(c *gin.Context) (geminiGenerateContentRequest, string, []string, bool) {
	limited := http.MaxBytesReader(c.Writer, c.Request.Body, s.options.MaxRequestBytes)
	decoder := json.NewDecoder(limited)

	var req geminiGenerateContentRequest
	if err := decoder.Decode(&req); err != nil {
		if err == io.EOF {
			ginWriteGeminiError(c, http.StatusBadRequest, "INVALID_ARGUMENT", "request body is required")
			return geminiGenerateContentRequest{}, "", nil, false
		}
		var maxBytesErr *http.MaxBytesError
		if errors.As(err, &maxBytesErr) {
			ginWriteGeminiError(c, http.StatusRequestEntityTooLarge, "RESOURCE_EXHAUSTED", "request body is too large")
			return geminiGenerateContentRequest{}, "", nil, false
		}
		ginWriteGeminiError(c, http.StatusBadRequest, "INVALID_ARGUMENT", "invalid JSON: "+err.Error())
		return geminiGenerateContentRequest{}, "", nil, false
	}

	tempFiles, err := processInlineData(&req)
	if err != nil {
		ginWriteGeminiError(c, http.StatusBadRequest, "INVALID_ARGUMENT", "failed to process inline data: "+err.Error())
		return geminiGenerateContentRequest{}, "", tempFiles, false
	}

	prompt := geminiPrompt(req)
	if strings.TrimSpace(prompt) == "" {
		cleanupTempFiles(tempFiles)
		ginWriteGeminiError(c, http.StatusBadRequest, "INVALID_ARGUMENT", "contents must include at least one text part")
		return geminiGenerateContentRequest{}, "", nil, false
	}
	if len(prompt) > s.options.MaxPromptBytes {
		cleanupTempFiles(tempFiles)
		ginWriteGeminiError(c, http.StatusRequestEntityTooLarge, "RESOURCE_EXHAUSTED", "prompt is too large")
		return geminiGenerateContentRequest{}, "", nil, false
	}
	return req, prompt, tempFiles, true
}

func (s *GinServer) ginSelectGeminiTool(c *gin.Context, model string) (string, bool) {
	if instance := c.GetHeader("X-Instance"); instance != "" {
		a, err := s.registry.Get(instance)
		if err != nil || !a.Available() {
			ginWriteGeminiError(c, http.StatusNotFound, "NOT_FOUND", "instance not found: "+instance)
			return "", false
		}
		return instance, true
	}
	name, err := s.registry.SelectByService("gemini", s.options.ToolSelectionStrategy)
	if err != nil {
		ginWriteGeminiError(c, http.StatusServiceUnavailable, "UNAVAILABLE", "no available Gemini sidecar tool")
		return "", false
	}
	return name, true
}

func ginWriteGeminiError(c *gin.Context, status int, geminiStatus, msg string) {
	c.JSON(status, geminiErrorEnvelope{Error: geminiError{Code: status, Message: msg, Status: geminiStatus}})
}

// --- Helpers ---

func (s *GinServer) ginDecodeRunRequest(c *gin.Context) (runRequest, bool) {
	limited := http.MaxBytesReader(c.Writer, c.Request.Body, s.options.MaxRequestBytes)
	decoder := json.NewDecoder(limited)
	decoder.DisallowUnknownFields()

	var req runRequest
	if err := decoder.Decode(&req); err != nil {
		if err == io.EOF {
			c.JSON(http.StatusBadRequest, errorResponse{Error: "request body is required", Code: "empty_body", Status: http.StatusBadRequest})
			return runRequest{}, false
		}
		var maxBytesErr *http.MaxBytesError
		if errors.As(err, &maxBytesErr) {
			c.JSON(http.StatusRequestEntityTooLarge, errorResponse{Error: "request body is too large", Code: "request_too_large", Status: http.StatusRequestEntityTooLarge})
			return runRequest{}, false
		}
		c.JSON(http.StatusBadRequest, errorResponse{Error: "invalid JSON: " + err.Error(), Code: "invalid_json", Status: http.StatusBadRequest})
		return runRequest{}, false
	}
	if err := decoder.Decode(&struct{}{}); err != io.EOF {
		c.JSON(http.StatusBadRequest, errorResponse{Error: "request body must contain a single JSON object", Code: "invalid_json", Status: http.StatusBadRequest})
		return runRequest{}, false
	}

	req.Tool = strings.TrimSpace(req.Tool)
	if req.Tool == "" || req.Prompt == "" {
		c.JSON(http.StatusBadRequest, errorResponse{Error: "tool and prompt are required", Code: "missing_required_field", Status: http.StatusBadRequest})
		return runRequest{}, false
	}
	if len(req.Prompt) > s.options.MaxPromptBytes {
		c.JSON(http.StatusRequestEntityTooLarge, errorResponse{Error: "prompt is too large", Code: "prompt_too_large", Status: http.StatusRequestEntityTooLarge})
		return runRequest{}, false
	}
	return req, true
}

func (s *GinServer) ginAcquireRunSlot(c *gin.Context) bool {
	select {
	case s.runSlots <- struct{}{}:
		return true
	default:
		c.JSON(http.StatusTooManyRequests, errorResponse{Error: "too many concurrent runs", Code: "too_many_concurrent_runs", Status: http.StatusTooManyRequests})
		return false
	}
}

func (s *GinServer) ginValidateRunnableTool(c *gin.Context, name string) bool {
	a, err := s.registry.Get(name)
	if err != nil {
		c.JSON(http.StatusNotFound, errorResponse{Error: err.Error(), Code: "unknown_tool", Status: http.StatusNotFound})
		return false
	}
	if !a.Available() {
		c.JSON(http.StatusServiceUnavailable, errorResponse{Error: "tool is not available: " + name, Code: "tool_unavailable", Status: http.StatusServiceUnavailable})
		return false
	}
	return true
}

