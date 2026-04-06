package models

import (
	"time"

	"github.com/google/uuid"
)

// RequestLog represents a single LLM API request log entry
type RequestLog struct {
	RequestID         uuid.UUID
	WorkspaceID       int64
	APIKeyID          int64
	RequestTimestamp  time.Time
	ResponseTimestamp time.Time

	// Request metadata
	Provider     string
	Endpoint     string
	Feature      string // X-Preto-Feature tag (e.g. "customer-chat")
	EndUserID    string // X-Preto-User-Id value
	Environment  string // X-Preto-Environment value (e.g. "production")
	Method       string
	HTTPStatus   int

	// Model information
	ModelRequested string
	ModelUsed      string

	// Token usage
	PromptTokens     int
	CompletionTokens int
	TotalTokens      int

	// Cost
	CostUSD float64

	// Request/Response details
	PromptHash     string
	IsStreaming    bool
	StreamOptions  string

	// Error tracking
	Status       string // "success" or "error"
	ErrorType    string
	ErrorMessage string

	// Performance
	LatencyMs int64
	TTFBMs    int64 // Time to first byte (streaming only)

	// Headers
	UserAgent string

	// Prompts (optional, controlled by workspace settings)
	PromptText     string
	CompletionText string

	// Routing
	RoutingApplied    bool
	RoutingAction     string  // "routed", "simulated", "skipped_confidence", "skipped_no_match", "skipped_dry_run"
	RoutingReason     string
	RoutingConfidence float64

	// Cache
	CacheHit bool

	// Fallback
	FallbackUsed     bool
	OriginalProvider string
	FallbackProvider string

	// PII — Phase 3.1 enrichment
	PIIDetectedCount       int
	PIIEntitiesDetected    []string // entity types found (e.g. ["IN_PAN", "EMAIL_ADDRESS"])
	PIIEntitiesMasked      []string // entity types that were masked (action != detect_only)
	DocumentType           string   // X-Preto-Document-Type value
	DocumentOCRPerformed   bool     // true when image was OCR-extracted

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
	// Only populated when PII enforce mode is active and prompt logging is enabled.
	PromptContentOriginalEncrypted *string

	CreatedAt time.Time
}
