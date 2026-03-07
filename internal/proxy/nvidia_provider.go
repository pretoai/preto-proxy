package proxy

import (
	"fmt"
	"strings"

	"github.com/preto-ai/preto-proxy/internal/config"
)

// NvidiaProvider implements the Provider interface for NVIDIA NIM.
//
// NVIDIA NIM exposes an OpenAI-compatible API at
// https://integrate.api.nvidia.com/v1, so all request/response parsing,
// auth header formatting, and streaming handling are identical to OpenAI.
// We embed *OpenAIProvider and only override Name() and RewritePath().
type NvidiaProvider struct {
	*OpenAIProvider
}

// NewNvidiaProvider creates a new NVIDIA NIM provider.
func NewNvidiaProvider(baseURL string, cfg config.NvidiaConfig) (*NvidiaProvider, error) {
	// Reuse OpenAI connection config — same HTTP semantics.
	openaiCfg := config.OpenAIConfig{
		BaseURL:         baseURL,
		Timeout:         cfg.Timeout,
		MaxIdleConns:    cfg.MaxIdleConns,
		MaxConnsPerHost: cfg.MaxConnsPerHost,
		IdleConnTimeout: cfg.IdleConnTimeout,
	}

	base, err := NewOpenAIProvider(baseURL, openaiCfg)
	if err != nil {
		return nil, fmt.Errorf("nvidia provider: %w", err)
	}

	return &NvidiaProvider{OpenAIProvider: base}, nil
}

// Name returns the provider name used in routing (/v1/nvidia/...).
func (p *NvidiaProvider) Name() string {
	return "nvidia"
}

// RewritePath rewrites the proxy path for NVIDIA NIM upstream.
// Replaces /v1/nvidia prefix with /v1 since NVIDIA's API lives at
// https://integrate.api.nvidia.com/v1/... (not /v1/nvidia/...).
// Input:  "/v1/nvidia/chat/completions"
// Output: "/v1/chat/completions"
func (p *NvidiaProvider) RewritePath(proxyPath string) string {
	return strings.Replace(proxyPath, "/v1/nvidia", "/v1", 1)
}
