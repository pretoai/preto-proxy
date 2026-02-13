package proxy

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/preto-ai/preto-proxy/internal/logging"
	"github.com/preto-ai/preto-proxy/internal/models"
	"github.com/preto-ai/preto-proxy/pkg/httputil"
	"go.uber.org/zap"
)

// HandleStreaming handles SSE streaming requests
func (h *Handler) HandleStreaming(w http.ResponseWriter, r *http.Request, requestID string, workspaceCtx *models.WorkspaceContext, reqBody []byte, startTime time.Time) {
	requestUUID, _ := uuid.Parse(requestID)

	// Check plan limits
	shouldLog := h.planLimits.CheckPlanLimit(r.Context(), workspaceCtx)

	// Add Preto headers
	AddProxyHeaders(w, requestID)

	// Inject stream_options to get token usage (Gap #1)
	modifiedBody, _ := InjectStreamOptions(reqBody, h.logger)

	// Rewrite request URL
	targetURL, err := h.provider.RewriteRequest(r)
	if err != nil {
		h.logger.Error("failed to rewrite streaming request", zap.Error(err))
		httputil.ErrorResponse(w, models.ErrBadRequestResponse(err.Error()))
		return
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

	// Sanitize and copy headers
	upstreamReq.Header = SanitizeRequestHeaders(r)
	upstreamReq.Header.Set("Content-Length", string(rune(len(modifiedBody))))

	// Set streaming timeout
	ctx, cancel := context.WithTimeout(r.Context(), 300*time.Second)
	defer cancel()
	upstreamReq = upstreamReq.WithContext(ctx)

	// Forward request
	h.logger.Debug("forwarding streaming request",
		zap.String("request_id", requestID),
		zap.String("target_url", targetURL.String()),
	)

	resp, err := h.client.Do(upstreamReq)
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

	// Stream response chunks
	scanner := bufio.NewScanner(resp.Body)
	var streamedChunks []string
	var finalUsage *StreamUsage

	for scanner.Scan() {
		line := scanner.Text()

		// Write chunk immediately
		w.Write([]byte(line + "\n"))
		flusher.Flush()

		// Collect chunks for logging
		streamedChunks = append(streamedChunks, line)

		// Extract usage from final chunk
		if strings.HasPrefix(line, "data: ") && !strings.Contains(line, "[DONE]") {
			usage := extractUsageFromChunk(line)
			if usage != nil {
				finalUsage = usage
			}
		}
	}

	if err := scanner.Err(); err != nil {
		h.logger.Error("error reading stream", zap.Error(err))
		return
	}

	duration := time.Since(startTime)
	h.logger.Info("streaming request completed",
		zap.String("request_id", requestID),
		zap.Int("chunks", len(streamedChunks)),
		zap.Duration("duration", duration),
	)

	// Send to logging pipeline
	if shouldLog && h.pipeline != nil {
		metadata := createStreamingMetadata(
			r,
			resp,
			reqBody,
			streamedChunks,
			finalUsage,
			workspaceCtx,
			requestUUID,
			startTime,
		)

		logEntry := logging.CreateLogEntry(metadata)
		h.pipeline.Log(logEntry)
	}
}

// StreamUsage holds usage information from streaming response
type StreamUsage struct {
	PromptTokens     int
	CompletionTokens int
	TotalTokens      int
}

// extractUsageFromChunk extracts usage info from SSE chunk
func extractUsageFromChunk(line string) *StreamUsage {
	// Remove "data: " prefix
	data := strings.TrimPrefix(line, "data: ")

	var chunk map[string]interface{}
	if err := json.Unmarshal([]byte(data), &chunk); err != nil {
		return nil
	}

	// Look for usage field
	usage, ok := chunk["usage"].(map[string]interface{})
	if !ok {
		return nil
	}

	streamUsage := &StreamUsage{}

	if pt, ok := usage["prompt_tokens"].(float64); ok {
		streamUsage.PromptTokens = int(pt)
	}
	if ct, ok := usage["completion_tokens"].(float64); ok {
		streamUsage.CompletionTokens = int(ct)
	}
	if tt, ok := usage["total_tokens"].(float64); ok {
		streamUsage.TotalTokens = int(tt)
	}

	// Only return if we found actual usage data
	if streamUsage.TotalTokens > 0 {
		return streamUsage
	}

	return nil
}

// createStreamingMetadata creates metadata for streaming requests
func createStreamingMetadata(
	r *http.Request,
	resp *http.Response,
	reqBody []byte,
	chunks []string,
	usage *StreamUsage,
	workspaceCtx *models.WorkspaceContext,
	requestID uuid.UUID,
	startTime time.Time,
) *logging.RequestMetadata {
	metadata := &logging.RequestMetadata{
		RequestID:         requestID,
		WorkspaceID:       workspaceCtx.WorkspaceID,
		RequestTimestamp:  startTime,
		ResponseTimestamp: time.Now(),
		Provider:          "openai",
		Endpoint:          r.URL.Path,
		Method:            r.Method,
		HTTPStatus:        resp.StatusCode,
		UserAgent:         r.UserAgent(),
		LatencyMs:         time.Since(startTime).Milliseconds(),
		IsStreaming:       true,
		Status:            "success",
	}

	// Parse request body
	var reqData map[string]interface{}
	if err := json.Unmarshal(reqBody, &reqData); err == nil {
		if model, ok := reqData["model"].(string); ok {
			metadata.ModelRequested = model
			metadata.ModelUsed = model
		}

		if messages, ok := reqData["messages"]; ok {
			metadata.PromptHash = logging.HashPrompt(messages)

			if workspaceCtx.PromptLoggingEnabled {
				if messagesJSON, err := json.Marshal(messages); err == nil {
					metadata.PromptText = string(messagesJSON)
				}
			}
		}
	}

	// Extract tokens from usage
	if usage != nil {
		metadata.PromptTokens = usage.PromptTokens
		metadata.CompletionTokens = usage.CompletionTokens
		metadata.TotalTokens = usage.TotalTokens
	}

	// Extract completion text from chunks
	if workspaceCtx.PromptLoggingEnabled {
		metadata.CompletionText = extractCompletionFromChunks(chunks)
	}

	return metadata
}

// extractCompletionFromChunks reconstructs the completion from SSE chunks
func extractCompletionFromChunks(chunks []string) string {
	var completion strings.Builder

	for _, line := range chunks {
		if !strings.HasPrefix(line, "data: ") || strings.Contains(line, "[DONE]") {
			continue
		}

		data := strings.TrimPrefix(line, "data: ")

		var chunk map[string]interface{}
		if err := json.Unmarshal([]byte(data), &chunk); err != nil {
			continue
		}

		choices, ok := chunk["choices"].([]interface{})
		if !ok || len(choices) == 0 {
			continue
		}

		choice, ok := choices[0].(map[string]interface{})
		if !ok {
			continue
		}

		delta, ok := choice["delta"].(map[string]interface{})
		if !ok {
			continue
		}

		if content, ok := delta["content"].(string); ok {
			completion.WriteString(content)
		}
	}

	return completion.String()
}
