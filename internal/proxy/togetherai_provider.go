package proxy

import (
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// TogetherAIProvider implements the Provider interface for Together AI.
//
// Together AI exposes an OpenAI-compatible API at https://api.together.xyz/v1,
// so all request/response parsing, auth header formatting, and streaming
// handling are identical to OpenAI. We embed *OpenAIProvider and only
// override Name(), RewritePath(), and CustomerAuthHeaderName().
type TogetherAIProvider struct {
	*OpenAIProvider
	providerName   string
	togetherBaseURL *url.URL
}

// NewTogetherAIProvider creates a new Together AI provider.
func NewTogetherAIProvider(baseURLStr string) (*TogetherAIProvider, error) {
	if baseURLStr == "" {
		baseURLStr = "https://api.together.xyz"
	}

	u, err := url.Parse(baseURLStr)
	if err != nil {
		return nil, fmt.Errorf("invalid Together AI base URL: %w", err)
	}

	// Build an embedded OpenAIProvider since Together AI is OpenAI-compatible.
	transport := &http.Transport{
		MaxIdleConns:        100,
		MaxConnsPerHost:     20,
		IdleConnTimeout:     90 * time.Second,
		TLSHandshakeTimeout: 10 * time.Second,
		DisableKeepAlives:   false,
	}
	client := &http.Client{
		Transport: transport,
		Timeout:   120 * time.Second,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}

	return &TogetherAIProvider{
		OpenAIProvider: &OpenAIProvider{
			baseURL:    u,
			httpClient: client,
		},
		providerName:   "togetherai",
		togetherBaseURL: u,
	}, nil
}

// Name returns the provider name used in routing (/v1/togetherai/...).
func (p *TogetherAIProvider) Name() string { return p.providerName }

// BaseURL returns the Together AI base URL.
func (p *TogetherAIProvider) BaseURL() *url.URL { return p.togetherBaseURL }

// RewritePath rewrites the proxy path for Together AI.
// Input:  "/v1/togetherai/chat/completions"
// Output: "/v1/chat/completions"
func (p *TogetherAIProvider) RewritePath(proxyPath string) string {
	return strings.Replace(proxyPath, "/v1/togetherai", "/v1", 1)
}

// CustomerAuthHeaderName returns the header customers use to pass their Together AI API key.
func (p *TogetherAIProvider) CustomerAuthHeaderName() string { return "X-Together-Api-Key" }

// NormalizeModelName normalizes Together AI model names.
// Together AI uses vendor-prefixed names like "meta-llama/Llama-3.1-8B-Instruct".
func (p *TogetherAIProvider) NormalizeModelName(model string) string {
	return model
}
