package proxy

import (
	"net/http"
	"net/url"
)

// Provider defines the interface for LLM provider integrations
type Provider interface {
	// Name returns the provider name (e.g., "openai", "anthropic")
	Name() string

	// BaseURL returns the provider's base URL
	BaseURL() *url.URL

	// RewriteRequest modifies the request before forwarding
	// Returns the target URL for the upstream provider
	RewriteRequest(r *http.Request) (*url.URL, error)

	// ShouldStream determines if the request should be streamed
	ShouldStream(r *http.Request) bool

	// NormalizeModelName converts provider-specific model names to normalized form
	// e.g., "gpt-4-turbo-2024-04-09" -> "gpt-4-turbo"
	NormalizeModelName(model string) string
}
