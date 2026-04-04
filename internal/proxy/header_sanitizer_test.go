package proxy

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/preto-ai/preto-proxy/internal/models"
)

func TestHeaderSanitizer_SanitizeAndInject_PassThrough(t *testing.T) {
	openaiProvider, _ := newTestOpenAIProvider()
	sanitizer := NewHeaderSanitizer(openaiProvider)

	tests := []struct {
		name                 string
		inputHeaders         http.Header
		expectedAuthMode     string
		expectedAuthHeader   string
		expectedAuthValue    string
		shouldStripHeaders   []string
		shouldPreserveHeaders []string
	}{
		{
			name: "pass-through mode with Authorization header",
			inputHeaders: http.Header{
				"Authorization":      []string{"Bearer sk-customer-key"},
				"Content-Type":       []string{"application/json"},
				"X-Preto-Key":        []string{"pk_test_123"},
				"X-Preto-Request-Id": []string{"req_123"},
			},
			expectedAuthMode:   "pass-through",
			expectedAuthHeader: "Authorization",
			expectedAuthValue:  "Bearer sk-customer-key",
			shouldStripHeaders: []string{"X-Preto-Key", "X-Preto-Request-Id"},
			shouldPreserveHeaders: []string{"Authorization", "Content-Type"},
		},
		{
			name: "pass-through mode strips x-api-key for OpenAI",
			inputHeaders: http.Header{
				"Authorization":      []string{"Bearer sk-customer-key"},
				"x-api-key":          []string{"should-be-stripped"},
				"Content-Type":       []string{"application/json"},
			},
			expectedAuthMode:   "pass-through",
			expectedAuthHeader: "Authorization",
			expectedAuthValue:  "Bearer sk-customer-key",
			shouldStripHeaders: []string{"x-api-key"},
			shouldPreserveHeaders: []string{"Authorization", "Content-Type"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			req := httptest.NewRequest("POST", "/v1/chat/completions", nil)
			req.Header = tt.inputHeaders

			workspaceCtx := &models.WorkspaceContext{
				ProviderKey:    "sk-stored-key",
				HasProviderKey: true,
			}

			authMode, err := sanitizer.SanitizeAndInject(req, workspaceCtx)
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}

			if authMode != tt.expectedAuthMode {
				t.Errorf("expected auth mode '%s', got '%s'", tt.expectedAuthMode, authMode)
			}

			// Verify expected header exists and has correct value
			if got := req.Header.Get(tt.expectedAuthHeader); got != tt.expectedAuthValue {
				t.Errorf("expected %s=%s, got %s", tt.expectedAuthHeader, tt.expectedAuthValue, got)
			}

			// Verify headers were stripped
			for _, header := range tt.shouldStripHeaders {
				if req.Header.Get(header) != "" {
					t.Errorf("expected %s to be stripped, but it exists", header)
				}
			}

			// Verify headers were preserved
			for _, header := range tt.shouldPreserveHeaders {
				if req.Header.Get(header) == "" {
					t.Errorf("expected %s to be preserved, but it was stripped", header)
				}
			}
		})
	}
}

func TestHeaderSanitizer_SanitizeAndInject_StoredKey(t *testing.T) {
	openaiProvider, _ := newTestOpenAIProvider()
	sanitizer := NewHeaderSanitizer(openaiProvider)

	tests := []struct {
		name                 string
		inputHeaders         http.Header
		storedKey            string
		expectedAuthMode     string
		expectedAuthHeader   string
		expectedAuthValue    string
		shouldStripHeaders   []string
		shouldPreserveHeaders []string
	}{
		{
			name: "stored-key mode strips all auth headers",
			inputHeaders: http.Header{
				"Content-Type":       []string{"application/json"},
				"X-Preto-Key":        []string{"pk_test_123"},
				"X-Preto-Request-Id": []string{"req_123"},
			},
			storedKey:          "sk-stored-openai-key",
			expectedAuthMode:   "stored-key",
			expectedAuthHeader: "Authorization",
			expectedAuthValue:  "Bearer sk-stored-openai-key",
			shouldStripHeaders: []string{"X-Preto-Key", "X-Preto-Request-Id"},
			shouldPreserveHeaders: []string{"Content-Type", "Authorization"},
		},
		{
			name: "stored-key mode when no customer auth provided",
			inputHeaders: http.Header{
				"Content-Type":  []string{"application/json"},
				"X-Preto-Key":   []string{"pk_test_123"},
			},
			storedKey:          "sk-stored-openai-key",
			expectedAuthMode:   "stored-key",
			expectedAuthHeader: "Authorization",
			expectedAuthValue:  "Bearer sk-stored-openai-key",
			shouldStripHeaders: []string{"X-Preto-Key"},
			shouldPreserveHeaders: []string{"Authorization", "Content-Type"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			req := httptest.NewRequest("POST", "/v1/chat/completions", nil)
			req.Header = tt.inputHeaders

			workspaceCtx := &models.WorkspaceContext{
				ProviderKey:    tt.storedKey,
				HasProviderKey: true,
			}

			authMode, err := sanitizer.SanitizeAndInject(req, workspaceCtx)
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}

			if authMode != tt.expectedAuthMode {
				t.Errorf("expected auth mode '%s', got '%s'", tt.expectedAuthMode, authMode)
			}

			// Verify stored key was injected correctly
			if got := req.Header.Get(tt.expectedAuthHeader); got != tt.expectedAuthValue {
				t.Errorf("expected %s=%s, got %s", tt.expectedAuthHeader, tt.expectedAuthValue, got)
			}

			// Verify headers were stripped
			for _, header := range tt.shouldStripHeaders {
				if req.Header.Get(header) != "" {
					t.Errorf("expected %s to be stripped, but it exists", header)
				}
			}

			// Verify headers were preserved
			for _, header := range tt.shouldPreserveHeaders {
				if req.Header.Get(header) == "" {
					t.Errorf("expected %s to be preserved, but it was stripped", header)
				}
			}
		})
	}
}

func TestHeaderSanitizer_AnthropicProvider(t *testing.T) {
	anthropicProvider, _ := newTestAnthropicProvider()
	sanitizer := NewHeaderSanitizer(anthropicProvider)

	tests := []struct {
		name                 string
		inputHeaders         http.Header
		storedKey            string
		expectedAuthMode     string
		expectedAuthHeader   string
		expectedAuthValue    string
		shouldStripHeaders   []string
	}{
		{
			name: "pass-through mode with x-api-key",
			inputHeaders: http.Header{
				"X-Api-Key":    []string{"sk-ant-customer-key"},
				"Content-Type": []string{"application/json"},
				"X-Preto-Key":  []string{"pk_test_123"},
			},
			expectedAuthMode:   "pass-through",
			expectedAuthHeader: "X-Api-Key",
			expectedAuthValue:  "sk-ant-customer-key",
			shouldStripHeaders: []string{"X-Preto-Key", "Authorization"},
		},
		{
			name: "stored-key mode with Anthropic",
			inputHeaders: http.Header{
				"Content-Type":  []string{"application/json"},
				"X-Preto-Key":   []string{"pk_test_123"},
			},
			storedKey:          "sk-ant-stored-key",
			expectedAuthMode:   "stored-key",
			expectedAuthHeader: "x-api-key",
			expectedAuthValue:  "sk-ant-stored-key",
			shouldStripHeaders: []string{"X-Preto-Key"},
		},
		{
			name: "stored-key mode when customer provides wrong provider key",
			inputHeaders: http.Header{
				"Authorization": []string{"Bearer openai-key"},
				"Content-Type":  []string{"application/json"},
			},
			storedKey:          "sk-ant-stored-key",
			expectedAuthMode:   "stored-key",
			expectedAuthHeader: "x-api-key",
			expectedAuthValue:  "sk-ant-stored-key",
			shouldStripHeaders: []string{},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			req := httptest.NewRequest("POST", "/v1/messages", nil)
			req.Header = tt.inputHeaders

			workspaceCtx := &models.WorkspaceContext{
				ProviderKey:    tt.storedKey,
				HasProviderKey: tt.storedKey != "",
			}

			authMode, err := sanitizer.SanitizeAndInject(req, workspaceCtx)
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}

			if authMode != tt.expectedAuthMode {
				t.Errorf("expected auth mode '%s', got '%s'", tt.expectedAuthMode, authMode)
			}

			// Verify expected header exists
			if got := req.Header.Get(tt.expectedAuthHeader); got != tt.expectedAuthValue {
				t.Errorf("expected %s=%s, got %s", tt.expectedAuthHeader, tt.expectedAuthValue, got)
			}

			// Verify headers were stripped
			for _, header := range tt.shouldStripHeaders {
				if req.Header.Get(header) != "" {
					t.Errorf("expected %s to be stripped, but it exists", header)
				}
			}
		})
	}
}

func TestHeaderSanitizer_RequiredHeaders(t *testing.T) {
	anthropicProvider, _ := newTestAnthropicProvider()
	sanitizer := NewHeaderSanitizer(anthropicProvider)

	req := httptest.NewRequest("POST", "/v1/messages", nil)
	req.Header.Set("Content-Type", "application/json")

	workspaceCtx := &models.WorkspaceContext{
		ProviderKey:    "sk-ant-test",
		HasProviderKey: true,
	}

	_, err := sanitizer.SanitizeAndInject(req, workspaceCtx)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	// Verify Anthropic required header was injected
	if got := req.Header.Get("anthropic-version"); got == "" {
		t.Error("expected anthropic-version header to be injected")
	}
}

func TestHeaderSanitizer_PreservesCustomHeaders(t *testing.T) {
	openaiProvider, _ := newTestOpenAIProvider()
	sanitizer := NewHeaderSanitizer(openaiProvider)

	req := httptest.NewRequest("POST", "/v1/chat/completions", nil)
	req.Header.Set("X-Custom-Header", "custom-value")
	req.Header.Set("User-Agent", "test/1.0")
	req.Header.Set("Content-Type", "application/json")

	workspaceCtx := &models.WorkspaceContext{
		ProviderKey:    "sk-stored-key",
		HasProviderKey: true,
	}

	_, err := sanitizer.SanitizeAndInject(req, workspaceCtx)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	// Verify custom headers were preserved
	if got := req.Header.Get("X-Custom-Header"); got != "custom-value" {
		t.Error("expected X-Custom-Header to be preserved")
	}
	if got := req.Header.Get("User-Agent"); got != "test/1.0" {
		t.Error("expected User-Agent to be preserved")
	}
}

func TestHeaderSanitizer_SecurityIsolation(t *testing.T) {
	// Critical security test: ensure OpenAI headers don't leak to Anthropic and vice versa

	t.Run("OpenAI key doesn't leak to Anthropic request", func(t *testing.T) {
		anthropicProvider, _ := newTestAnthropicProvider()
		sanitizer := NewHeaderSanitizer(anthropicProvider)

		req := httptest.NewRequest("POST", "/v1/messages", nil)
		req.Header.Set("Authorization", "Bearer sk-openai-customer-key")
		req.Header.Set("Content-Type", "application/json")

		workspaceCtx := &models.WorkspaceContext{
			ProviderKey:    "sk-ant-stored-key",
			HasProviderKey: true,
		}

		authMode, _ := sanitizer.SanitizeAndInject(req, workspaceCtx)

		// Should be stored-key mode (customer provided wrong header type)
		if authMode != "stored-key" {
			t.Errorf("expected stored-key mode, got %s", authMode)
		}

		// Authorization header should be stripped
		if req.Header.Get("Authorization") != "" {
			t.Error("Authorization header should have been stripped for Anthropic")
		}

		// x-api-key should be injected
		if req.Header.Get("x-api-key") != "sk-ant-stored-key" {
			t.Error("x-api-key should have been injected with stored key")
		}
	})

	t.Run("Anthropic key doesn't leak to OpenAI request", func(t *testing.T) {
		openaiProvider, _ := newTestOpenAIProvider()
		sanitizer := NewHeaderSanitizer(openaiProvider)

		req := httptest.NewRequest("POST", "/v1/chat/completions", nil)
		req.Header.Set("x-api-key", "sk-ant-customer-key")
		req.Header.Set("Content-Type", "application/json")

		workspaceCtx := &models.WorkspaceContext{
			ProviderKey:    "sk-openai-stored-key",
			HasProviderKey: true,
		}

		authMode, _ := sanitizer.SanitizeAndInject(req, workspaceCtx)

		// Should be stored-key mode (customer provided wrong provider's auth header)
		if authMode != "stored-key" {
			t.Errorf("expected stored-key mode, got %s", authMode)
		}

		// x-api-key should be stripped (not the right auth header for OpenAI)
		if req.Header.Get("x-api-key") != "" {
			t.Error("x-api-key should have been stripped for OpenAI")
		}

		// Authorization should be injected
		if req.Header.Get("Authorization") != "Bearer sk-openai-stored-key" {
			t.Error("Authorization header should have been injected with stored key")
		}
	})
}

// TestHeaderSanitizer_GeminiStoredKeyLookup verifies that the sanitizer finds the
// Gemini key stored under "google" rather than "gemini".
func TestHeaderSanitizer_GeminiStoredKeyLookup(t *testing.T) {
	p := newTestGeminiProvider(t)
	sanitizer := NewHeaderSanitizer(p)

	req := httptest.NewRequest("POST", "/v1/gemini/models/gemini-2.5-flash:generateContent", nil)
	req.Header.Set("Content-Type", "application/json")

	// Key stored under "google", NOT "gemini"
	workspaceCtx := &models.WorkspaceContext{
		HasProviderKey: true,
		ProviderKeys:   map[string]string{"google": "AIzaSy-real-google-key"},
	}

	authMode, err := sanitizer.SanitizeAndInject(req, workspaceCtx)
	require.NoError(t, err)
	assert.Equal(t, "stored-key", authMode)
	assert.Equal(t, "AIzaSy-real-google-key", req.Header.Get("X-Goog-Api-Key"))
}

// TestHeaderSanitizer_GeminiOpenAIStoredKeyLookup verifies the OpenAI-compat variant
// also finds the key stored under "google" and injects it as a Bearer token.
func TestHeaderSanitizer_GeminiOpenAIStoredKeyLookup(t *testing.T) {
	p := newTestGeminiOpenAIProvider(t)
	sanitizer := NewHeaderSanitizer(p)

	req := httptest.NewRequest("POST", "/v1/gemini-openai/chat/completions", nil)
	req.Header.Set("Content-Type", "application/json")

	workspaceCtx := &models.WorkspaceContext{
		HasProviderKey: true,
		ProviderKeys:   map[string]string{"google": "AIzaSy-real-google-key"},
	}

	authMode, err := sanitizer.SanitizeAndInject(req, workspaceCtx)
	require.NoError(t, err)
	assert.Equal(t, "stored-key", authMode)
	// GeminiOpenAI inherits OpenAI's Bearer auth
	assert.Equal(t, "Bearer AIzaSy-real-google-key", req.Header.Get("Authorization"))
}

// TestHeaderSanitizer_GeminiPassThroughStripsOtherAuth verifies that in pass-through
// mode, other auth headers (Authorization) are stripped when the customer sends x-goog-api-key.
func TestHeaderSanitizer_GeminiPassThroughStripsOtherAuth(t *testing.T) {
	p := newTestGeminiProvider(t)
	sanitizer := NewHeaderSanitizer(p)

	req := httptest.NewRequest("POST", "/v1/gemini/models/gemini-2.5-flash:generateContent", nil)
	req.Header.Set("X-Goog-Api-Key", "AIzaSy-customer-key")
	req.Header.Set("Authorization", "Bearer should-be-stripped")
	req.Header.Set("Content-Type", "application/json")

	workspaceCtx := &models.WorkspaceContext{HasProviderKey: false}

	authMode, err := sanitizer.SanitizeAndInject(req, workspaceCtx)
	require.NoError(t, err)
	assert.Equal(t, "pass-through", authMode)
	assert.Equal(t, "AIzaSy-customer-key", req.Header.Get("X-Goog-Api-Key"))
	assert.Empty(t, req.Header.Get("Authorization"))
}
