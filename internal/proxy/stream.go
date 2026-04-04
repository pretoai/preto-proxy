package proxy

import (
	"bufio"
	"bytes"
	"context"
	"fmt"
	"net/http"
	"net/url"
	"time"

	"github.com/getsentry/sentry-go"
	"github.com/google/uuid"
	"github.com/preto-ai/preto-proxy/internal/guardrails"
	"github.com/preto-ai/preto-proxy/internal/logging"
	chimiddleware "github.com/preto-ai/preto-proxy/internal/middleware"
	"github.com/preto-ai/preto-proxy/internal/models"
	"github.com/preto-ai/preto-proxy/internal/routing"
	"github.com/preto-ai/preto-proxy/pkg/httputil"
	"go.uber.org/zap"
)

// traceTimestamps carries per-stage timestamp data from HandleStreaming into createStreamingMetadata.
type traceTimestamps struct {
	AuthCompletedMs            float64
	PIIMaskingStartedMs        float64
	PIIMaskingCompletedMs      float64
	UpstreamSentMs             float64
	UpstreamReceivedMs         float64
	ResponseForwardedMs        float64
	RequestHeadersJSON         string
	ResponseHeadersJSON        string
	PromptContentOriginalEncrypted *string
}

// PIIStreamContext carries PII masking results from handler.go into the streaming path.
type PIIStreamContext struct {
	EntitiesDetected            []string
	EntitiesMasked              []string
	DocumentType                string
	DocumentOCRPerformed        bool
	MaskingStartedMs            float64
	MaskingCompletedMs          float64
	PromptContentOriginalEncrypted *string
}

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
	estimatedCostUSD float64,
	routingDecision routing.RoutingDecision,
	maskMapping *guardrails.MaskMapping,
	piiCtx PIIStreamContext,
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

	// Construct upstream URL. Use UpstreamQueryModifier (if implemented) to inject
	// provider-specific query params (e.g., alt=sse for Gemini streaming) via
	// url.Values rather than embedding them in the path string, which would cause
	// url.URL to encode "?" as "%3F".
	upstreamPath := provider.RewritePath(r.URL.Path)
	params := r.URL.Query()
	if qmod, ok := provider.(UpstreamQueryModifier); ok {
		params = qmod.ModifyUpstreamQuery(upstreamPath, params)
	}
	targetURL := &url.URL{
		Scheme:   provider.BaseURL().Scheme,
		Host:     provider.BaseURL().Host,
		Path:     upstreamPath,
		RawQuery: params.Encode(),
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

	// Set Content-Length for the upstream request.
	// If body was modified by PII masking the size may differ from the original
	// Content-Length header — let the upstream use chunked transfer encoding instead.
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

	// Trace: capture auth-completed timestamp from context
	tsAuthCompletedMs := func() float64 {
		authCompletedAt := chimiddleware.GetAuthCompletedAt(r.Context())
		if authCompletedAt.IsZero() {
			return 0.0
		}
		return float64(authCompletedAt.Sub(startTime).Milliseconds())
	}()

	// Trace: capture request headers before forwarding (after sanitize so auth is redacted)
	reqHeadersJSON := CaptureRequestHeaders(upstreamReq)

	tsUpstreamSentMs := float64(time.Since(startTime).Milliseconds())

	// Forward request to upstream (with retry on 429/5xx, before any bytes written to client)
	resp, err := doWithRetry(provider.HTTPClient(), upstreamReq, modifiedBody, h.logger)
	if err != nil {
		h.logger.Error("streaming request failed", zap.Error(err))
		if hub := sentry.GetHubFromContext(r.Context()); hub != nil {
			hub.WithScope(func(scope *sentry.Scope) {
				scope.SetTag("provider", provider.Name())
				scope.SetTag("request_id", requestID)
				scope.SetExtra("target_url", targetURL.String())
				hub.CaptureException(err)
			})
		}
		// Release budget reservation on upstream failure
		if estimatedCostUSD > 0 && h.planLimits != nil {
			wsID := fmt.Sprintf("%d", workspaceCtx.WorkspaceID)
			go func() {
				if releaseErr := h.planLimits.ReleaseBudget(context.Background(), wsID, estimatedCostUSD, workspaceCtx.Timezone); releaseErr != nil {
					h.logger.Warn("failed to release streaming budget reservation", zap.Error(releaseErr))
				}
			}()
		}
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
	var ttfbMs int64

	for scanner.Scan() {
		line := scanner.Bytes()

		// Capture time-to-first-byte on first non-empty chunk
		if ttfbMs == 0 && len(line) > 0 {
			ttfbMs = time.Since(startTime).Milliseconds()
		}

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

	// Async budget settlement: adjust estimated → actual cost after stream completes
	if estimatedCostUSD > 0 && h.planLimits != nil && h.pricingTable != nil {
		wsID := fmt.Sprintf("%d", workspaceCtx.WorkspaceID)
		modelForCost := acc.Model
		if modelForCost == "" {
			modelForCost = provider.ExtractRequestModel(reqBody)
		}
		actualCostUSD := h.pricingTable.CalculateCost(provider.Name(), modelForCost, int(acc.InputTokens), int(acc.OutputTokens))
		go func() {
			settleCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			if settleErr := h.planLimits.SettleBudget(settleCtx, wsID, estimatedCostUSD, actualCostUSD, workspaceCtx.Timezone); settleErr != nil {
				h.logger.Warn("failed to settle streaming budget", zap.Error(settleErr))
			}
		}()
	}

	duration := time.Since(startTime)
	h.logger.Info("streaming request completed",
		zap.String("request_id", requestID),
		zap.String("provider", provider.Name()),
		zap.Int("chunks", len(streamedChunks)),
		zap.Duration("duration", duration),
		zap.Int64("ttfb_ms", ttfbMs),
		zap.Uint32("input_tokens", acc.InputTokens),
		zap.Uint32("output_tokens", acc.OutputTokens),
	)

	// Send to logging pipeline
	if shouldLog && h.pipeline != nil {
		// Create adapter for logging package
		adapter := &providerAdapter{provider: provider}
		tsResponseForwardedMs := float64(time.Since(startTime).Milliseconds())
		respHeadersJSON := CaptureResponseHeaders(resp)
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
			ttfbMs,
			traceTimestamps{
				AuthCompletedMs:             tsAuthCompletedMs,
				PIIMaskingStartedMs:         piiCtx.MaskingStartedMs,
				PIIMaskingCompletedMs:       piiCtx.MaskingCompletedMs,
				UpstreamSentMs:              tsUpstreamSentMs,
				UpstreamReceivedMs:          float64(ttfbMs),
				ResponseForwardedMs:         tsResponseForwardedMs,
				RequestHeadersJSON:          reqHeadersJSON,
				ResponseHeadersJSON:         respHeadersJSON,
				PromptContentOriginalEncrypted: piiCtx.PromptContentOriginalEncrypted,
			},
		)

		// Enrich metadata with routing decision
		metadata.RoutingApplied = routingDecision.Applied
		metadata.RoutingAction = routingDecision.Action
		metadata.RoutingReason = routingDecision.Reason
		metadata.RoutingConfidence = routingDecision.Confidence

		// Enrich with PII detection (Phase 3.1)
		if len(piiCtx.EntitiesDetected) > 0 {
			metadata.PIIDetectedCount = len(piiCtx.EntitiesDetected)
			metadata.PIIEntitiesDetected = piiCtx.EntitiesDetected
			metadata.PIIEntitiesMasked = piiCtx.EntitiesMasked
			metadata.DocumentOCRPerformed = piiCtx.DocumentOCRPerformed
		} else if maskMapping != nil {
			metadata.PIIDetectedCount = len(maskMapping.Entries)
		}
		if piiCtx.DocumentType != "" {
			metadata.DocumentType = piiCtx.DocumentType
		}

		// Phase 2: Character billing for TTS providers
		if charProvider, ok := provider.(CharacterBillingProvider); ok {
			if charProvider.IsCharacterBased(r.URL.Path) {
				metadata.InputCharacters = charProvider.ExtractCharacterCount(reqBody)
			}
		}

		// Phase 2: Context window utilization
		if h.pricingTable != nil && metadata.PromptTokens > 0 {
			contextWindow := h.pricingTable.GetContextWindow(provider.Name(), metadata.ModelUsed)
			if contextWindow > 0 {
				totalTokens := metadata.PromptTokens + metadata.CompletionTokens
				metadata.ContextUtilizationPct = float32(totalTokens) / float32(contextWindow) * 100
			}
		}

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
	ttfbMs int64,
	trace traceTimestamps,
) *logging.RequestMetadata {
	metadata := &logging.RequestMetadata{
		RequestID:         requestID,
		WorkspaceID:       workspaceCtx.WorkspaceID,
		APIKeyID:          workspaceCtx.APIKeyID,
		RequestTimestamp:  startTime,
		ResponseTimestamp: time.Now(),
		Provider:          provider.Name(),
		Endpoint:          r.URL.Path,
		Feature:           r.Header.Get("X-Preto-Feature"),
		EndUserID:         r.Header.Get("X-Preto-User-Id"),
		Environment:       r.Header.Get("X-Preto-Environment"),
		AgentRunID:        r.Header.Get("X-Preto-Agent-Run-Id"),
		Method:            r.Method,
		HTTPStatus:        resp.StatusCode,
		UserAgent:         r.UserAgent(),
		LatencyMs:         time.Since(startTime).Milliseconds(),
		TTFBMs:            ttfbMs,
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
	metadata.ThinkingTokens = int(acc.ThinkingTokens)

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

	// Populate request trace fields
	metadata.TSAuthCompletedMs = trace.AuthCompletedMs
	metadata.TSPIIMaskingStartedMs = trace.PIIMaskingStartedMs
	metadata.TSPIIMaskingCompletedMs = trace.PIIMaskingCompletedMs
	metadata.TSUpstreamSentMs = trace.UpstreamSentMs
	metadata.TSUpstreamReceivedMs = trace.UpstreamReceivedMs
	metadata.TSResponseForwardedMs = trace.ResponseForwardedMs
	if trace.RequestHeadersJSON != "" {
		metadata.RequestHeadersJSON = &trace.RequestHeadersJSON
	}
	if trace.ResponseHeadersJSON != "" {
		metadata.ResponseHeadersJSON = &trace.ResponseHeadersJSON
	}
	metadata.PromptContentOriginalEncrypted = trace.PromptContentOriginalEncrypted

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
