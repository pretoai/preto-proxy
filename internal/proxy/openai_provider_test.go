package proxy

import (
	"net/http/httptest"
	"testing"
)

func TestOpenAIProvider_RewriteRequest(t *testing.T) {
	provider, err := NewOpenAIProvider("https://api.openai.com")
	if err != nil {
		t.Fatalf("failed to create provider: %v", err)
	}

	tests := []struct {
		name        string
		inputPath   string
		expectedPath string
		expectError bool
	}{
		{
			name:        "rewrites chat completions",
			inputPath:   "/v1/openai/chat/completions",
			expectedPath: "/v1/chat/completions",
			expectError: false,
		},
		{
			name:        "rewrites embeddings",
			inputPath:   "/v1/openai/embeddings",
			expectedPath: "/v1/embeddings",
			expectError: false,
		},
		{
			name:        "invalid path without prefix",
			inputPath:   "/v1/chat/completions",
			expectError: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			req := httptest.NewRequest("POST", tt.inputPath, nil)

			targetURL, err := provider.RewriteRequest(req)

			if tt.expectError {
				if err == nil {
					t.Error("expected error but got none")
				}
				return
			}

			if err != nil {
				t.Errorf("unexpected error: %v", err)
				return
			}

			if targetURL.Path != tt.expectedPath {
				t.Errorf("expected path %s, got %s", tt.expectedPath, targetURL.Path)
			}

			if targetURL.Host != "api.openai.com" {
				t.Errorf("expected host api.openai.com, got %s", targetURL.Host)
			}
		})
	}
}

func TestOpenAIProvider_NormalizeModelName(t *testing.T) {
	provider, _ := NewOpenAIProvider("https://api.openai.com")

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
	provider, _ := NewOpenAIProvider("https://api.openai.com")

	if got := provider.Name(); got != "openai" {
		t.Errorf("expected provider name 'openai', got '%s'", got)
	}
}
