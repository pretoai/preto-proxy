package proxy

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// CohereProvider implements the Provider interface for Cohere.
//
// Cohere uses simple Bearer token authentication. Its chat and embed
// endpoints have a different request/response format from OpenAI,
// but this provider normalizes the interface.
type CohereProvider struct {
	name       string
	baseURL    *url.URL
	httpClient *http.Client
}

// NewCohereProvider creates a new Cohere provider.
func NewCohereProvider(baseURLStr string) (*CohereProvider, error) {
	if baseURLStr == "" {
		baseURLStr = "https://api.cohere.com"
	}

	u, err := url.Parse(baseURLStr)
	if err != nil {
		return nil, fmt.Errorf("invalid Cohere base URL: %w", err)
	}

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

	return &CohereProvider{
		name:       "cohere",
		baseURL:    u,
		httpClient: client,
	}, nil
}

// Name returns the provider name.
func (p *CohereProvider) Name() string { return p.name }

// BaseURL returns the Cohere API base URL.
func (p *CohereProvider) BaseURL() *url.URL { return p.baseURL }

// HTTPClient returns the provider's HTTP client.
func (p *CohereProvider) HTTPClient() *http.Client { return p.httpClient }

// RewritePath rewrites the proxy path for Cohere.
// Input:  "/v1/cohere/chat"
// Output: "/v2/chat"
func (p *CohereProvider) RewritePath(proxyPath string) string {
	path := strings.TrimPrefix(proxyPath, "/v1/cohere")

	// Map common endpoint paths to Cohere's v2 API
	switch {
	case strings.HasPrefix(path, "/chat/completions"):
		return "/v2/chat"
	case strings.HasPrefix(path, "/embeddings"):
		return "/v2/embed"
	case strings.HasPrefix(path, "/rerank"):
		return "/v2/rerank"
	default:
		return "/v2" + path
	}
}

// AuthHeaderName returns the auth header name for Cohere.
func (p *CohereProvider) AuthHeaderName() string { return "Authorization" }

// FormatAuthHeader formats the API key with Bearer prefix.
func (p *CohereProvider) FormatAuthHeader(apiKey string) string { return "Bearer " + apiKey }

// CustomerAuthHeaderName returns the header customers use to pass their Cohere API key.
func (p *CohereProvider) CustomerAuthHeaderName() string { return "X-Cohere-Api-Key" }

// InjectRequiredHeaders is a no-op for Cohere.
func (p *CohereProvider) InjectRequiredHeaders(req *http.Request) {}

// ShouldStream checks if the request body has "stream": true.
func (p *CohereProvider) ShouldStream(body []byte) bool {
	var parsed map[string]interface{}
	if err := json.Unmarshal(body, &parsed); err != nil {
		return false
	}
	stream, _ := parsed["stream"].(bool)
	return stream
}

// ExtractRequestModel extracts the model name from the request body.
func (p *CohereProvider) ExtractRequestModel(body []byte) string {
	var parsed map[string]interface{}
	if err := json.Unmarshal(body, &parsed); err != nil {
		return ""
	}
	model, _ := parsed["model"].(string)
	return model
}

// ExtractUsage extracts token usage from a Cohere response.
// Cohere v2 chat response includes usage with billed_units.
func (p *CohereProvider) ExtractUsage(statusCode int, body []byte) TokenUsage {
	if statusCode < 200 || statusCode >= 300 {
		return TokenUsage{}
	}

	var resp struct {
		Model string `json:"model"`
		Usage struct {
			BilledUnits struct {
				InputTokens  uint32 `json:"input_tokens"`
				OutputTokens uint32 `json:"output_tokens"`
			} `json:"billed_units"`
			Tokens struct {
				InputTokens  uint32 `json:"input_tokens"`
				OutputTokens uint32 `json:"output_tokens"`
			} `json:"tokens"`
		} `json:"usage"`
	}
	if err := json.Unmarshal(body, &resp); err != nil {
		return TokenUsage{}
	}

	// Prefer billed_units, fallback to tokens
	input := resp.Usage.BilledUnits.InputTokens
	output := resp.Usage.BilledUnits.OutputTokens
	if input == 0 && output == 0 {
		input = resp.Usage.Tokens.InputTokens
		output = resp.Usage.Tokens.OutputTokens
	}

	return TokenUsage{
		InputTokens:  input,
		OutputTokens: output,
		TotalTokens:  input + output,
		Model:        resp.Model,
	}
}

// NewStreamAccumulator creates a new stream token accumulator.
func (p *CohereProvider) NewStreamAccumulator() *StreamTokenAccumulator {
	return &StreamTokenAccumulator{}
}

// ProcessStreamChunk processes a streaming chunk from Cohere.
// Cohere v2 streaming uses "data: {json}\n\n" SSE format.
func (p *CohereProvider) ProcessStreamChunk(chunk []byte, acc *StreamTokenAccumulator) {
	chunkStr := string(chunk)

	if !strings.HasPrefix(chunkStr, "data: ") || strings.Contains(chunkStr, "[DONE]") {
		return
	}

	jsonStr := strings.TrimPrefix(chunkStr, "data: ")
	jsonStr = strings.TrimSpace(jsonStr)

	var chunkData map[string]interface{}
	if err := json.Unmarshal([]byte(jsonStr), &chunkData); err != nil {
		return
	}

	// Check event type
	eventType, _ := chunkData["type"].(string)

	if eventType == "message-end" {
		// Extract usage from the final message-end event
		if usage, ok := chunkData["usage"].(map[string]interface{}); ok {
			if billedUnits, ok := usage["billed_units"].(map[string]interface{}); ok {
				if it, ok := billedUnits["input_tokens"].(float64); ok {
					acc.InputTokens = uint32(it)
				}
				if ot, ok := billedUnits["output_tokens"].(float64); ok {
					acc.OutputTokens = uint32(ot)
				}
			}
		}
		acc.Complete = true
	}

	// Extract model from message-start
	if eventType == "message-start" {
		if msg, ok := chunkData["message"].(map[string]interface{}); ok {
			if model, ok := msg["model"].(string); ok {
				acc.Model = model
			}
		}
	}
}

// IsStreamComplete checks if the stream is complete.
func (p *CohereProvider) IsStreamComplete(chunk []byte) bool {
	return bytes.Contains(chunk, []byte("\"type\":\"message-end\""))
}

// NeedsStreamBodyModification returns false for Cohere.
func (p *CohereProvider) NeedsStreamBodyModification() bool { return false }

// ModifyStreamRequestBody is a no-op for Cohere.
func (p *CohereProvider) ModifyStreamRequestBody(body []byte) ([]byte, error) {
	return body, nil
}

// ExtractErrorCode extracts the error code from a Cohere error response.
func (p *CohereProvider) ExtractErrorCode(statusCode int, body []byte) string {
	var errResp struct {
		Message string `json:"message"`
		Code    string `json:"code"`
	}
	if err := json.Unmarshal(body, &errResp); err != nil {
		return "unknown_error"
	}
	if errResp.Code != "" {
		return errResp.Code
	}
	return "unknown_error"
}

// ExtractPromptContent extracts the prompt for hashing/logging.
func (p *CohereProvider) ExtractPromptContent(body []byte) string {
	var req struct {
		Messages []interface{} `json:"messages"`
		Message  string        `json:"message"`
	}
	if err := json.Unmarshal(body, &req); err != nil {
		return ""
	}

	// Cohere v2 uses messages array
	if len(req.Messages) > 0 {
		data, _ := json.Marshal(req.Messages)
		return string(data)
	}

	// Cohere v1 uses single message field
	return req.Message
}

// ExtractCompletionContent extracts the completion text from a response.
func (p *CohereProvider) ExtractCompletionContent(body []byte) string {
	// Cohere v2 chat response
	var resp struct {
		Message struct {
			Content []struct {
				Type string `json:"type"`
				Text string `json:"text"`
			} `json:"content"`
		} `json:"message"`
		Text string `json:"text"` // v1 fallback
	}
	if err := json.Unmarshal(body, &resp); err != nil {
		return ""
	}

	// v2 format
	for _, block := range resp.Message.Content {
		if block.Type == "text" {
			return block.Text
		}
	}

	// v1 fallback
	return resp.Text
}

// NormalizeModelName normalizes Cohere model names.
func (p *CohereProvider) NormalizeModelName(model string) string {
	return model
}
