package proxy

import (
	"encoding/json"
	"net/url"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/preto-ai/preto-proxy/internal/config"
)

func newTestGeminiProvider(t *testing.T) *GeminiProvider {
	t.Helper()
	p, err := NewGeminiProvider("https://generativelanguage.googleapis.com", config.GeminiConfig{
		MaxIdleConns:    10,
		MaxConnsPerHost: 5,
	})
	require.NoError(t, err)
	return p
}

func newTestGeminiOpenAIProvider(t *testing.T) *GeminiOpenAIProvider {
	t.Helper()
	p, err := NewGeminiOpenAIProvider("https://generativelanguage.googleapis.com", config.GeminiConfig{
		MaxIdleConns:    10,
		MaxConnsPerHost: 5,
	})
	require.NoError(t, err)
	return p
}

// TestGemini_Name verifies the provider name used in URL routing.
func TestGemini_Name(t *testing.T) {
	p := newTestGeminiProvider(t)
	assert.Equal(t, "gemini", p.Name())
}

// TestGemini_Auth verifies x-goog-api-key auth (no Bearer prefix).
func TestGemini_Auth(t *testing.T) {
	p := newTestGeminiProvider(t)
	assert.Equal(t, "x-goog-api-key", p.AuthHeaderName())
	assert.Equal(t, "x-goog-api-key", p.CustomerAuthHeaderName())
	assert.Equal(t, "AIzaSy-test-key", p.FormatAuthHeader("AIzaSy-test-key"))
}

// TestGemini_RewritePath verifies URL path rewriting from proxy format to upstream.
func TestGemini_RewritePath(t *testing.T) {
	p := newTestGeminiProvider(t)

	tests := []struct {
		name     string
		input    string
		expected string
	}{
		{
			name:     "generateContent",
			input:    "/v1/gemini/models/gemini-2.5-flash:generateContent",
			expected: "/v1beta/models/gemini-2.5-flash:generateContent",
		},
		{
			// alt=sse is no longer added by RewritePath — it's injected via ModifyUpstreamQuery
			name:     "streamGenerateContent returns clean path (no ?alt=sse)",
			input:    "/v1/gemini/models/gemini-2.5-flash:streamGenerateContent",
			expected: "/v1beta/models/gemini-2.5-flash:streamGenerateContent",
		},
		{
			name:     "countTokens",
			input:    "/v1/gemini/models/gemini-2.5-pro:countTokens",
			expected: "/v1beta/models/gemini-2.5-pro:countTokens",
		},
		{
			name:     "batches endpoint",
			input:    "/v1/gemini/batches",
			expected: "/v1beta/batches",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.expected, p.RewritePath(tt.input))
		})
	}
}

// TestGemini_PathStreamDetector verifies streaming is detected from URL path.
func TestGemini_PathStreamDetector(t *testing.T) {
	p := newTestGeminiProvider(t)

	// Verify the interface is satisfied
	var _ PathStreamDetector = p

	assert.True(t, p.IsStreamingPath("/v1/gemini/models/gemini-2.5-flash:streamGenerateContent"))
	assert.False(t, p.IsStreamingPath("/v1/gemini/models/gemini-2.5-flash:generateContent"))
	assert.False(t, p.IsStreamingPath("/v1/gemini/batches"))
}

// TestGemini_ShouldStream verifies body-based streaming always returns false.
func TestGemini_ShouldStream(t *testing.T) {
	p := newTestGeminiProvider(t)
	// Gemini streaming is path-based, not body-based
	assert.False(t, p.ShouldStream(nil))
	assert.False(t, p.ShouldStream([]byte(`{"stream": true}`)))
}

// TestGemini_ExtractUsage parses a non-streaming Gemini response correctly.
func TestGemini_ExtractUsage(t *testing.T) {
	p := newTestGeminiProvider(t)

	body, _ := json.Marshal(map[string]interface{}{
		"candidates": []map[string]interface{}{
			{"content": map[string]interface{}{"parts": []map[string]interface{}{{"text": "Hello"}}}},
		},
		"usageMetadata": map[string]interface{}{
			"promptTokenCount":     150,
			"candidatesTokenCount": 30,
			"totalTokenCount":      180,
			"thoughtsTokenCount":   8,
		},
		"modelVersion": "gemini-2.5-flash",
	})

	usage := p.ExtractUsage(200, body)

	assert.Equal(t, uint32(150), usage.InputTokens)
	assert.Equal(t, uint32(30), usage.OutputTokens)
	assert.Equal(t, uint32(180), usage.TotalTokens)
	assert.Equal(t, uint32(8), usage.ThinkingTokens)
	assert.Equal(t, "gemini-2.5-flash", usage.Model)
}

// TestGemini_ExtractUsage_ErrorResponse returns empty usage on non-2xx status.
func TestGemini_ExtractUsage_ErrorResponse(t *testing.T) {
	p := newTestGeminiProvider(t)

	body := []byte(`{"error": {"code": 400, "status": "INVALID_ARGUMENT"}}`)
	usage := p.ExtractUsage(400, body)

	assert.Equal(t, uint32(0), usage.InputTokens)
	assert.Equal(t, uint32(0), usage.OutputTokens)
	assert.Equal(t, uint32(0), usage.ThinkingTokens)
}

// TestGemini_ProcessStreamChunk parses SSE chunks including the final usage chunk.
func TestGemini_ProcessStreamChunk(t *testing.T) {
	p := newTestGeminiProvider(t)
	acc := p.NewStreamAccumulator()

	// Intermediate chunk — no usage
	intermediate, _ := json.Marshal(map[string]interface{}{
		"candidates": []map[string]interface{}{
			{"content": map[string]interface{}{"parts": []map[string]interface{}{{"text": "Hello"}}}},
		},
	})
	p.ProcessStreamChunk([]byte("data: "+string(intermediate)), acc)
	assert.Equal(t, uint32(0), acc.InputTokens)

	// Final chunk — includes usageMetadata
	final, _ := json.Marshal(map[string]interface{}{
		"candidates": []map[string]interface{}{
			{"content": map[string]interface{}{"parts": []map[string]interface{}{{"text": " world"}}}},
		},
		"usageMetadata": map[string]interface{}{
			"promptTokenCount":     100,
			"candidatesTokenCount": 20,
			"totalTokenCount":      120,
			"thoughtsTokenCount":   3,
		},
		"modelVersion": "gemini-2.5-flash",
	})
	p.ProcessStreamChunk([]byte("data: "+string(final)), acc)

	assert.Equal(t, uint32(100), acc.InputTokens)
	assert.Equal(t, uint32(20), acc.OutputTokens)
	assert.Equal(t, uint32(3), acc.ThinkingTokens)
	assert.Equal(t, "gemini-2.5-flash", acc.Model)
}

// TestGemini_IsStreamComplete always returns false (no [DONE] sentinel).
func TestGemini_IsStreamComplete(t *testing.T) {
	p := newTestGeminiProvider(t)
	assert.False(t, p.IsStreamComplete(nil))
	assert.False(t, p.IsStreamComplete([]byte("data: [DONE]")))
}

// TestGemini_ExtractGeminiModelFromPath extracts model name from the proxy path.
func TestGemini_ExtractGeminiModelFromPath(t *testing.T) {
	tests := []struct {
		path     string
		expected string
	}{
		{"/v1/gemini/models/gemini-2.5-flash:generateContent", "gemini-2.5-flash"},
		{"/v1/gemini/models/gemini-2.5-pro:streamGenerateContent", "gemini-2.5-pro"},
		{"/v1/gemini/models/gemini-2.5-flash-lite:countTokens", "gemini-2.5-flash-lite"},
		{"/v1/gemini/batches", ""},
		{"", ""},
	}

	for _, tt := range tests {
		t.Run(tt.path, func(t *testing.T) {
			assert.Equal(t, tt.expected, ExtractGeminiModelFromPath(tt.path))
		})
	}
}

// TestGemini_ExtractPromptContent parses the Gemini native contents format.
func TestGemini_ExtractPromptContent(t *testing.T) {
	p := newTestGeminiProvider(t)

	body, _ := json.Marshal(map[string]interface{}{
		"contents": []map[string]interface{}{
			{
				"role":  "user",
				"parts": []map[string]interface{}{{"text": "Hello Gemini!"}},
			},
		},
	})

	content := p.ExtractPromptContent(body)
	assert.NotEmpty(t, content)
	assert.Contains(t, content, "Hello Gemini!")
}

// TestGemini_ExtractCompletionContent parses the first candidate's text.
func TestGemini_ExtractCompletionContent(t *testing.T) {
	p := newTestGeminiProvider(t)

	body, _ := json.Marshal(map[string]interface{}{
		"candidates": []map[string]interface{}{
			{
				"content": map[string]interface{}{
					"parts": []map[string]interface{}{{"text": "Mock Gemini response"}},
					"role":  "model",
				},
			},
		},
	})

	content := p.ExtractCompletionContent(body)
	assert.Equal(t, "Mock Gemini response", content)
}

// TestGeminiOpenAI_Name verifies the OpenAI-compat provider name.
func TestGeminiOpenAI_Name(t *testing.T) {
	p := newTestGeminiOpenAIProvider(t)
	assert.Equal(t, "gemini-openai", p.Name())
}

// TestGemini_StoredKeyProviderName verifies keys are looked up under "google".
func TestGemini_StoredKeyProviderName(t *testing.T) {
	p := newTestGeminiProvider(t)
	var _ StoredKeyProvider = p // compile-time interface check
	assert.Equal(t, "google", p.StoredKeyProviderName())
}

// TestGeminiOpenAI_StoredKeyProviderName verifies the OpenAI-compat variant also uses "google".
func TestGeminiOpenAI_StoredKeyProviderName(t *testing.T) {
	p := newTestGeminiOpenAIProvider(t)
	var _ StoredKeyProvider = p // compile-time interface check
	assert.Equal(t, "google", p.StoredKeyProviderName())
}

// TestGemini_ModifyUpstreamQuery verifies alt=sse is injected for streaming paths.
func TestGemini_ModifyUpstreamQuery(t *testing.T) {
	p := newTestGeminiProvider(t)
	var _ UpstreamQueryModifier = p // compile-time interface check

	// Streaming path: must add alt=sse
	q := p.ModifyUpstreamQuery("/v1beta/models/gemini-2.5-flash:streamGenerateContent", url.Values{})
	assert.Equal(t, "sse", q.Get("alt"))

	// Non-streaming path: must not add alt
	q2 := p.ModifyUpstreamQuery("/v1beta/models/gemini-2.5-flash:generateContent", url.Values{})
	assert.Empty(t, q2.Get("alt"))

	// Preserves existing query params alongside alt=sse
	existing := url.Values{"key": []string{"val"}}
	q3 := p.ModifyUpstreamQuery("/v1beta/models/gemini-2.5-flash:streamGenerateContent", existing)
	assert.Equal(t, "sse", q3.Get("alt"))
	assert.Equal(t, "val", q3.Get("key"))

	// Handles nil query (creates new Values)
	q4 := p.ModifyUpstreamQuery("/v1beta/models/gemini-2.5-flash:streamGenerateContent", nil)
	assert.Equal(t, "sse", q4.Get("alt"))
}

// TestGemini_IsUtilityPath verifies countTokens and model listing are utility paths.
func TestGemini_IsUtilityPath(t *testing.T) {
	p := newTestGeminiProvider(t)
	var _ UtilityEndpoint = p // compile-time interface check

	assert.True(t, p.IsUtilityPath("/v1/gemini/models/gemini-2.5-flash:countTokens"))
	assert.True(t, p.IsUtilityPath("/v1/gemini/models"))
	assert.False(t, p.IsUtilityPath("/v1/gemini/models/gemini-2.5-flash:generateContent"))
	assert.False(t, p.IsUtilityPath("/v1/gemini/models/gemini-2.5-flash:streamGenerateContent"))
	assert.False(t, p.IsUtilityPath("/v1/gemini/batches"))
}

// TestGeminiOpenAI_RewritePath rewrites from /v1/gemini-openai to /v1beta/openai.
func TestGeminiOpenAI_RewritePath(t *testing.T) {
	p := newTestGeminiOpenAIProvider(t)

	tests := []struct {
		input    string
		expected string
	}{
		{"/v1/gemini-openai/chat/completions", "/v1beta/openai/chat/completions"},
		{"/v1/gemini-openai/models", "/v1beta/openai/models"},
		{"/v1/gemini-openai/embeddings", "/v1beta/openai/embeddings"},
	}

	for _, tt := range tests {
		t.Run(tt.input, func(t *testing.T) {
			assert.Equal(t, tt.expected, p.RewritePath(tt.input))
		})
	}
}
