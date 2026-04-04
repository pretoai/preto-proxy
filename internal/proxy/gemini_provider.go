package proxy

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/preto-ai/preto-proxy/internal/config"
)

// GeminiProvider implements the Provider interface for Google Gemini's native API
// (generativelanguage.googleapis.com).
//
// URL mapping:
//
//	/v1/gemini/models/{model}:generateContent       → /v1beta/models/{model}:generateContent
//	/v1/gemini/models/{model}:streamGenerateContent → /v1beta/models/{model}:streamGenerateContent?alt=sse
//	/v1/gemini/models/{model}:countTokens           → /v1beta/models/{model}:countTokens
//	/v1/gemini/batches                              → /v1beta/batches
//
// Authentication: x-goog-api-key header (Google AI Studio API key format).
//
// Streaming: signaled by URL path (:streamGenerateContent), NOT by "stream": true
// in the request body. Implements PathStreamDetector to communicate this.
//
// Token tracking: usageMetadata.thoughtsTokenCount is stored separately as
// ThinkingTokens for analytics; it is already included in candidatesTokenCount
// so the cost formula requires no adjustment.
type GeminiProvider struct {
	baseURL    *url.URL
	httpClient *http.Client
}

// NewGeminiProvider creates a new native Gemini API provider.
func NewGeminiProvider(baseURL string, cfg config.GeminiConfig) (*GeminiProvider, error) {
	if baseURL == "" {
		baseURL = "https://generativelanguage.googleapis.com"
	}

	u, err := url.Parse(baseURL)
	if err != nil {
		return nil, fmt.Errorf("invalid Gemini base URL: %w", err)
	}

	transport := &http.Transport{
		MaxIdleConns:        cfg.MaxIdleConns,
		MaxConnsPerHost:     cfg.MaxConnsPerHost,
		IdleConnTimeout:     cfg.IdleConnTimeout,
		TLSHandshakeTimeout: 10 * time.Second,
		DisableKeepAlives:   false,
	}
	client := &http.Client{
		Transport: transport,
		Timeout:   cfg.Timeout.Read,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}

	return &GeminiProvider{
		baseURL:    u,
		httpClient: client,
	}, nil
}

// Name returns the provider name used in URL routing (/v1/gemini/...).
func (p *GeminiProvider) Name() string { return "gemini" }

// BaseURL returns the Gemini API base URL.
func (p *GeminiProvider) BaseURL() *url.URL { return p.baseURL }

// HTTPClient returns the provider's HTTP client.
func (p *GeminiProvider) HTTPClient() *http.Client { return p.httpClient }

// RewritePath rewrites the Preto proxy path to the upstream Gemini API path.
//
// Strips the /v1/gemini prefix and prepends /v1beta.
// Note: alt=sse for streaming is injected via ModifyUpstreamQuery, not here,
// to avoid Go's url.URL encoding "?" in the Path field to "%3F".
func (p *GeminiProvider) RewritePath(proxyPath string) string {
	path := strings.TrimPrefix(proxyPath, "/v1/gemini")
	return "/v1beta" + path
}

// StoredKeyProviderName implements StoredKeyProvider. Keys for all Google Gemini
// variants are stored under "google" in the preto-api ProviderKeyType enum and
// the preto-web settings dropdown, regardless of routing name ("gemini" or "gemini-openai").
func (p *GeminiProvider) StoredKeyProviderName() string { return "google" }

// ModifyUpstreamQuery implements UpstreamQueryModifier. Appends alt=sse to the
// upstream query parameters for streamGenerateContent paths. This is done here
// rather than in RewritePath to avoid Go's url.URL encoding "?" to "%3F" in Path.
func (p *GeminiProvider) ModifyUpstreamQuery(upstreamPath string, query url.Values) url.Values {
	if strings.Contains(upstreamPath, ":streamGenerateContent") {
		if query == nil {
			query = url.Values{}
		}
		query.Set("alt", "sse")
	}
	return query
}

// IsUtilityPath implements UtilityEndpoint. Returns true for Gemini paths that
// should be proxied but not logged to ClickHouse or counted against plan limits:
//   - :countTokens — token counting helper, no generation
//   - /models (list, no action suffix) — model discovery
func (p *GeminiProvider) IsUtilityPath(path string) bool {
	return strings.Contains(path, ":countTokens") ||
		strings.HasSuffix(path, "/models")
}

// AuthHeaderName returns the auth header for Gemini native API.
func (p *GeminiProvider) AuthHeaderName() string { return "x-goog-api-key" }

// FormatAuthHeader returns the API key value as-is (no Bearer prefix).
func (p *GeminiProvider) FormatAuthHeader(apiKey string) string { return apiKey }

// CustomerAuthHeaderName returns the header customers use to pass their Gemini API key.
func (p *GeminiProvider) CustomerAuthHeaderName() string { return "x-goog-api-key" }

// InjectRequiredHeaders is a no-op for Gemini (no required extra headers).
func (p *GeminiProvider) InjectRequiredHeaders(req *http.Request) {}

// ShouldStream always returns false for native Gemini — streaming is determined
// by the URL path (see IsStreamingPath), not the request body.
func (p *GeminiProvider) ShouldStream(_ []byte) bool { return false }

// IsStreamingPath implements PathStreamDetector. Returns true when the path
// contains ":streamGenerateContent", the Gemini native streaming endpoint.
func (p *GeminiProvider) IsStreamingPath(path string) bool {
	return strings.Contains(path, ":streamGenerateContent")
}

// ExtractRequestModel extracts the model name from the URL path.
// Gemini native paths look like /v1/gemini/models/{model}:{action}.
// Falls back to parsing the request body if the path doesn't contain a model.
func (p *GeminiProvider) ExtractRequestModel(body []byte) string {
	// Body-based extraction: Gemini native doesn't include model in the body,
	// so return empty — the handler will try path-based extraction via the URL.
	// Model is extracted from the path in the handler via ExtractRequestModelFromPath.
	var req struct {
		Model string `json:"model"`
	}
	if err := json.Unmarshal(body, &req); err == nil && req.Model != "" {
		return req.Model
	}
	return ""
}

// ExtractRequestModelFromPath extracts the model name from the URL path.
// /v1/gemini/models/gemini-2.5-flash:generateContent → "gemini-2.5-flash"
func ExtractGeminiModelFromPath(path string) string {
	// Find /models/ segment
	const prefix = "/models/"
	idx := strings.Index(path, prefix)
	if idx == -1 {
		return ""
	}
	rest := path[idx+len(prefix):]
	// Strip the :action suffix
	if colon := strings.Index(rest, ":"); colon != -1 {
		return rest[:colon]
	}
	return rest
}

// ExtractUsage extracts token usage from a native Gemini API response.
// Maps usageMetadata fields to our TokenUsage struct.
// ThinkingTokens are tracked separately but are already included in OutputTokens.
func (p *GeminiProvider) ExtractUsage(statusCode int, body []byte) TokenUsage {
	if statusCode < 200 || statusCode >= 300 {
		return TokenUsage{}
	}

	var resp struct {
		UsageMetadata struct {
			PromptTokenCount     uint32 `json:"promptTokenCount"`
			CandidatesTokenCount uint32 `json:"candidatesTokenCount"`
			TotalTokenCount      uint32 `json:"totalTokenCount"`
			ThoughtsTokenCount   uint32 `json:"thoughtsTokenCount"`
		} `json:"usageMetadata"`
		ModelVersion string `json:"modelVersion"`
	}
	if err := json.Unmarshal(body, &resp); err != nil {
		return TokenUsage{}
	}

	return TokenUsage{
		InputTokens:    resp.UsageMetadata.PromptTokenCount,
		OutputTokens:   resp.UsageMetadata.CandidatesTokenCount,
		TotalTokens:    resp.UsageMetadata.TotalTokenCount,
		ThinkingTokens: resp.UsageMetadata.ThoughtsTokenCount,
		Model:          resp.ModelVersion,
	}
}

// NewStreamAccumulator creates a new stream token accumulator.
func (p *GeminiProvider) NewStreamAccumulator() *StreamTokenAccumulator {
	return &StreamTokenAccumulator{}
}

// ProcessStreamChunk processes a native Gemini SSE chunk.
// Each chunk is formatted as "data: {json}\n\n" where json is a partial
// GenerateContentResponse. usageMetadata appears in the final chunk.
func (p *GeminiProvider) ProcessStreamChunk(chunk []byte, acc *StreamTokenAccumulator) {
	chunkStr := strings.TrimSpace(string(chunk))
	if !strings.HasPrefix(chunkStr, "data: ") {
		return
	}

	jsonStr := strings.TrimSpace(strings.TrimPrefix(chunkStr, "data: "))

	var data struct {
		UsageMetadata *struct {
			PromptTokenCount     uint32 `json:"promptTokenCount"`
			CandidatesTokenCount uint32 `json:"candidatesTokenCount"`
			TotalTokenCount      uint32 `json:"totalTokenCount"`
			ThoughtsTokenCount   uint32 `json:"thoughtsTokenCount"`
		} `json:"usageMetadata"`
		ModelVersion string `json:"modelVersion"`
		Error        *struct {
			Code    int    `json:"code"`
			Message string `json:"message"`
			Status  string `json:"status"`
		} `json:"error"`
	}
	if err := json.Unmarshal([]byte(jsonStr), &data); err != nil {
		return
	}

	if data.ModelVersion != "" && acc.Model == "" {
		acc.Model = data.ModelVersion
	}

	if data.UsageMetadata != nil {
		acc.InputTokens = data.UsageMetadata.PromptTokenCount
		acc.OutputTokens = data.UsageMetadata.CandidatesTokenCount
		acc.ThinkingTokens = data.UsageMetadata.ThoughtsTokenCount
	}

	if data.Error != nil {
		acc.Error = &StreamError{
			Type:    data.Error.Status,
			Message: data.Error.Message,
		}
	}
}

// IsStreamComplete always returns false for native Gemini — there is no "[DONE]"
// sentinel. The stream ends naturally when the upstream connection closes.
// bufio.Scanner in stream.go handles this correctly.
func (p *GeminiProvider) IsStreamComplete(_ []byte) bool { return false }

// NeedsStreamBodyModification returns false — Gemini native streaming requires
// no body modification (usage is always included in the final chunk).
func (p *GeminiProvider) NeedsStreamBodyModification() bool { return false }

// ModifyStreamRequestBody is a no-op for native Gemini.
func (p *GeminiProvider) ModifyStreamRequestBody(body []byte) ([]byte, error) { return body, nil }

// ExtractErrorCode extracts the error status from a Gemini error response.
func (p *GeminiProvider) ExtractErrorCode(statusCode int, body []byte) string {
	var resp struct {
		Error struct {
			Code    int    `json:"code"`
			Status  string `json:"status"`
			Message string `json:"message"`
		} `json:"error"`
	}
	if err := json.Unmarshal(body, &resp); err != nil {
		return "unknown_error"
	}
	if resp.Error.Status != "" {
		return resp.Error.Status
	}
	return fmt.Sprintf("HTTP_%d", statusCode)
}

// ExtractPromptContent extracts prompt content from a native Gemini request body
// for hashing and logging purposes.
// Gemini native format uses contents[].parts[].text instead of messages[].content.
func (p *GeminiProvider) ExtractPromptContent(body []byte) string {
	var req struct {
		Contents []struct {
			Role  string `json:"role"`
			Parts []struct {
				Text string `json:"text"`
			} `json:"parts"`
		} `json:"contents"`
	}
	if err := json.Unmarshal(body, &req); err != nil || len(req.Contents) == 0 {
		return ""
	}

	data, err := json.Marshal(req.Contents)
	if err != nil {
		return ""
	}
	return string(data)
}

// ExtractCompletionContent extracts the generated text from a Gemini response.
func (p *GeminiProvider) ExtractCompletionContent(body []byte) string {
	var resp struct {
		Candidates []struct {
			Content struct {
				Parts []struct {
					Text string `json:"text"`
				} `json:"parts"`
			} `json:"content"`
		} `json:"candidates"`
	}
	if err := json.Unmarshal(body, &resp); err != nil {
		return ""
	}
	if len(resp.Candidates) == 0 || len(resp.Candidates[0].Content.Parts) == 0 {
		return ""
	}
	return resp.Candidates[0].Content.Parts[0].Text
}

// NormalizeModelName normalizes Gemini model names.
// Gemini API returns versioned names like "gemini-2.5-flash-001"; we normalize
// to the canonical name used in pricing tables.
func (p *GeminiProvider) NormalizeModelName(model string) string {
	normalizations := map[string]string{
		"gemini-2.5-flash-001":         "gemini-2.5-flash",
		"gemini-2.5-pro-exp-03-25":     "gemini-2.5-pro",
		"gemini-2.5-flash-lite-001":    "gemini-2.5-flash-lite",
		"gemini-3-pro-preview-0325":    "gemini-3-pro-preview",
		"gemini-3-flash-preview-0325":  "gemini-3-flash-preview",
	}
	if normalized, ok := normalizations[model]; ok {
		return normalized
	}
	// Strip trailing version suffixes like -001, -002
	if idx := strings.LastIndex(model, "-"); idx != -1 {
		suffix := model[idx+1:]
		allDigits := len(suffix) == 3
		if allDigits {
			for _, c := range suffix {
				if c < '0' || c > '9' {
					allDigits = false
					break
				}
			}
		}
		if allDigits {
			return model[:idx]
		}
	}
	return model
}

// isBatchRequest returns true when the path refers to a Gemini Batch API endpoint.
func isBatchRequest(path string) bool {
	return strings.Contains(path, "/batches")
}

// geminiUsageMetadata mirrors the Gemini API usageMetadata JSON shape.
// Kept as an unexported helper to avoid polluting the package namespace.
type geminiUsageMetadata struct {
	PromptTokenCount     uint32 `json:"promptTokenCount"`
	CandidatesTokenCount uint32 `json:"candidatesTokenCount"`
	TotalTokenCount      uint32 `json:"totalTokenCount"`
	ThoughtsTokenCount   uint32 `json:"thoughtsTokenCount"`
}

// ensure GeminiProvider satisfies all interfaces at compile time
var _ PathStreamDetector    = (*GeminiProvider)(nil)
var _ StoredKeyProvider     = (*GeminiProvider)(nil)
var _ UpstreamQueryModifier = (*GeminiProvider)(nil)
var _ UtilityEndpoint       = (*GeminiProvider)(nil)
var _ Provider              = (*GeminiProvider)(nil)
