package proxy

import (
	"bufio"
	"bytes"
	"context"
	"net/http"
	"net/url"
	"time"

	"github.com/google/uuid"
	"github.com/preto-ai/preto-proxy/internal/logging"
	"github.com/preto-ai/preto-proxy/internal/models"
	"github.com/preto-ai/preto-proxy/pkg/httputil"
	"go.uber.org/zap"
)

// HandleStreaming handles SSE streaming requests
func (h *Handler) HandleStreaming(
	w http.ResponseWriter,
	r *http.Request,
	provider Provider,
	requestID string,
	workspaceCtx *models.WorkspaceContext,
	reqBody []byte,
	startTime time.Time,
	shouldLog bool,
) {
	requestUUID, _ := uuid.Parse(requestID)

	// Add Preto headers
	AddProxyHeaders(w, requestID)

	// Modify request body if provider needs it (e.g., OpenAI stream_options injection)
	modifiedBody := reqBody
	if provider.NeedsStreamBodyModification() {
		var err error
		modifiedBody, err = provider.ModifyStreamRequestBody(reqBody)
		if err != nil {
			h.logger.Error("failed to modify stream request body",
				zap.Error(err),
				zap.String("provider", provider.Name()),
			)
			// Use original body if modification fails
			modifiedBody = reqBody
		}
	}

	// Construct upstream URL
	upstreamPath := provider.RewritePath(r.URL.Path)
	targetURL := &url.URL{
		Scheme:   provider.BaseURL().Scheme,
		Host:     provider.BaseURL().Host,
		Path:     upstreamPath,
		RawQuery: r.URL.RawQuery,
	}

	// Create upstream request with modified body
	upstreamReq, err := http.NewRequestWithContext(
		r.Context(),
		r.Method,
		targetURL.String(),
		bytes.NewReader(modifiedBody),
	)
	if err != nil {
		h.logger.Error("failed to create streaming request", zap.Error(err))
		httputil.ErrorResponse(w, models.ErrInternalServerResponse())
		return
	}

	// Update Content-Length for modified body
	upstreamReq.ContentLength = int64(len(modifiedBody))

	// Copy original headers
	for key, values := range r.Header {
		for _, value := range values {
			upstreamReq.Header.Add(key, value)
		}
	}

	// Sanitize headers and inject auth
	sanitizer := NewHeaderSanitizer(provider)
	authMode, err := sanitizer.SanitizeAndInject(upstreamReq, workspaceCtx)
	if err != nil {
		h.logger.Error("header sanitization failed",
			zap.Error(err),
			zap.String("provider", provider.Name()),
		)
		httputil.ErrorResponse(w, models.ErrUnauthorized)
		return
	}

	// Set streaming timeout
	ctx, cancel := context.WithTimeout(r.Context(), 300*time.Second)
	defer cancel()
	upstreamReq = upstreamReq.WithContext(ctx)

	// Forward request
	h.logger.Debug("forwarding streaming request",
		zap.String("request_id", requestID),
		zap.String("provider", provider.Name()),
		zap.String("auth_mode", authMode),
		zap.String("target_url", targetURL.String()),
	)

	// Get provider's HTTP client
	client := provider.HTTPClient()

	resp, err := client.Do(upstreamReq)
	if err != nil {
		h.logger.Error("streaming request failed", zap.Error(err))
		httputil.ErrorResponse(w, models.ErrServiceUnavailable)
		return
	}
	defer resp.Body.Close()

	// Set SSE headers
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	w.Header().Set("X-Accel-Buffering", "no")

	// Copy other response headers
	CopyHeaders(w.Header(), resp.Header)

	w.WriteHeader(resp.StatusCode)

	// Get flusher for streaming
	flusher, ok := w.(http.Flusher)
	if !ok {
		h.logger.Error("streaming not supported")
		return
	}

	// Stream response chunks using provider-specific logic
	scanner := bufio.NewScanner(resp.Body)
	var streamedChunks [][]byte
	acc := provider.NewStreamAccumulator()

	for scanner.Scan() {
		line := scanner.Bytes()

		// Write chunk immediately
		w.Write(line)
		w.Write([]byte("\n"))
		flusher.Flush()

		// Collect chunks for logging
		chunkCopy := make([]byte, len(line))
		copy(chunkCopy, line)
		streamedChunks = append(streamedChunks, chunkCopy)

		// Process chunk via provider
		provider.ProcessStreamChunk(line, acc)

		// Check if stream is complete
		if provider.IsStreamComplete(line) {
			break
		}
	}

	if err := scanner.Err(); err != nil {
		h.logger.Error("error reading stream", zap.Error(err))
		return
	}

	duration := time.Since(startTime)
	h.logger.Info("streaming request completed",
		zap.String("request_id", requestID),
		zap.String("provider", provider.Name()),
		zap.Int("chunks", len(streamedChunks)),
		zap.Duration("duration", duration),
		zap.Uint32("input_tokens", acc.InputTokens),
		zap.Uint32("output_tokens", acc.OutputTokens),
	)

	// Send to logging pipeline
	if shouldLog && h.pipeline != nil {
		// Create adapter for logging package
		adapter := &providerAdapter{provider: provider}
		metadata := createStreamingMetadata(
			r,
			resp,
			reqBody,
			streamedChunks,
			acc,
			adapter,
			workspaceCtx,
			requestUUID,
			startTime,
		)

		logEntry := logging.CreateLogEntry(metadata)
		h.pipeline.Log(logEntry)

		// Gap 6: Emit streaming error metric
		if acc.Error != nil && h.metrics != nil {
			h.metrics.StreamErrorsTotal.WithLabelValues(
				provider.Name(),
				acc.Error.Type,
			).Inc()
		}
	}
}

// createStreamingMetadata creates metadata for streaming requests
func createStreamingMetadata(
	r *http.Request,
	resp *http.Response,
	reqBody []byte,
	chunks [][]byte,
	acc *StreamTokenAccumulator,
	provider logging.Provider,
	workspaceCtx *models.WorkspaceContext,
	requestID uuid.UUID,
	startTime time.Time,
) *logging.RequestMetadata {
	metadata := &logging.RequestMetadata{
		RequestID:         requestID,
		WorkspaceID:       workspaceCtx.WorkspaceID,
		RequestTimestamp:  startTime,
		ResponseTimestamp: time.Now(),
		Provider:          provider.Name(),
		Endpoint:          r.URL.Path,
		Method:            r.Method,
		HTTPStatus:        resp.StatusCode,
		UserAgent:         r.UserAgent(),
		LatencyMs:         time.Since(startTime).Milliseconds(),
		IsStreaming:       true,
	}

	// Determine status based on error in accumulator
	if acc.Error != nil {
		metadata.Status = "error"
		metadata.ErrorType = acc.Error.Type
		metadata.ErrorMessage = acc.Error.Message
	} else {
		metadata.Status = "success"
	}

	// Extract model from request body
	metadata.ModelRequested = provider.ExtractRequestModel(reqBody)
	metadata.ModelUsed = acc.Model
	if metadata.ModelUsed == "" {
		metadata.ModelUsed = metadata.ModelRequested
	}

	// Extract tokens from accumulator
	metadata.PromptTokens = int(acc.InputTokens)
	metadata.CompletionTokens = int(acc.OutputTokens)
	metadata.TotalTokens = int(acc.InputTokens + acc.OutputTokens)

	// Extract prompt hash
	if promptContent := provider.ExtractPromptContent(reqBody); promptContent != "" {
		metadata.PromptHash = logging.HashPrompt(promptContent)

		// Store prompt text if logging enabled
		if workspaceCtx.PromptLoggingEnabled {
			metadata.PromptText = promptContent
		}
	}

	// Extract completion text from chunks
	if workspaceCtx.PromptLoggingEnabled {
		metadata.CompletionText = extractCompletionFromChunks(chunks, provider)
	}

	return metadata
}

// extractCompletionFromChunks reconstructs the completion from SSE chunks
func extractCompletionFromChunks(chunks [][]byte, provider logging.Provider) string {
	// Combine all chunks into a single response body
	var combined []byte
	for _, chunk := range chunks {
		combined = append(combined, chunk...)
		combined = append(combined, '\n')
	}

	// Use provider to extract completion content
	// This handles provider-specific stream formats
	return provider.ExtractCompletionContent(combined)
}
