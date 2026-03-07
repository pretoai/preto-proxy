package proxy

import (
	"strings"

	"go.uber.org/zap"
)

// ProviderMismatchDetector detects when customers use the wrong provider endpoint for a model
type ProviderMismatchDetector struct {
	logger *zap.Logger
}

// NewProviderMismatchDetector creates a new provider mismatch detector
func NewProviderMismatchDetector(logger *zap.Logger) *ProviderMismatchDetector {
	return &ProviderMismatchDetector{
		logger: logger,
	}
}

// DetectMismatch checks if the model name suggests it belongs to a different provider
// Returns (suspected_provider, is_mismatch)
func (d *ProviderMismatchDetector) DetectMismatch(urlProvider, modelName string) (string, bool) {
	suspectedProvider := d.detectProviderFromModel(modelName)

	// If we can't determine the provider from the model, assume no mismatch
	if suspectedProvider == "" {
		return "", false
	}

	// Check if suspected provider matches the URL provider
	isMismatch := suspectedProvider != urlProvider

	if isMismatch {
		d.logger.Warn("provider mismatch detected",
			zap.String("url_provider", urlProvider),
			zap.String("suspected_provider", suspectedProvider),
			zap.String("model", modelName),
		)
	}

	return suspectedProvider, isMismatch
}

// detectProviderFromModel infers the provider from model name patterns
func (d *ProviderMismatchDetector) detectProviderFromModel(modelName string) string {
	modelLower := strings.ToLower(modelName)

	// OpenAI model patterns
	if strings.HasPrefix(modelLower, "gpt-") ||
		strings.HasPrefix(modelLower, "o1-") ||
		strings.HasPrefix(modelLower, "o3-") ||
		strings.Contains(modelLower, "davinci") ||
		strings.Contains(modelLower, "curie") ||
		strings.Contains(modelLower, "babbage") ||
		strings.Contains(modelLower, "ada") ||
		modelLower == "text-embedding-ada-002" ||
		modelLower == "text-embedding-3-small" ||
		modelLower == "text-embedding-3-large" {
		return "openai"
	}

	// Anthropic model patterns
	if strings.HasPrefix(modelLower, "claude-") {
		return "anthropic"
	}

	// Google model patterns (for future use)
	if strings.HasPrefix(modelLower, "gemini-") {
		return "google"
	}

	// Cohere model patterns (for future use)
	if strings.HasPrefix(modelLower, "command-") ||
		strings.HasPrefix(modelLower, "embed-") {
		return "cohere"
	}

	// Cannot determine provider
	return ""
}
