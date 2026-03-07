package proxy

import (
	"testing"

	"github.com/preto-ai/preto-proxy/internal/config"
)

func TestRegistry_Register(t *testing.T) {
	registry := NewRegistry()

	// Create test providers
	openaiProvider, _ := newTestOpenAIProvider()
	anthropicProvider, _ := newTestAnthropicProvider()

	// Register providers
	registry.Register(openaiProvider)
	registry.Register(anthropicProvider)

	// Verify OpenAI provider
	provider, err := registry.Get("openai")
	if err != nil {
		t.Errorf("expected to find openai provider, got error: %v", err)
	}
	if provider.Name() != "openai" {
		t.Errorf("expected provider name 'openai', got '%s'", provider.Name())
	}

	// Verify Anthropic provider
	provider, err = registry.Get("anthropic")
	if err != nil {
		t.Errorf("expected to find anthropic provider, got error: %v", err)
	}
	if provider.Name() != "anthropic" {
		t.Errorf("expected provider name 'anthropic', got '%s'", provider.Name())
	}
}

func TestRegistry_Get_NotFound(t *testing.T) {
	registry := NewRegistry()

	_, err := registry.Get("nonexistent")
	if err == nil {
		t.Error("expected error for nonexistent provider, got nil")
	}
}

func TestRegistry_ResolveFromPath(t *testing.T) {
	registry := NewRegistry()

	// Register providers
	openaiProvider, _ := newTestOpenAIProvider()
	anthropicProvider, _ := newTestAnthropicProvider()
	registry.Register(openaiProvider)
	registry.Register(anthropicProvider)

	tests := []struct {
		name         string
		path         string
		expectedName string
		expectError  bool
	}{
		{
			name:         "resolves OpenAI from chat completions path",
			path:         "/v1/openai/chat/completions",
			expectedName: "openai",
			expectError:  false,
		},
		{
			name:         "resolves OpenAI from embeddings path",
			path:         "/v1/openai/embeddings",
			expectedName: "openai",
			expectError:  false,
		},
		{
			name:         "resolves Anthropic from messages path",
			path:         "/v1/anthropic/messages",
			expectedName: "anthropic",
			expectError:  false,
		},
		{
			name:         "resolves Anthropic from complete path",
			path:         "/v1/anthropic/complete",
			expectedName: "anthropic",
			expectError:  false,
		},
		{
			name:        "fails for invalid path format",
			path:        "/chat/completions",
			expectError: true,
		},
		{
			name:        "fails for unknown provider",
			path:        "/v1/unknown/endpoint",
			expectError: true,
		},
		{
			name:        "fails for path without provider",
			path:        "/v1/",
			expectError: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			provider, err := registry.ResolveFromPath(tt.path)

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

			if provider.Name() != tt.expectedName {
				t.Errorf("expected provider '%s', got '%s'", tt.expectedName, provider.Name())
			}
		})
	}
}

func TestRegistry_ListProviders(t *testing.T) {
	registry := NewRegistry()

	// Initially empty
	names := registry.ListProviders()
	if len(names) != 0 {
		t.Errorf("expected 0 providers, got %d", len(names))
	}

	// Register providers
	openaiProvider, _ := newTestOpenAIProvider()
	anthropicProvider, _ := newTestAnthropicProvider()
	registry.Register(openaiProvider)
	registry.Register(anthropicProvider)

	// Should have 2 providers
	names = registry.ListProviders()
	if len(names) != 2 {
		t.Errorf("expected 2 providers, got %d", len(names))
	}

	// Verify provider names
	providerNames := make(map[string]bool)
	for _, name := range names {
		providerNames[name] = true
	}

	if !providerNames["openai"] {
		t.Error("expected to find openai provider in list")
	}
	if !providerNames["anthropic"] {
		t.Error("expected to find anthropic provider in list")
	}
}

func TestRegistry_OverwriteProvider(t *testing.T) {
	registry := NewRegistry()

	// Register first provider
	provider1, _ := newTestOpenAIProvider()
	registry.Register(provider1)

	// Register another provider with same name (should overwrite)
	provider2, _ := newTestOpenAIProvider()
	registry.Register(provider2)

	// Should still have only 1 provider
	names := registry.ListProviders()
	if len(names) != 1 {
		t.Errorf("expected 1 provider after overwrite, got %d", len(names))
	}
}

// Helper function to create a test OpenAI provider
func newTestOpenAIProvider() (*OpenAIProvider, error) {
	cfg := config.OpenAIConfig{
		BaseURL:         "https://api.openai.com",
		MaxIdleConns:    10,
		MaxConnsPerHost: 10,
	}
	cfg.Timeout.Connect = 10000000000  // 10s
	cfg.Timeout.Read = 120000000000    // 120s
	cfg.Timeout.Stream = 300000000000  // 300s
	cfg.IdleConnTimeout = 90000000000  // 90s

	return NewOpenAIProvider("https://api.openai.com", cfg)
}
