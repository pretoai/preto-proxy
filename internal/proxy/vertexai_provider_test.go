package proxy

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func newTestVertexAIProvider(t *testing.T) *VertexAIProvider {
	t.Helper()
	p, err := NewVertexAIProvider("us-central1", "my-project")
	require.NoError(t, err)
	return p
}

// TestVertexAI_RegionalEndpoint verifies the correct regional URL is constructed.
func TestVertexAI_RegionalEndpoint(t *testing.T) {
	tests := []struct {
		name     string
		region   string
		expected string
	}{
		{
			name:     "us-central1",
			region:   "us-central1",
			expected: "https://us-central1-aiplatform.googleapis.com",
		},
		{
			name:     "europe-west4",
			region:   "europe-west4",
			expected: "https://europe-west4-aiplatform.googleapis.com",
		},
		{
			name:     "default region",
			region:   "",
			expected: "https://us-central1-aiplatform.googleapis.com",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			p, err := NewVertexAIProvider(tt.region, "test-project")
			require.NoError(t, err)
			assert.Equal(t, tt.expected, p.BaseURL().String())
		})
	}
}

// TestVertexAI_ServiceAccountAuth verifies Bearer token format.
func TestVertexAI_ServiceAccountAuth(t *testing.T) {
	p := newTestVertexAIProvider(t)

	assert.Equal(t, "Authorization", p.AuthHeaderName())
	assert.Equal(t, "Bearer ya29.test-token", p.FormatAuthHeader("ya29.test-token"))
}

func TestVertexAI_Name(t *testing.T) {
	p := newTestVertexAIProvider(t)
	assert.Equal(t, "vertexai", p.Name())
}

func TestVertexAI_RewritePath(t *testing.T) {
	p := newTestVertexAIProvider(t)

	tests := []struct {
		input    string
		expected string
	}{
		{"/v1/vertexai/chat/completions", "/v1/chat/completions"},
		{"/v1/vertexai/embeddings", "/v1/embeddings"},
	}

	for _, tt := range tests {
		got := p.RewritePath(tt.input)
		assert.Equal(t, tt.expected, got)
	}
}

func TestVertexAI_CustomerAuthHeaderName(t *testing.T) {
	p := newTestVertexAIProvider(t)
	assert.Equal(t, "X-Vertex-Api-Key", p.CustomerAuthHeaderName())
}

func TestVertexAI_ExtractUsage(t *testing.T) {
	p := newTestVertexAIProvider(t)

	body := `{
		"model": "gemini-2.0-flash",
		"usage": {
			"prompt_tokens": 80,
			"completion_tokens": 40,
			"total_tokens": 120
		}
	}`

	usage := p.ExtractUsage(200, []byte(body))
	assert.Equal(t, uint32(80), usage.InputTokens)
	assert.Equal(t, uint32(40), usage.OutputTokens)
	assert.Equal(t, uint32(120), usage.TotalTokens)
	assert.Equal(t, "gemini-2.0-flash", usage.Model)
}

func TestVertexAI_ExtractUsage_ErrorResponse(t *testing.T) {
	p := newTestVertexAIProvider(t)
	usage := p.ExtractUsage(500, []byte(`{"error":{"code":"INTERNAL"}}`))
	assert.Equal(t, uint32(0), usage.TotalTokens)
}

func TestVertexAI_ExtractErrorCode(t *testing.T) {
	p := newTestVertexAIProvider(t)

	body := `{"error":{"code":"RESOURCE_EXHAUSTED","message":"Quota exceeded"}}`
	code := p.ExtractErrorCode(429, []byte(body))
	assert.Equal(t, "RESOURCE_EXHAUSTED", code)
}

func TestVertexAI_ExtractErrorCode_Status(t *testing.T) {
	p := newTestVertexAIProvider(t)

	body := `{"error":{"status":"UNAVAILABLE","message":"Service down"}}`
	code := p.ExtractErrorCode(503, []byte(body))
	assert.Equal(t, "UNAVAILABLE", code)
}

func TestVertexAI_ShouldStream(t *testing.T) {
	p := newTestVertexAIProvider(t)

	assert.True(t, p.ShouldStream([]byte(`{"model":"gemini","stream":true}`)))
	assert.False(t, p.ShouldStream([]byte(`{"model":"gemini"}`)))
}

func TestVertexAI_ExtractRequestModel(t *testing.T) {
	p := newTestVertexAIProvider(t)
	model := p.ExtractRequestModel([]byte(`{"model":"gemini-2.0-flash","messages":[]}`))
	assert.Equal(t, "gemini-2.0-flash", model)
}
