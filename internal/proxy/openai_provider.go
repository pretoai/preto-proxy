package proxy

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
)

// OpenAIProvider implements the Provider interface for OpenAI
type OpenAIProvider struct {
	baseURL *url.URL
}

// NewOpenAIProvider creates a new OpenAI provider
func NewOpenAIProvider(baseURL string) (*OpenAIProvider, error) {
	u, err := url.Parse(baseURL)
	if err != nil {
		return nil, fmt.Errorf("invalid base URL: %w", err)
	}

	return &OpenAIProvider{
		baseURL: u,
	}, nil
}

// Name returns the provider name
func (p *OpenAIProvider) Name() string {
	return "openai"
}

// BaseURL returns the provider's base URL
func (p *OpenAIProvider) BaseURL() *url.URL {
	return p.baseURL
}

// RewriteRequest rewrites the incoming request to the OpenAI format
// Input:  /v1/openai/chat/completions
// Output: /v1/chat/completions
func (p *OpenAIProvider) RewriteRequest(r *http.Request) (*url.URL, error) {
	// Strip /v1/openai prefix
	path := strings.TrimPrefix(r.URL.Path, "/v1/openai")
	if path == r.URL.Path {
		// No prefix found, invalid request
		return nil, fmt.Errorf("invalid path: expected /v1/openai prefix")
	}

	// Construct target URL
	target := &url.URL{
		Scheme:   p.baseURL.Scheme,
		Host:     p.baseURL.Host,
		Path:     "/v1" + path,
		RawQuery: r.URL.RawQuery,
	}

	return target, nil
}

// ShouldStream checks if the request is a streaming request
func (p *OpenAIProvider) ShouldStream(r *http.Request) bool {
	// Only POST requests can be streaming
	if r.Method != http.MethodPost {
		return false
	}

	// Parse request body to check for "stream": true
	body, err := io.ReadAll(r.Body)
	if err != nil {
		return false
	}

	// Restore body for later reads
	r.Body = io.NopCloser(strings.NewReader(string(body)))

	var req map[string]interface{}
	if err := json.Unmarshal(body, &req); err != nil {
		return false
	}

	stream, ok := req["stream"].(bool)
	return ok && stream
}

// NormalizeModelName normalizes OpenAI model names
func (p *OpenAIProvider) NormalizeModelName(model string) string {
	// Map of exact model names to normalized names
	normalizations := map[string]string{
		"gpt-4o-2024-11-20":        "gpt-4o",
		"gpt-4o-mini-2024-07-18":   "gpt-4o-mini",
		"gpt-4-turbo-2024-04-09":   "gpt-4-turbo",
		"gpt-4-turbo-preview":      "gpt-4-turbo",
		"gpt-4-0613":               "gpt-4",
		"gpt-3.5-turbo-0125":       "gpt-3.5-turbo",
		"gpt-3.5-turbo-1106":       "gpt-3.5-turbo",
		"o1-preview":               "o1",
		"text-embedding-ada-002":   "text-embedding-ada-002",
		"text-embedding-3-small":   "text-embedding-3-small",
		"text-embedding-3-large":   "text-embedding-3-large",
	}

	// Check for exact match
	if normalized, ok := normalizations[model]; ok {
		return normalized
	}

	// If no exact match, return as-is
	// (pricing engine will use default pricing)
	return model
}
