package proxy

import (
	"testing"
)

func TestOpenAIProvider_RewritePath(t *testing.T) {
	provider, err := newTestOpenAIProvider()
	if err != nil {
		t.Fatalf("failed to create provider: %v", err)
	}

	tests := []struct {
		name         string
		inputPath    string
		expectedPath string
	}{
		{
			name:         "rewrites chat completions",
			inputPath:    "/v1/openai/chat/completions",
			expectedPath: "/chat/completions",
		},
		{
			name:         "rewrites embeddings",
			inputPath:    "/v1/openai/embeddings",
			expectedPath: "/embeddings",
		},
		{
			name:         "rewrites models endpoint",
			inputPath:    "/v1/openai/models",
			expectedPath: "/models",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := provider.RewritePath(tt.inputPath)

			if got != tt.expectedPath {
				t.Errorf("expected path %s, got %s", tt.expectedPath, got)
			}
		})
	}
}

func TestOpenAIProvider_NormalizeModelName(t *testing.T) {
	provider, _ := newTestOpenAIProvider()

	tests := []struct {
		input    string
		expected string
	}{
		{"gpt-4o-2024-11-20", "gpt-4o"},
		{"gpt-4o-mini-2024-07-18", "gpt-4o-mini"},
		{"gpt-4-turbo-2024-04-09", "gpt-4-turbo"},
		{"gpt-4-turbo-preview", "gpt-4-turbo"},
		{"gpt-4", "gpt-4"},
		{"gpt-3.5-turbo-0125", "gpt-3.5-turbo"},
		{"unknown-model", "unknown-model"},
	}

	for _, tt := range tests {
		t.Run(tt.input, func(t *testing.T) {
			got := provider.NormalizeModelName(tt.input)
			if got != tt.expected {
				t.Errorf("NormalizeModelName(%s) = %s, want %s", tt.input, got, tt.expected)
			}
		})
	}
}

func TestOpenAIProvider_Name(t *testing.T) {
	provider, _ := newTestOpenAIProvider()

	if got := provider.Name(); got != "openai" {
		t.Errorf("expected provider name 'openai', got '%s'", got)
	}
}

func TestOpenAIProvider_AuthHeaderName(t *testing.T) {
	provider, _ := newTestOpenAIProvider()

	if got := provider.AuthHeaderName(); got != "Authorization" {
		t.Errorf("expected auth header 'Authorization', got '%s'", got)
	}
}

func TestOpenAIProvider_FormatAuthHeader(t *testing.T) {
	provider, _ := newTestOpenAIProvider()

	tests := []struct {
		name     string
		apiKey   string
		expected string
	}{
		{
			name:     "formats with Bearer prefix",
			apiKey:   "sk-123456",
			expected: "Bearer sk-123456",
		},
		{
			name:     "adds Bearer to any key",
			apiKey:   "test-key",
			expected: "Bearer test-key",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := provider.FormatAuthHeader(tt.apiKey)
			if got != tt.expected {
				t.Errorf("FormatAuthHeader(%s) = %s, want %s", tt.apiKey, got, tt.expected)
			}
		})
	}
}

func TestOpenAIProvider_CustomerAuthHeaderName(t *testing.T) {
	provider, _ := newTestOpenAIProvider()

	if got := provider.CustomerAuthHeaderName(); got != "Authorization" {
		t.Errorf("expected customer auth header 'Authorization', got '%s'", got)
	}
}
