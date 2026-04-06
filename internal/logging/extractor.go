package logging

import (
	"encoding/json"
	"net/http"
	"time"

	"github.com/google/uuid"
	"github.com/preto-ai/preto-proxy/internal/models"
)

// TokenUsage represents extracted token counts
// Matches proxy.TokenUsage to avoid conversion
type TokenUsage struct {
	InputTokens    uint32
	OutputTokens   uint32
	TotalTokens    uint32
	ThinkingTokens uint32 // Gemini thinking tokens (billed at output rate, already in OutputTokens)
	Model          string
}

// Provider interface for metadata extraction (avoid circular dependency)
// This is a subset of the full proxy.Provider interface
type Provider interface {
	Name() string
	ExtractRequestModel(body []byte) string
	ExtractUsage(statusCode int, body []byte) TokenUsage
	ExtractErrorCode(statusCode int, body []byte) string
	ExtractPromptContent(body []byte) string
	ExtractCompletionContent(body []byte) string
}

// RequestMetadata holds extracted metadata from request/response
type RequestMetadata struct {
	RequestID         uuid.UUID
	WorkspaceID       int64
	APIKeyID          int64
	RequestTimestamp  time.Time
	ResponseTimestamp time.Time
	Provider          string
	Endpoint          string
	Feature           string // X-Preto-Feature tag (e.g. "customer-chat")
	EndUserID         string // X-Preto-User-Id value
	Environment       string // X-Preto-Environment value (e.g. "production")
	Method            string
	HTTPStatus        int
	ModelRequested    string
	ModelUsed         string
	PromptTokens      int
	CompletionTokens  int
	TotalTokens       int
	PromptHash        string
	IsStreaming       bool
	Status            string // "success" or "error"
	ErrorType         string
	ErrorMessage      string
	LatencyMs         int64
	TTFBMs            int64 // Time to first byte (streaming only)
	UserAgent         string
	PromptText        string
	CompletionText    string

	// Routing
	RoutingApplied    bool
	RoutingAction     string
	RoutingReason     string
	RoutingConfidence float64

	// Cache
	CacheHit bool

	// Fallback
	FallbackUsed     bool
	OriginalProvider string
	FallbackProvider string
	FallbackModel    string

	// PII — Phase 3.1 enrichment
	PIIDetectedCount     int
	PIIEntitiesDetected  []string // entity types found
	PIIEntitiesMasked    []string // entity types that were masked
	DocumentType         string   // X-Preto-Document-Type header value
	DocumentOCRPerformed bool     // true when image was OCR-extracted

	// Phase 2: TTS character billing
	InputCharacters int

	// Phase 2: Agent run tracking
	AgentRunID string

	// Phase 2: Context window utilization
	ContextUtilizationPct float32

	// Gemini thinking tokens (tracked separately; already included in CompletionTokens)
	ThinkingTokens int

	// Gap 3.2: Gemini context-length tiered pricing
	LongContextPricingApplied bool

	// Request Trace: per-stage timestamps (ms relative to request start; 0.0 = stage skipped)
	TSAuthCompletedMs        float64
	TSPIIMaskingStartedMs    float64
	TSPIIMaskingCompletedMs  float64
	TSUpstreamSentMs         float64
	TSUpstreamReceivedMs     float64
	TSResponseForwardedMs    float64

	// Request Trace: headers captured as JSON strings (auth values redacted)
	RequestHeadersJSON  *string
	ResponseHeadersJSON *string

	// Request Trace: original prompt before PII masking (AES-256 encrypted)
	PromptContentOriginalEncrypted *string
}

// ExtractMetadata extracts metadata from request and response using provider interface
func ExtractMetadata(
	req *http.Request,
	resp *http.Response,
	reqBody []byte,
	respBody []byte,
	provider Provider,
	workspaceCtx *models.WorkspaceContext,
	requestID uuid.UUID,
	startTime time.Time,
) (*RequestMetadata, error) {

	metadata := &RequestMetadata{
		RequestID:         requestID,
		WorkspaceID:       workspaceCtx.WorkspaceID,
		APIKeyID:          workspaceCtx.APIKeyID,
		RequestTimestamp:  startTime,
		ResponseTimestamp: time.Now(),
		Provider:          provider.Name(),
		Endpoint:          req.URL.Path,
		Feature:           req.Header.Get("X-Preto-Feature"),
		EndUserID:         req.Header.Get("X-Preto-User-Id"),
		Environment:       req.Header.Get("X-Preto-Environment"),
		AgentRunID:        req.Header.Get("X-Preto-Agent-Run-Id"),
		DocumentType:      req.Header.Get("X-Preto-Document-Type"),
		Method:            req.Method,
		HTTPStatus:        resp.StatusCode,
		UserAgent:         req.UserAgent(),
		LatencyMs:         time.Since(startTime).Milliseconds(),
	}

	// Extract model from request using provider
	metadata.ModelRequested = provider.ExtractRequestModel(reqBody)

	// Check if streaming (from request body)
	var reqData map[string]interface{}
	if err := json.Unmarshal(reqBody, &reqData); err == nil {
		if stream, ok := reqData["stream"].(bool); ok {
			metadata.IsStreaming = stream
		}
	}

	// Handle success vs error responses
	if resp.StatusCode >= 200 && resp.StatusCode < 300 {
		// Success response
		metadata.Status = "success"

		// Extract usage using provider
		usage := provider.ExtractUsage(resp.StatusCode, respBody)
		metadata.PromptTokens = int(usage.InputTokens)
		metadata.CompletionTokens = int(usage.OutputTokens)
		metadata.TotalTokens = int(usage.TotalTokens)
		metadata.ThinkingTokens = int(usage.ThinkingTokens)
		metadata.ModelUsed = usage.Model

		// Extract completion text if logging enabled
		if workspaceCtx.PromptLoggingEnabled {
			metadata.CompletionText = provider.ExtractCompletionContent(respBody)
		}
	} else {
		// Error response
		metadata.Status = "error"
		metadata.ErrorType = provider.ExtractErrorCode(resp.StatusCode, respBody)

		// Extract error message
		var errData map[string]interface{}
		if err := json.Unmarshal(respBody, &errData); err == nil {
			if errorObj, ok := errData["error"].(map[string]interface{}); ok {
				if errMsg, ok := errorObj["message"].(string); ok {
					metadata.ErrorMessage = errMsg
				}
			}
		}

		// Fallback to generic error if parsing failed
		if metadata.ErrorMessage == "" {
			metadata.ErrorMessage = http.StatusText(resp.StatusCode)
		}
	}

	// If model used is not set, use requested model
	if metadata.ModelUsed == "" {
		metadata.ModelUsed = metadata.ModelRequested
	}

	// Extract prompt content for hashing
	if promptContent := provider.ExtractPromptContent(reqBody); promptContent != "" {
		metadata.PromptHash = HashPrompt(promptContent)

		// Store prompt text if logging enabled
		if workspaceCtx.PromptLoggingEnabled {
			metadata.PromptText = promptContent
		}
	}

	return metadata, nil
}
