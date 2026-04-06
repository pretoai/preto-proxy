package logging

import (
	"bytes"
	"io"
	"net/http"

	"github.com/preto-ai/preto-proxy/internal/models"
)

// CaptureRequestResponse captures request and response for logging
type CaptureRequestResponse struct {
	RequestBody  []byte
	ResponseBody []byte
	Response     *http.Response
}

// CaptureResponse wraps http.ResponseWriter to capture the response
type ResponseCapture struct {
	http.ResponseWriter
	statusCode int
	body       *bytes.Buffer
}

// NewResponseCapture creates a new response capture wrapper
func NewResponseCapture(w http.ResponseWriter) *ResponseCapture {
	return &ResponseCapture{
		ResponseWriter: w,
		statusCode:     http.StatusOK,
		body:           &bytes.Buffer{},
	}
}

// WriteHeader captures the status code
func (rc *ResponseCapture) WriteHeader(statusCode int) {
	rc.statusCode = statusCode
	rc.ResponseWriter.WriteHeader(statusCode)
}

// Write captures the response body
func (rc *ResponseCapture) Write(b []byte) (int, error) {
	rc.body.Write(b)
	return rc.ResponseWriter.Write(b)
}

// StatusCode returns the captured status code
func (rc *ResponseCapture) StatusCode() int {
	return rc.statusCode
}

// Body returns the captured response body
func (rc *ResponseCapture) Body() []byte {
	return rc.body.Bytes()
}

// ReadRequestBody reads and restores the request body
func ReadRequestBody(r *http.Request) ([]byte, error) {
	if r.Body == nil {
		return []byte{}, nil
	}

	body, err := io.ReadAll(r.Body)
	if err != nil {
		return nil, err
	}

	// Restore body for later reads
	r.Body = io.NopCloser(bytes.NewReader(body))

	return body, nil
}

// CreateLogEntry creates a RequestLog from metadata
func CreateLogEntry(metadata *RequestMetadata) *models.RequestLog {
	return &models.RequestLog{
		RequestID:         metadata.RequestID,
		WorkspaceID:       metadata.WorkspaceID,
		APIKeyID:          metadata.APIKeyID,
		RequestTimestamp:  metadata.RequestTimestamp,
		ResponseTimestamp: metadata.ResponseTimestamp,
		Provider:          metadata.Provider,
		Endpoint:          metadata.Endpoint,
		Feature:           metadata.Feature,
		EndUserID:         metadata.EndUserID,
		Environment:       metadata.Environment,
		Method:            metadata.Method,
		HTTPStatus:        metadata.HTTPStatus,
		ModelRequested:    metadata.ModelRequested,
		ModelUsed:         metadata.ModelUsed,
		PromptTokens:      metadata.PromptTokens,
		CompletionTokens:  metadata.CompletionTokens,
		TotalTokens:       metadata.TotalTokens,
		PromptHash:        metadata.PromptHash,
		IsStreaming:       metadata.IsStreaming,
		Status:            metadata.Status,
		ErrorType:         metadata.ErrorType,
		ErrorMessage:      metadata.ErrorMessage,
		LatencyMs:         metadata.LatencyMs,
		TTFBMs:            metadata.TTFBMs,
		UserAgent:         metadata.UserAgent,
		PromptText:        metadata.PromptText,
		CompletionText:    metadata.CompletionText,
		RoutingApplied:    metadata.RoutingApplied,
		RoutingAction:     metadata.RoutingAction,
		RoutingReason:     metadata.RoutingReason,
		RoutingConfidence: metadata.RoutingConfidence,
		CacheHit:          metadata.CacheHit,
		FallbackUsed:      metadata.FallbackUsed,
		OriginalProvider:  metadata.OriginalProvider,
		FallbackProvider:  metadata.FallbackProvider,
		PIIDetectedCount:      metadata.PIIDetectedCount,
		PIIEntitiesDetected:  metadata.PIIEntitiesDetected,
		PIIEntitiesMasked:    metadata.PIIEntitiesMasked,
		DocumentType:         metadata.DocumentType,
		DocumentOCRPerformed: metadata.DocumentOCRPerformed,
		InputCharacters:       metadata.InputCharacters,
		AgentRunID:            metadata.AgentRunID,
		ContextUtilizationPct:     metadata.ContextUtilizationPct,
		ThinkingTokens:            metadata.ThinkingTokens,
		LongContextPricingApplied: metadata.LongContextPricingApplied,

		// Request Trace fields
		TSAuthCompletedMs:              metadata.TSAuthCompletedMs,
		TSPIIMaskingStartedMs:          metadata.TSPIIMaskingStartedMs,
		TSPIIMaskingCompletedMs:        metadata.TSPIIMaskingCompletedMs,
		TSUpstreamSentMs:               metadata.TSUpstreamSentMs,
		TSUpstreamReceivedMs:           metadata.TSUpstreamReceivedMs,
		TSResponseForwardedMs:          metadata.TSResponseForwardedMs,
		RequestHeadersJSON:             metadata.RequestHeadersJSON,
		ResponseHeadersJSON:            metadata.ResponseHeadersJSON,
		PromptContentOriginalEncrypted: metadata.PromptContentOriginalEncrypted,

		CreatedAt: metadata.ResponseTimestamp,
	}
}
