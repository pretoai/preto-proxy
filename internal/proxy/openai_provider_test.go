package proxy

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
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
			expectedPath: "/v1/chat/completions",
		},
		{
			name:         "rewrites embeddings",
			inputPath:    "/v1/openai/embeddings",
			expectedPath: "/v1/embeddings",
		},
		{
			name:         "rewrites models endpoint",
			inputPath:    "/v1/openai/models",
			expectedPath: "/v1/models",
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

// UT-OAI-1: NeedsStreamBodyModification returns true for OpenAI
func TestOpenAIProvider_NeedsStreamBodyModification_True(t *testing.T) {
	provider, err := newTestOpenAIProvider()
	require.NoError(t, err)
	assert.True(t, provider.NeedsStreamBodyModification())
}

// UT-OAI-2: ModifyStreamRequestBody injects stream_options; other fields unchanged
func TestOpenAIProvider_ModifyStreamRequestBody_InjectsStreamOptions(t *testing.T) {
	provider, _ := newTestOpenAIProvider()

	input := `{"model":"gpt-4o","messages":[{"role":"user","content":"hi"}],"stream":true}`
	result, err := provider.ModifyStreamRequestBody([]byte(input))
	require.NoError(t, err)

	var out map[string]interface{}
	require.NoError(t, json.Unmarshal(result, &out))

	so, ok := out["stream_options"].(map[string]interface{})
	require.True(t, ok, "stream_options must be present")
	assert.Equal(t, true, so["include_usage"])
	assert.Equal(t, "gpt-4o", out["model"])

	msgs := out["messages"].([]interface{})
	assert.Len(t, msgs, 1)
	assert.NotContains(t, out, "X-Preto-Key")
}

// UT-OAI-3: Non-streaming body returned unchanged
func TestOpenAIProvider_ModifyStreamRequestBody_NonStream_Unmodified(t *testing.T) {
	provider, _ := newTestOpenAIProvider()

	input := `{"model":"gpt-4o","messages":[{"role":"user","content":"hi"}]}`
	result, err := provider.ModifyStreamRequestBody([]byte(input))
	require.NoError(t, err)

	var in, out map[string]interface{}
	require.NoError(t, json.Unmarshal([]byte(input), &in))
	require.NoError(t, json.Unmarshal(result, &out))
	assert.Equal(t, in, out)
}

// UT-OAI-4: Already-present stream_options — include_usage stays true; no duplication
func TestOpenAIProvider_ModifyStreamRequestBody_AlreadyHasStreamOptions(t *testing.T) {
	provider, _ := newTestOpenAIProvider()

	input := `{"model":"gpt-4o","stream":true,"stream_options":{"include_usage":true}}`
	result, err := provider.ModifyStreamRequestBody([]byte(input))
	require.NoError(t, err)

	var out map[string]interface{}
	require.NoError(t, json.Unmarshal(result, &out))

	so := out["stream_options"].(map[string]interface{})
	assert.Equal(t, true, so["include_usage"])
}

// UT-OAI-5: ExtractUsage from successful response
func TestOpenAIProvider_ExtractUsage_Success(t *testing.T) {
	provider, _ := newTestOpenAIProvider()

	body := `{"model":"gpt-4o","usage":{"prompt_tokens":50,"completion_tokens":10,"total_tokens":60}}`
	usage := provider.ExtractUsage(200, []byte(body))

	assert.Equal(t, uint32(50), usage.InputTokens)
	assert.Equal(t, uint32(10), usage.OutputTokens)
	assert.Equal(t, uint32(60), usage.TotalTokens)
	assert.Equal(t, "gpt-4o", usage.Model)
}

// UT-OAI-6: ExtractUsage from error response returns zero tokens
func TestOpenAIProvider_ExtractUsage_ErrorResponse(t *testing.T) {
	provider, _ := newTestOpenAIProvider()

	body := `{"error":{"type":"rate_limit_exceeded","message":"Too many requests"}}`
	usage := provider.ExtractUsage(429, []byte(body))

	assert.Equal(t, uint32(0), usage.InputTokens)
	assert.Equal(t, uint32(0), usage.OutputTokens)
	assert.Equal(t, uint32(0), usage.TotalTokens)
}

// UT-OAI-7: ExtractErrorCode returns the error type from response
func TestOpenAIProvider_ExtractErrorCode(t *testing.T) {
	provider, _ := newTestOpenAIProvider()

	body := `{"error":{"type":"rate_limit_exceeded","message":"Too many requests"}}`
	code := provider.ExtractErrorCode(429, []byte(body))

	assert.Equal(t, "rate_limit_exceeded", code)
}
