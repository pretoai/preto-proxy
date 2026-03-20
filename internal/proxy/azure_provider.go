package proxy

import (
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// AzureProvider handles Azure OpenAI API requests.
//
// Azure OpenAI uses a deployment-based URL scheme and a different auth header
// ("api-key" instead of "Authorization: Bearer"). The request/response format
// is identical to OpenAI, so we embed OpenAIProvider for parsing.
type AzureProvider struct {
	*OpenAIProvider // Embed for response parsing, streaming, etc.
	providerName string
	azureBaseURL *url.URL
	apiVersion   string
}

// NewAzureProvider creates a new Azure OpenAI provider.
func NewAzureProvider(baseURLStr string, apiVersion string) (*AzureProvider, error) {
	if baseURLStr == "" {
		baseURLStr = "https://preto.openai.azure.com"
	}
	if apiVersion == "" {
		apiVersion = "2024-02-15-preview"
	}

	u, err := url.Parse(baseURLStr)
	if err != nil {
		return nil, fmt.Errorf("invalid Azure base URL: %w", err)
	}

	// Build an embedded OpenAIProvider for response parsing.
	// We use a minimal HTTP client since Azure has similar semantics.
	transport := &http.Transport{
		MaxIdleConns:        100,
		MaxConnsPerHost:     20,
		IdleConnTimeout:     90 * time.Second,
		TLSHandshakeTimeout: 10 * time.Second,
		DisableKeepAlives:   false,
	}
	client := &http.Client{
		Transport: transport,
		Timeout:   120 * time.Second,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}

	return &AzureProvider{
		OpenAIProvider: &OpenAIProvider{
			baseURL:    u,
			httpClient: client,
		},
		providerName: "azure",
		azureBaseURL: u,
		apiVersion:   apiVersion,
	}, nil
}

// Name returns the provider name.
func (p *AzureProvider) Name() string { return p.providerName }

// BaseURL returns the Azure OpenAI base URL.
func (p *AzureProvider) BaseURL() *url.URL { return p.azureBaseURL }

// RewritePath rewrites the proxy path to Azure's deployment-based format.
// Input:  "/v1/azure/deployments/{deployment}/chat/completions"
// Output: "/openai/deployments/{deployment}/chat/completions?api-version=2024-02-15-preview"
func (p *AzureProvider) RewritePath(proxyPath string) string {
	// Strip the /v1/azure prefix
	path := strings.TrimPrefix(proxyPath, "/v1/azure")

	// Ensure path starts with /openai
	if !strings.HasPrefix(path, "/openai") {
		path = "/openai" + path
	}

	// Append api-version query param
	return path + "?api-version=" + p.apiVersion
}

// AuthHeaderName returns the Azure auth header name.
// Azure uses "api-key" instead of "Authorization".
func (p *AzureProvider) AuthHeaderName() string { return "api-key" }

// FormatAuthHeader returns the API key directly (no Bearer prefix).
func (p *AzureProvider) FormatAuthHeader(apiKey string) string { return apiKey }

// CustomerAuthHeaderName returns the header customers use to pass their Azure API key.
func (p *AzureProvider) CustomerAuthHeaderName() string { return "X-Azure-Api-Key" }

// InjectRequiredHeaders is a no-op for Azure (no extra headers needed beyond api-key).
func (p *AzureProvider) InjectRequiredHeaders(req *http.Request) {
	// Azure doesn't need additional headers beyond api-key
}

// NormalizeModelName normalizes Azure model names.
// Azure deployments often use custom names, so we return as-is.
func (p *AzureProvider) NormalizeModelName(model string) string {
	return model
}
