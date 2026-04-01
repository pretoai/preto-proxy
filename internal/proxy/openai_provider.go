package proxy

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/preto-ai/preto-proxy/internal/config"
)

// OpenAIProvider implements the Provider interface for OpenAI
type OpenAIProvider struct {
	baseURL    *url.URL
	httpClient *http.Client
}

// NewOpenAIProvider creates a new OpenAI provider
func NewOpenAIProvider(baseURL string, cfg config.OpenAIConfig) (*OpenAIProvider, error) {
	u, err := url.Parse(baseURL)
	if err != nil {
		return nil, fmt.Errorf("invalid base URL: %w", err)
	}

	// Create provider-specific HTTP client with OpenAI timeouts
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

	return &OpenAIProvider{
		baseURL:    u,
		httpClient: client,
	}, nil
}

// Name returns the provider name
func (p *OpenAIProvider) Name() string {
	return "openai"
}

// BaseURL returns the provider's base URL
func (p *OpenAIProvider) BaseURL() *url.URL {
	return p.baseURL
}

// HTTPClient returns the provider's HTTP client
func (p *OpenAIProvider) HTTPClient() *http.Client {
	return p.httpClient
}

// RewritePath rewrites the proxy path to the upstream path
// Input:  "/v1/openai/chat/completions"
// Output: "/v1/chat/completions"
func (p *OpenAIProvider) RewritePath(proxyPath string) string {
	return "/v1" + strings.TrimPrefix(proxyPath, "/v1/openai")
}

// AuthHeaderName returns the auth header name for OpenAI
func (p *OpenAIProvider) AuthHeaderName() string {
	return "Authorization"
}

// CustomerAuthHeaderName returns the auth header name customers use
func (p *OpenAIProvider) CustomerAuthHeaderName() string {
	return "Authorization"
}

// FormatAuthHeader formats the API key for the Authorization header
func (p *OpenAIProvider) FormatAuthHeader(apiKey string) string {
	return "Bearer " + apiKey
}

// InjectRequiredHeaders injects any required headers
func (p *OpenAIProvider) InjectRequiredHeaders(req *http.Request) {
	// OpenAI doesn't require any special headers
}

// ShouldStream checks if the request body has "stream": true.
// The body has already been read by the handler; no re-reading needed.
func (p *OpenAIProvider) ShouldStream(body []byte) bool {
	var req map[string]interface{}
	if err := json.Unmarshal(body, &req); err != nil {
		return false
	}
	stream, ok := req["stream"].(bool)
	return ok && stream
}

// ExtractRequestModel extracts the model name from the request body
func (p *OpenAIProvider) ExtractRequestModel(body []byte) string {
	var req map[string]interface{}
	if err := json.Unmarshal(body, &req); err != nil {
		return ""
	}

	if model, ok := req["model"].(string); ok {
		return model
	}
	return ""
}

// ExtractUsage extracts token usage from a non-streaming response
func (p *OpenAIProvider) ExtractUsage(statusCode int, body []byte) TokenUsage {
	if statusCode < 200 || statusCode >= 300 {
		return TokenUsage{}
	}

	var resp struct {
		Model string `json:"model"`
		Usage struct {
			PromptTokens     uint32 `json:"prompt_tokens"`
			CompletionTokens uint32 `json:"completion_tokens"`
			TotalTokens      uint32 `json:"total_tokens"`
		} `json:"usage"`
	}

	if err := json.Unmarshal(body, &resp); err != nil {
		return TokenUsage{}
	}

	return TokenUsage{
		InputTokens:  resp.Usage.PromptTokens,
		OutputTokens: resp.Usage.CompletionTokens,
		TotalTokens:  resp.Usage.TotalTokens,
		Model:        resp.Model,
	}
}

// NewStreamAccumulator creates a new stream token accumulator
func (p *OpenAIProvider) NewStreamAccumulator() *StreamTokenAccumulator {
	return &StreamTokenAccumulator{}
}

// ProcessStreamChunk processes a streaming chunk and updates the accumulator
func (p *OpenAIProvider) ProcessStreamChunk(chunk []byte, acc *StreamTokenAccumulator) {
	// OpenAI streams use "data: {json}\n\n" format
	chunkStr := string(chunk)

	// Skip [DONE] and empty lines
	if !strings.HasPrefix(chunkStr, "data: ") || strings.Contains(chunkStr, "[DONE]") {
		return
	}

	// Extract JSON after "data: " prefix
	jsonStr := strings.TrimPrefix(chunkStr, "data: ")
	jsonStr = strings.TrimSpace(jsonStr)

	var chunkData map[string]interface{}
	if err := json.Unmarshal([]byte(jsonStr), &chunkData); err != nil {
		return
	}

	// Extract model if present
	if model, ok := chunkData["model"].(string); ok && acc.Model == "" {
		acc.Model = model
	}

	// Look for usage field (from stream_options.include_usage)
	if usage, ok := chunkData["usage"].(map[string]interface{}); ok {
		if pt, ok := usage["prompt_tokens"].(float64); ok {
			acc.InputTokens = uint32(pt)
		}
		if ct, ok := usage["completion_tokens"].(float64); ok {
			acc.OutputTokens = uint32(ct)
		}
	}
}

// IsStreamComplete checks if the stream is complete
func (p *OpenAIProvider) IsStreamComplete(chunk []byte) bool {
	return bytes.Contains(chunk, []byte("data: [DONE]"))
}

// NeedsStreamBodyModification returns true if OpenAI streaming requests need modification
func (p *OpenAIProvider) NeedsStreamBodyModification() bool {
	return true // OpenAI needs stream_options injection
}

// ModifyStreamRequestBody injects stream_options.include_usage for token tracking
func (p *OpenAIProvider) ModifyStreamRequestBody(body []byte) ([]byte, error) {
	var req map[string]interface{}
	if err := json.Unmarshal(body, &req); err != nil {
		return body, err
	}

	// Check if this is a streaming request
	stream, ok := req["stream"].(bool)
	if !ok || !stream {
		return body, nil
	}

	// Check if stream_options already exists
	streamOptions, hasStreamOptions := req["stream_options"].(map[string]interface{})

	if hasStreamOptions {
		// Merge include_usage into existing stream_options
		if streamOptions["include_usage"] == nil {
			streamOptions["include_usage"] = true
		}
	} else {
		// Inject stream_options
		req["stream_options"] = map[string]interface{}{
			"include_usage": true,
		}
	}

	// Re-serialize
	return json.Marshal(req)
}

// ExtractErrorCode extracts the error code from an error response
func (p *OpenAIProvider) ExtractErrorCode(statusCode int, body []byte) string {
	var errResp struct {
		Error struct {
			Code    string `json:"code"`
			Type    string `json:"type"`
			Message string `json:"message"`
		} `json:"error"`
	}

	if err := json.Unmarshal(body, &errResp); err != nil {
		return "unknown_error"
	}

	if errResp.Error.Code != "" {
		return errResp.Error.Code
	}

	if errResp.Error.Type != "" {
		return errResp.Error.Type
	}

	return "unknown_error"
}

// ExtractPromptContent extracts the prompt for hashing/logging
func (p *OpenAIProvider) ExtractPromptContent(body []byte) string {
	var req struct {
		Messages []interface{} `json:"messages"`
	}

	if err := json.Unmarshal(body, &req); err != nil {
		return ""
	}

	data, _ := json.Marshal(req.Messages)
	return string(data)
}

// ExtractCompletionContent extracts the completion text from a response
func (p *OpenAIProvider) ExtractCompletionContent(body []byte) string {
	var resp struct {
		Choices []struct {
			Message struct {
				Content string `json:"content"`
			} `json:"message"`
		} `json:"choices"`
	}

	if err := json.Unmarshal(body, &resp); err != nil {
		return ""
	}

	if len(resp.Choices) > 0 {
		return resp.Choices[0].Message.Content
	}

	return ""
}

// --- CharacterBillingProvider implementation for OpenAI TTS ---

// IsCharacterBased returns true for TTS audio/speech endpoints
func (p *OpenAIProvider) IsCharacterBased(endpoint string) bool {
	return strings.Contains(endpoint, "/audio/speech")
}

// ExtractCharacterCount counts runes in the "input" field of TTS requests
func (p *OpenAIProvider) ExtractCharacterCount(reqBody []byte) int {
	var req struct {
		Input string `json:"input"`
	}
	if err := json.Unmarshal(reqBody, &req); err != nil {
		return 0
	}
	return len([]rune(req.Input))
}

// BillingDimension returns the billing unit
func (p *OpenAIProvider) BillingDimension() string {
	return "characters"
}

// NormalizeModelName normalizes OpenAI model names
func (p *OpenAIProvider) NormalizeModelName(model string) string {
	// Map of exact model names to normalized names
	normalizations := map[string]string{
		"gpt-4o-2024-11-20":      "gpt-4o",
		"gpt-4o-mini-2024-07-18": "gpt-4o-mini",
		"gpt-4-turbo-2024-04-09": "gpt-4-turbo",
		"gpt-4-turbo-preview":    "gpt-4-turbo",
		"gpt-4-0613":             "gpt-4",
		"gpt-3.5-turbo-0125":     "gpt-3.5-turbo",
		"gpt-3.5-turbo-1106":     "gpt-3.5-turbo",
		"o1-preview":             "o1",
		"text-embedding-ada-002": "text-embedding-ada-002",
		"text-embedding-3-small": "text-embedding-3-small",
		"text-embedding-3-large": "text-embedding-3-large",
	}

	// Check for exact match
	if normalized, ok := normalizations[model]; ok {
		return normalized
	}

	// If no exact match, return as-is
	return model
}
