package proxy

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5/middleware"
	"github.com/google/uuid"
	"github.com/preto-ai/preto-proxy/internal/config"
	"github.com/preto-ai/preto-proxy/internal/logging"
	chimiddleware "github.com/preto-ai/preto-proxy/internal/middleware"
	"github.com/preto-ai/preto-proxy/internal/models"
	"github.com/preto-ai/preto-proxy/internal/planlimits"
	"github.com/preto-ai/preto-proxy/pkg/httputil"
	"go.uber.org/zap"
)

// Handler handles proxy requests
type Handler struct {
	provider      Provider
	client        *http.Client
	logger        *zap.Logger
	bodyLimit     int64
	pipeline      *logging.Pipeline
	planLimits    *planlimits.Checker
}

// NewHandler creates a new proxy handler
func NewHandler(provider Provider, cfg config.OpenAIConfig, pipeline *logging.Pipeline, planLimits *planlimits.Checker, logger *zap.Logger) *Handler {
	transport := NewTransport(cfg)

	return &Handler{
		provider: provider,
		client: &http.Client{
			Transport: transport,
			Timeout:   cfg.Timeout.Read,
			CheckRedirect: func(req *http.Request, via []*http.Request) error {
				return http.ErrUseLastResponse
			},
		},
		logger:     logger,
		bodyLimit:  30 * 1024 * 1024, // 30MB body limit
		pipeline:   pipeline,
		planLimits: planLimits,
	}
}

// ServeHTTP handles the proxy request
func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	requestID := middleware.GetReqID(r.Context())
	if requestID == "" {
		requestID = uuid.New().String()
	}
	requestUUID, _ := uuid.Parse(requestID)
	startTime := time.Now()

	// Get workspace context from auth middleware
	workspaceCtx := chimiddleware.GetWorkspaceContext(r.Context())
	if workspaceCtx == nil {
		h.logger.Error("workspace context not found")
		httputil.ErrorResponse(w, models.ErrUnauthorized)
		return
	}

	// Check plan limits (never blocks, just controls logging)
	shouldLog := h.planLimits.CheckPlanLimit(r.Context(), workspaceCtx)

	// Add Preto headers to response
	AddProxyHeaders(w, requestID)

	// Read request body for logging
	reqBody, err := logging.ReadRequestBody(r)
	if err != nil {
		h.logger.Error("failed to read request body", zap.Error(err))
		httputil.ErrorResponse(w, models.ErrBadRequestResponse("invalid request body"))
		return
	}

	// Check if this is a streaming request
	if h.provider.ShouldStream(r) {
		// Route to streaming handler
		h.HandleStreaming(w, r, requestID, workspaceCtx, reqBody, startTime)
		return
	}

	// Rewrite request URL for upstream
	targetURL, err := h.provider.RewriteRequest(r)
	if err != nil {
		h.logger.Error("failed to rewrite request",
			zap.Error(err),
			zap.String("request_id", requestID),
		)
		httputil.ErrorResponse(w, models.ErrBadRequestResponse(err.Error()))
		return
	}

	// Create upstream request
	upstreamReq, err := http.NewRequestWithContext(
		r.Context(),
		r.Method,
		targetURL.String(),
		bytes.NewReader(reqBody),
	)
	if err != nil {
		h.logger.Error("failed to create upstream request",
			zap.Error(err),
			zap.String("request_id", requestID),
		)
		httputil.ErrorResponse(w, models.ErrInternalServerResponse())
		return
	}

	// Sanitize and copy headers
	upstreamReq.Header = SanitizeRequestHeaders(r)

	// Set timeout context based on request type
	ctx := r.Context()
	if h.provider.ShouldStream(r) {
		// Longer timeout for streaming
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, 300*time.Second)
		defer cancel()
		upstreamReq = upstreamReq.WithContext(ctx)
	}

	// Forward request to upstream
	h.logger.Debug("forwarding request",
		zap.String("request_id", requestID),
		zap.String("method", r.Method),
		zap.String("target_url", targetURL.String()),
		zap.String("provider", h.provider.Name()),
	)

	resp, err := h.client.Do(upstreamReq)
	if err != nil {
		h.logger.Error("upstream request failed",
			zap.Error(err),
			zap.String("request_id", requestID),
			zap.String("target_url", targetURL.String()),
		)
		httputil.ErrorResponse(w, models.ErrServiceUnavailable)
		return
	}
	defer resp.Body.Close()

	// Read response body for logging
	respBody, err := io.ReadAll(resp.Body)
	if err != nil {
		h.logger.Error("failed to read response body", zap.Error(err))
		httputil.ErrorResponse(w, models.ErrInternalServerResponse())
		return
	}

	// Copy response headers
	CopyHeaders(w.Header(), resp.Header)

	// Set status code
	w.WriteHeader(resp.StatusCode)

	// Write response body
	written, err := w.Write(respBody)
	if err != nil {
		h.logger.Error("failed to write response body",
			zap.Error(err),
			zap.String("request_id", requestID),
		)
		return
	}

	duration := time.Since(startTime)
	h.logger.Info("request completed",
		zap.String("request_id", requestID),
		zap.Int("status", resp.StatusCode),
		zap.Int("bytes", written),
		zap.Duration("duration", duration),
	)

	// Phase 3: Send to async logging pipeline (if within plan limits)
	if shouldLog && h.pipeline != nil {
		// Create mock response for metadata extraction
		mockResp := &http.Response{
			StatusCode: resp.StatusCode,
			Header:     resp.Header,
		}

		// Extract metadata
		metadata, err := logging.ExtractMetadata(r, mockResp, reqBody, respBody, workspaceCtx, requestUUID, startTime)
		if err != nil {
			h.logger.Warn("failed to extract metadata", zap.Error(err))
		} else {
			// Create log entry and send to pipeline
			logEntry := logging.CreateLogEntry(metadata)
			h.pipeline.Log(logEntry)
		}
	}
}
