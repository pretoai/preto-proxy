package proxy

import (
	"bytes"
	"io"
	"net/http"
	"net/url"
	"time"

	"github.com/go-chi/chi/v5/middleware"
	"github.com/google/uuid"
	"github.com/preto-ai/preto-proxy/internal/logging"
	chimiddleware "github.com/preto-ai/preto-proxy/internal/middleware"
	"github.com/preto-ai/preto-proxy/internal/models"
	"github.com/preto-ai/preto-proxy/internal/observability"
	"github.com/preto-ai/preto-proxy/internal/planlimits"
	"github.com/preto-ai/preto-proxy/pkg/httputil"
	"go.uber.org/zap"
)

// Handler handles proxy requests
type Handler struct {
	registry         *Registry
	logger           *zap.Logger
	bodyLimit        int64
	pipeline         *logging.Pipeline
	planLimits       *planlimits.Checker
	metrics          *observability.Metrics
	mismatchDetector *ProviderMismatchDetector
}

// NewHandler creates a new proxy handler
func NewHandler(
	registry *Registry,
	pipeline *logging.Pipeline,
	planLimits *planlimits.Checker,
	metrics *observability.Metrics,
	logger *zap.Logger,
) *Handler {
	return &Handler{
		registry:         registry,
		logger:           logger,
		bodyLimit:        30 * 1024 * 1024, // 30MB body limit
		pipeline:         pipeline,
		planLimits:       planLimits,
		metrics:          metrics,
		mismatchDetector: NewProviderMismatchDetector(logger),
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

	// Resolve provider from URL path
	provider, err := h.registry.ResolveFromPath(r.URL.Path)
	if err != nil {
		h.logger.Error("failed to resolve provider",
			zap.Error(err),
			zap.String("path", r.URL.Path),
		)
		httputil.ErrorResponse(w, models.ErrBadRequestResponse("unknown provider"))
		return
	}

	// Check plan limits (never blocks, just controls logging)
	shouldLog := h.planLimits.CheckPlanLimit(r.Context(), workspaceCtx)

	// Add Preto headers to response
	AddProxyHeaders(w, requestID)

	// Read request body for logging and processing
	reqBody, err := logging.ReadRequestBody(r)
	if err != nil {
		h.logger.Error("failed to read request body", zap.Error(err))
		httputil.ErrorResponse(w, models.ErrBadRequestResponse("invalid request body"))
		return
	}

	// Gap 10: Detect provider mismatch
	modelName := provider.ExtractRequestModel(reqBody)
	if modelName != "" {
		if suspectedProvider, isMismatch := h.mismatchDetector.DetectMismatch(provider.Name(), modelName); isMismatch {
			if h.metrics != nil {
				h.metrics.ProviderMismatchTotal.WithLabelValues(
					provider.Name(),
					suspectedProvider,
					modelName,
				).Inc()
			}
		}
	}

	// Check if this is a streaming request (body already read above)
	if provider.ShouldStream(reqBody) {
		// Route to streaming handler
		h.HandleStreaming(w, r, provider, requestID, workspaceCtx, reqBody, startTime, shouldLog)
		return
	}

	// Construct upstream URL from provider's base + rewritten path
	upstreamPath := provider.RewritePath(r.URL.Path)
	targetURL := &url.URL{
		Scheme:   provider.BaseURL().Scheme,
		Host:     provider.BaseURL().Host,
		Path:     upstreamPath,
		RawQuery: r.URL.RawQuery,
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

	// Copy original headers first
	for key, values := range r.Header {
		for _, value := range values {
			upstreamReq.Header.Add(key, value)
		}
	}

	// Sanitize headers and inject auth using provider-aware logic
	sanitizer := NewHeaderSanitizer(provider)
	authMode, err := sanitizer.SanitizeAndInject(upstreamReq, workspaceCtx)
	if err != nil {
		h.logger.Error("header sanitization failed",
			zap.Error(err),
			zap.String("provider", provider.Name()),
			zap.String("request_id", requestID),
		)
		httputil.ErrorResponse(w, models.ErrUnauthorized)
		return
	}

	h.logger.Debug("request prepared",
		zap.String("request_id", requestID),
		zap.String("provider", provider.Name()),
		zap.String("auth_mode", authMode),
		zap.String("target_url", targetURL.String()),
	)

	// Forward request to upstream (with retry on 429/5xx)
	resp, err := doWithRetry(provider.HTTPClient(), upstreamReq, reqBody, h.logger)
	if err != nil {
		h.logger.Error("upstream request failed",
			zap.Error(err),
			zap.String("request_id", requestID),
			zap.String("provider", provider.Name()),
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
		zap.String("provider", provider.Name()),
		zap.Int("status", resp.StatusCode),
		zap.Int("bytes", written),
		zap.Duration("duration", duration),
	)

	// Send to async logging pipeline (if within plan limits)
	if shouldLog && h.pipeline != nil {
		// Create mock response for metadata extraction
		mockResp := &http.Response{
			StatusCode: resp.StatusCode,
			Header:     resp.Header,
		}

		// Extract metadata using provider interface
		// Create adapter to convert proxy.Provider to logging.Provider
		adapter := &providerAdapter{provider: provider}
		metadata, err := logging.ExtractMetadata(
			r,
			mockResp,
			reqBody,
			respBody,
			adapter,
			workspaceCtx,
			requestUUID,
			startTime,
		)
		if err != nil {
			h.logger.Warn("failed to extract metadata", zap.Error(err))
		} else {
			// Create log entry and send to pipeline
			logEntry := logging.CreateLogEntry(metadata)
			h.pipeline.Log(logEntry)
		}
	}
}
