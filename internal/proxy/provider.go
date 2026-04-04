package proxy

import (
	"net/http"
	"net/url"
)

// TokenUsage represents extracted token counts from a provider response
// This is defined here to avoid circular dependency with logging package
type TokenUsage struct {
	InputTokens    uint32
	OutputTokens   uint32
	TotalTokens    uint32
	ThinkingTokens uint32 // Gemini thinking/reasoning tokens (billed at output rate, included in OutputTokens)
	Model          string
}

// StreamTokenAccumulator tracks token usage across streaming chunks
type StreamTokenAccumulator struct {
	InputTokens    uint32
	OutputTokens   uint32
	ThinkingTokens uint32 // Gemini thinking tokens tracked from final stream chunk
	Model          string
	Complete       bool
	Error          *StreamError
}

// StreamError represents an error that occurred during streaming
type StreamError struct {
	Type    string
	Message string
}

// Provider defines the interface for LLM provider integrations
type Provider interface {
	// Identity
	Name() string
	BaseURL() *url.URL

	// HTTP client (provider-specific timeouts and connection pooling)
	HTTPClient() *http.Client

	// URL handling
	RewritePath(proxyPath string) string

	// Authentication
	AuthHeaderName() string
	FormatAuthHeader(apiKey string) string
	InjectRequiredHeaders(req *http.Request)
	CustomerAuthHeaderName() string

	// Request analysis
	ShouldStream(body []byte) bool
	ExtractRequestModel(body []byte) string

	// Response parsing (non-streaming)
	ExtractUsage(statusCode int, body []byte) TokenUsage

	// Streaming
	NewStreamAccumulator() *StreamTokenAccumulator
	ProcessStreamChunk(chunk []byte, acc *StreamTokenAccumulator)
	IsStreamComplete(chunk []byte) bool
	NeedsStreamBodyModification() bool
	ModifyStreamRequestBody(body []byte) ([]byte, error)

	// Error parsing
	ExtractErrorCode(statusCode int, body []byte) string

	// Prompt extraction (for hashing and logging)
	ExtractPromptContent(body []byte) string
	ExtractCompletionContent(body []byte) string

	// Model normalization
	NormalizeModelName(model string) string
}

// PathStreamDetector is an optional interface for providers where streaming is
// signaled by the URL path rather than the request body (e.g., Gemini native API
// uses :streamGenerateContent in the path, not "stream": true in the body).
type PathStreamDetector interface {
	IsStreamingPath(path string) bool
}

// CharacterBillingProvider is an optional interface for providers that bill
// by characters instead of tokens (e.g., TTS endpoints).
type CharacterBillingProvider interface {
	IsCharacterBased(endpoint string) bool
	ExtractCharacterCount(reqBody []byte) int
	BillingDimension() string // "characters"
}

// StoredKeyProvider is an optional interface for providers whose keys are stored
// in the database under a different name than their routing Name().
// Gemini providers route as "gemini"/"gemini-openai" but keys are stored as "google"
// in the preto-api ProviderKeyType enum and the preto-web settings dropdown.
type StoredKeyProvider interface {
	StoredKeyProviderName() string
}

// UpstreamQueryModifier is an optional interface for providers that need to inject
// or modify query parameters on upstream requests beyond what the client sent.
// Use this instead of embedding query strings in the path string returned by
// RewritePath — Go's url.URL encodes "?" in Path to "%3F", breaking the URL.
type UpstreamQueryModifier interface {
	ModifyUpstreamQuery(upstreamPath string, query url.Values) url.Values
}

// UtilityEndpoint is an optional interface for providers with utility paths
// (e.g., token counting, model listing) that should be proxied but not logged
// to ClickHouse and not counted against plan limits.
type UtilityEndpoint interface {
	IsUtilityPath(path string) bool
}
