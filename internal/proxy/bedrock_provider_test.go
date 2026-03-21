package proxy

import (
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func newTestBedrockProvider(t *testing.T) *BedrockProvider {
	t.Helper()
	p, err := NewBedrockProvider("us-east-1")
	require.NoError(t, err)
	return p
}

// TestBedrock_SigV4Signing verifies that InjectRequiredHeaders sets SigV4 auth headers.
func TestBedrock_SigV4Signing(t *testing.T) {
	p := newTestBedrockProvider(t)

	req, err := http.NewRequest("POST", "https://bedrock-runtime.us-east-1.amazonaws.com/model/anthropic.claude-sonnet-4-5-v2/invoke", nil)
	require.NoError(t, err)

	// Set credentials in the format FormatAuthHeader produces
	req.Header.Set("Authorization", p.FormatAuthHeader("AKIAIOSFODNN7EXAMPLE:wJalrXUtnFEMI/K7MDENG/bPxRfiCYEXAMPLEKEY"))
	req.Host = "bedrock-runtime.us-east-1.amazonaws.com"

	p.InjectRequiredHeaders(req)

	// Verify SigV4 headers are present
	authHeader := req.Header.Get("Authorization")
	assert.Contains(t, authHeader, "AWS4-HMAC-SHA256")
	assert.Contains(t, authHeader, "Credential=AKIAIOSFODNN7EXAMPLE")
	assert.Contains(t, authHeader, "SignedHeaders=host;x-amz-date")
	assert.Contains(t, authHeader, "Signature=")

	// X-Amz-Date must be set
	amzDate := req.Header.Get("X-Amz-Date")
	assert.NotEmpty(t, amzDate)
	assert.Len(t, amzDate, 16) // "20060102T150405Z"
}

// TestBedrock_InvokeModelEndpoint verifies the correct regional URL and path.
func TestBedrock_InvokeModelEndpoint(t *testing.T) {
	tests := []struct {
		name      string
		region    string
		wantURL   string
		model     string
		wantPath  string
	}{
		{
			name:     "us-east-1",
			region:   "us-east-1",
			wantURL:  "https://bedrock-runtime.us-east-1.amazonaws.com",
			model:    "anthropic.claude-sonnet-4-5-v2",
			wantPath: "/model/anthropic.claude-sonnet-4-5-v2/invoke",
		},
		{
			name:     "eu-west-1",
			region:   "eu-west-1",
			wantURL:  "https://bedrock-runtime.eu-west-1.amazonaws.com",
			model:    "meta.llama3-1-8b-instruct-v1:0",
			wantPath: "/model/meta.llama3-1-8b-instruct-v1:0/invoke",
		},
		{
			name:     "default region",
			region:   "",
			wantURL:  "https://bedrock-runtime.us-east-1.amazonaws.com",
			model:    "amazon.titan-text-express-v1",
			wantPath: "/model/amazon.titan-text-express-v1/invoke",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			p, err := NewBedrockProvider(tt.region)
			require.NoError(t, err)

			assert.Equal(t, tt.wantURL, p.BaseURL().String())
			assert.Equal(t, tt.wantPath, p.BuildInvokePath(tt.model))
		})
	}
}

func TestBedrock_Name(t *testing.T) {
	p := newTestBedrockProvider(t)
	assert.Equal(t, "bedrock", p.Name())
}

func TestBedrock_CustomerAuthHeaderName(t *testing.T) {
	p := newTestBedrockProvider(t)
	assert.Equal(t, "X-Bedrock-Credentials", p.CustomerAuthHeaderName())
}

func TestBedrock_BuildInvokeStreamPath(t *testing.T) {
	p := newTestBedrockProvider(t)
	path := p.BuildInvokeStreamPath("anthropic.claude-sonnet-4-5-v2")
	assert.Equal(t, "/model/anthropic.claude-sonnet-4-5-v2/invoke-with-response-stream", path)
}

func TestBedrock_ExtractUsage(t *testing.T) {
	p := newTestBedrockProvider(t)

	body := `{
		"model": "anthropic.claude-sonnet-4-5-v2",
		"usage": {
			"inputTokens": 200,
			"outputTokens": 100,
			"totalTokens": 300
		}
	}`

	usage := p.ExtractUsage(200, []byte(body))
	assert.Equal(t, uint32(200), usage.InputTokens)
	assert.Equal(t, uint32(100), usage.OutputTokens)
	assert.Equal(t, uint32(300), usage.TotalTokens)
}

func TestBedrock_ExtractErrorCode(t *testing.T) {
	p := newTestBedrockProvider(t)

	body := `{"__type":"ThrottlingException","message":"Rate exceeded"}`
	code := p.ExtractErrorCode(429, []byte(body))
	assert.Equal(t, "ThrottlingException", code)
}

func TestBedrock_ShouldStream(t *testing.T) {
	p := newTestBedrockProvider(t)
	assert.True(t, p.ShouldStream([]byte(`{"stream":true}`)))
	assert.False(t, p.ShouldStream([]byte(`{"model":"test"}`)))
}

func TestBedrock_SigV4_InvalidCredentials(t *testing.T) {
	p := newTestBedrockProvider(t)

	req, err := http.NewRequest("POST", "https://bedrock-runtime.us-east-1.amazonaws.com/model/test/invoke", nil)
	require.NoError(t, err)
	req.Header.Set("Authorization", "invalid-no-colon")
	req.Host = "bedrock-runtime.us-east-1.amazonaws.com"

	// Should not panic with invalid credentials
	p.InjectRequiredHeaders(req)

	// Authorization should remain unchanged (no colon = can't split)
	assert.Equal(t, "invalid-no-colon", req.Header.Get("Authorization"))
}
