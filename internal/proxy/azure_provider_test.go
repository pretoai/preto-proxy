package proxy

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func newTestAzureProvider(t *testing.T) *AzureProvider {
	t.Helper()
	p, err := NewAzureProvider("https://myresource.openai.azure.com", "2024-02-15-preview")
	require.NoError(t, err)
	return p
}

// TestAzure_DeploymentURLRewrite verifies path rewrite to Azure format.
func TestAzure_DeploymentURLRewrite(t *testing.T) {
	p := newTestAzureProvider(t)

	tests := []struct {
		name     string
		input    string
		expected string
	}{
		{
			name:     "deployment chat completions",
			input:    "/v1/azure/deployments/gpt4o-deploy/chat/completions",
			expected: "/openai/deployments/gpt4o-deploy/chat/completions?api-version=2024-02-15-preview",
		},
		{
			name:     "deployment embeddings",
			input:    "/v1/azure/deployments/ada-deploy/embeddings",
			expected: "/openai/deployments/ada-deploy/embeddings?api-version=2024-02-15-preview",
		},
		{
			name:     "already has openai prefix",
			input:    "/v1/azure/openai/deployments/gpt4/chat/completions",
			expected: "/openai/deployments/gpt4/chat/completions?api-version=2024-02-15-preview",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := p.RewritePath(tt.input)
			assert.Equal(t, tt.expected, got)
		})
	}
}

// TestAzure_APIVersionQueryParam verifies that api-version is appended.
func TestAzure_APIVersionQueryParam(t *testing.T) {
	tests := []struct {
		name       string
		apiVersion string
		wantSuffix string
	}{
		{
			name:       "default version",
			apiVersion: "",
			wantSuffix: "?api-version=2024-02-15-preview",
		},
		{
			name:       "custom version",
			apiVersion: "2024-06-01",
			wantSuffix: "?api-version=2024-06-01",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			p, err := NewAzureProvider("https://test.openai.azure.com", tt.apiVersion)
			require.NoError(t, err)

			path := p.RewritePath("/v1/azure/deployments/my-deploy/chat/completions")
			assert.Contains(t, path, tt.wantSuffix)
		})
	}
}

// TestAzure_TokenExtraction verifies usage parsed from Azure OpenAI response.
func TestAzure_TokenExtraction(t *testing.T) {
	p := newTestAzureProvider(t)

	body := `{
		"model": "gpt-4o",
		"usage": {
			"prompt_tokens": 100,
			"completion_tokens": 50,
			"total_tokens": 150
		}
	}`

	usage := p.ExtractUsage(200, []byte(body))
	assert.Equal(t, uint32(100), usage.InputTokens)
	assert.Equal(t, uint32(50), usage.OutputTokens)
	assert.Equal(t, uint32(150), usage.TotalTokens)
	assert.Equal(t, "gpt-4o", usage.Model)
}

func TestAzure_Name(t *testing.T) {
	p := newTestAzureProvider(t)
	assert.Equal(t, "azure", p.Name())
}

func TestAzure_AuthHeaderName(t *testing.T) {
	p := newTestAzureProvider(t)
	assert.Equal(t, "api-key", p.AuthHeaderName())
}

func TestAzure_FormatAuthHeader_NoBearer(t *testing.T) {
	p := newTestAzureProvider(t)
	assert.Equal(t, "my-azure-key", p.FormatAuthHeader("my-azure-key"))
}

func TestAzure_CustomerAuthHeaderName(t *testing.T) {
	p := newTestAzureProvider(t)
	assert.Equal(t, "X-Azure-Api-Key", p.CustomerAuthHeaderName())
}

func TestAzure_BaseURL(t *testing.T) {
	p := newTestAzureProvider(t)
	assert.Equal(t, "https://myresource.openai.azure.com", p.BaseURL().String())
}

func TestAzure_DefaultBaseURL(t *testing.T) {
	p, err := NewAzureProvider("", "")
	require.NoError(t, err)
	assert.Equal(t, "https://preto.openai.azure.com", p.BaseURL().String())
}

func TestAzure_ExtractUsage_ErrorResponse(t *testing.T) {
	p := newTestAzureProvider(t)
	body := `{"error":{"code":"429","message":"Rate limit"}}`
	usage := p.ExtractUsage(429, []byte(body))
	assert.Equal(t, uint32(0), usage.InputTokens)
}
