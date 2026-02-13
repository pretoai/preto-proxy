package models

import (
	"time"

	"github.com/google/uuid"
)

// RequestLog represents a single LLM API request log entry
type RequestLog struct {
	RequestID         uuid.UUID
	WorkspaceID       uuid.UUID
	RequestTimestamp  time.Time
	ResponseTimestamp time.Time

	// Request metadata
	Provider     string
	Endpoint     string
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

	// Headers
	UserAgent string

	// Prompts (optional, controlled by workspace settings)
	PromptText     string
	CompletionText string

	CreatedAt time.Time
}
