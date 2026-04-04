package proxy

import "github.com/preto-ai/preto-proxy/internal/logging"

// providerAdapter adapts proxy.Provider to logging.Provider interface
// This is needed because the TokenUsage types are defined in different packages
type providerAdapter struct {
	provider Provider
}

func (a *providerAdapter) Name() string {
	return a.provider.Name()
}

func (a *providerAdapter) ExtractRequestModel(body []byte) string {
	return a.provider.ExtractRequestModel(body)
}

func (a *providerAdapter) ExtractUsage(statusCode int, body []byte) logging.TokenUsage {
	usage := a.provider.ExtractUsage(statusCode, body)
	return logging.TokenUsage{
		InputTokens:    usage.InputTokens,
		OutputTokens:   usage.OutputTokens,
		TotalTokens:    usage.TotalTokens,
		ThinkingTokens: usage.ThinkingTokens,
		Model:          usage.Model,
	}
}

func (a *providerAdapter) ExtractErrorCode(statusCode int, body []byte) string {
	return a.provider.ExtractErrorCode(statusCode, body)
}

func (a *providerAdapter) ExtractPromptContent(body []byte) string {
	return a.provider.ExtractPromptContent(body)
}

func (a *providerAdapter) ExtractCompletionContent(body []byte) string {
	return a.provider.ExtractCompletionContent(body)
}
