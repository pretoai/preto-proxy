package proxy

import (
	"fmt"
	"strings"

	"github.com/preto-ai/preto-proxy/internal/config"
)

// GeminiOpenAIProvider implements the Provider interface for Google Gemini's
// OpenAI-compatible endpoint (generativelanguage.googleapis.com/v1beta/openai/).
//
// URL mapping:
//
//	/v1/gemini-openai/chat/completions → /v1beta/openai/chat/completions
//	/v1/gemini-openai/embeddings       → /v1beta/openai/embeddings
//
// This endpoint uses OpenAI-format request/response bodies, so all parsing,
// streaming, and stream_options injection is inherited from OpenAIProvider.
// Authentication uses Bearer token (Authorization: Bearer {key}).
type GeminiOpenAIProvider struct {
	*OpenAIProvider
}

// NewGeminiOpenAIProvider creates a new Gemini OpenAI-compatible provider.
// It reuses OpenAI's HTTP semantics and response parsing.
func NewGeminiOpenAIProvider(baseURL string, cfg config.GeminiConfig) (*GeminiOpenAIProvider, error) {
	if baseURL == "" {
		baseURL = "https://generativelanguage.googleapis.com"
	}

	openaiCfg := config.OpenAIConfig{
		BaseURL:         baseURL,
		Timeout:         cfg.Timeout,
		MaxIdleConns:    cfg.MaxIdleConns,
		MaxConnsPerHost: cfg.MaxConnsPerHost,
		IdleConnTimeout: cfg.IdleConnTimeout,
	}

	base, err := NewOpenAIProvider(baseURL, openaiCfg)
	if err != nil {
		return nil, fmt.Errorf("gemini-openai provider: %w", err)
	}

	return &GeminiOpenAIProvider{OpenAIProvider: base}, nil
}

// Name returns the provider name used in routing (/v1/gemini-openai/...).
func (p *GeminiOpenAIProvider) Name() string { return "gemini-openai" }

// RewritePath rewrites the Preto proxy path to the upstream Gemini OpenAI-compat path.
// Input:  "/v1/gemini-openai/chat/completions"
// Output: "/v1beta/openai/chat/completions"
func (p *GeminiOpenAIProvider) RewritePath(proxyPath string) string {
	return strings.Replace(proxyPath, "/v1/gemini-openai", "/v1beta/openai", 1)
}

// StoredKeyProviderName implements StoredKeyProvider. All Google Gemini variants
// store their keys under "google" in the preto-api enum and web UI dropdown.
func (p *GeminiOpenAIProvider) StoredKeyProviderName() string { return "google" }

// ensure GeminiOpenAIProvider satisfies all implemented interfaces at compile time
var _ Provider          = (*GeminiOpenAIProvider)(nil)
var _ StoredKeyProvider = (*GeminiOpenAIProvider)(nil)
