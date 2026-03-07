package proxy

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"

	"github.com/preto-ai/preto-proxy/internal/config"
)

// AnthropicProvider implements the Provider interface for Anthropic
type AnthropicProvider struct {
	baseURL           *url.URL
	httpClient        *http.Client
	defaultAPIVersion string
}

// NewAnthropicProvider creates a new Anthropic provider
func NewAnthropicProvider(baseURL string, cfg config.AnthropicConfig) (*AnthropicProvider, error) {
	u, err := url.Parse(baseURL)
	if err != nil {
		return nil, fmt.Errorf("invalid base URL: %w", err)
	}

	// Create provider-specific HTTP client with Anthropic timeouts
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

	return &AnthropicProvider{
		baseURL:           u,
		httpClient:        client,
		defaultAPIVersion: cfg.DefaultAPIVersion,
	}, nil
}

// Name returns the provider name
func (p *AnthropicProvider) Name() string {
	return "anthropic"
}

// BaseURL returns the provider's base URL
func (p *AnthropicProvider) BaseURL() *url.URL {
	return p.baseURL
}

// HTTPClient returns the provider's HTTP client
func (p *AnthropicProvider) HTTPClient() *http.Client {
	return p.httpClient
}

// RewritePath rewrites the proxy path to the upstream path
// Input:  "/v1/anthropic/messages"
// Output: "/v1/messages"
func (p *AnthropicProvider) RewritePath(proxyPath string) string {
	return strings.TrimPrefix(proxyPath, "/v1/anthropic")
}

// AuthHeaderName returns the auth header name for Anthropic
func (p *AnthropicProvider) AuthHeaderName() string {
	return "x-api-key"
}

// CustomerAuthHeaderName returns the auth header name customers use
func (p *AnthropicProvider) CustomerAuthHeaderName() string {
	return "x-api-key"
}

// FormatAuthHeader formats the API key (no Bearer prefix for Anthropic)
func (p *AnthropicProvider) FormatAuthHeader(apiKey string) string {
	return apiKey // No "Bearer" prefix
}

// InjectRequiredHeaders injects required Anthropic headers
func (p *AnthropicProvider) InjectRequiredHeaders(req *http.Request) {
	// Anthropic requires the anthropic-version header
	if req.Header.Get("anthropic-version") == "" {
		req.Header.Set("anthropic-version", p.defaultAPIVersion)
	}
}

// ShouldStream checks if the request is a streaming request
func (p *AnthropicProvider) ShouldStream(r *http.Request) bool {
	// Only POST requests can be streaming
	if r.Method != http.MethodPost {
		return false
	}

	// Parse request body to check for "stream": true
	body, err := io.ReadAll(r.Body)
	if err != nil {
		return false
	}

	// Restore body for later reads
	r.Body = io.NopCloser(bytes.NewReader(body))

	var req map[string]interface{}
	if err := json.Unmarshal(body, &req); err != nil {
		return false
	}

	stream, ok := req["stream"].(bool)
	return ok && stream
}

// ExtractRequestModel extracts the model name from the request body
func (p *AnthropicProvider) ExtractRequestModel(body []byte) string {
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
func (p *AnthropicProvider) ExtractUsage(statusCode int, body []byte) TokenUsage {
	if statusCode < 200 || statusCode >= 300 {
		return TokenUsage{}
	}

	var resp struct {
		Model string `json:"model"`
		Usage struct {
			InputTokens  uint32 `json:"input_tokens"`  // Different from OpenAI
			OutputTokens uint32 `json:"output_tokens"` // Different from OpenAI
		} `json:"usage"`
	}

	if err := json.Unmarshal(body, &resp); err != nil {
		return TokenUsage{}
	}

	return TokenUsage{
		InputTokens:  resp.Usage.InputTokens,
		OutputTokens: resp.Usage.OutputTokens,
		TotalTokens:  resp.Usage.InputTokens + resp.Usage.OutputTokens, // Calculate (no total field)
		Model:        resp.Model,
	}
}

// NewStreamAccumulator creates a new stream token accumulator
func (p *AnthropicProvider) NewStreamAccumulator() *StreamTokenAccumulator {
	return &StreamTokenAccumulator{}
}

// ProcessStreamChunk processes a streaming chunk and updates the accumulator
// Anthropic uses named SSE events: "event: {type}\ndata: {json}\n\n"
func (p *AnthropicProvider) ProcessStreamChunk(chunk []byte, acc *StreamTokenAccumulator) {
	lines := bytes.Split(chunk, []byte("\n"))
	var eventType string
	var dataJSON []byte

	// Parse event type and data from SSE format
	for _, line := range lines {
		if bytes.HasPrefix(line, []byte("event: ")) {
			eventType = string(bytes.TrimPrefix(line, []byte("event: ")))
		}
		if bytes.HasPrefix(line, []byte("data: ")) {
			dataJSON = bytes.TrimPrefix(line, []byte("data: "))
		}
	}

	if len(dataJSON) == 0 {
		return
	}

	switch eventType {
	case "message_start":
		// Extract input tokens from message_start event
		var data struct {
			Message struct {
				Usage struct {
					InputTokens uint32 `json:"input_tokens"`
				} `json:"usage"`
				Model string `json:"model"`
			} `json:"message"`
		}
		if err := json.Unmarshal(dataJSON, &data); err == nil {
			acc.InputTokens = data.Message.Usage.InputTokens
			acc.Model = data.Message.Model
		}

	case "message_delta":
		// Extract output tokens from message_delta event
		var data struct {
			Usage struct {
				OutputTokens uint32 `json:"output_tokens"`
			} `json:"usage"`
		}
		if err := json.Unmarshal(dataJSON, &data); err == nil {
			acc.OutputTokens = data.Usage.OutputTokens
		}

	case "message_stop":
		// Stream is complete
		acc.Complete = true

	case "error":
		// Handle mid-stream errors (Gap 7)
		var data struct {
			Error struct {
				Type    string `json:"type"`
				Message string `json:"message"`
			} `json:"error"`
		}
		if err := json.Unmarshal(dataJSON, &data); err == nil {
			acc.Complete = true
			acc.Error = &StreamError{
				Type:    data.Error.Type,
				Message: data.Error.Message,
			}
		}

	case "ping":
		// Ignore ping events (keep-alive)
	}
}

// IsStreamComplete checks if the stream is complete
func (p *AnthropicProvider) IsStreamComplete(chunk []byte) bool {
	return bytes.Contains(chunk, []byte("event: message_stop"))
}

// NeedsStreamBodyModification returns false - Anthropic always includes usage
func (p *AnthropicProvider) NeedsStreamBodyModification() bool {
	return false // Anthropic doesn't need stream_options injection
}

// ModifyStreamRequestBody is a no-op for Anthropic
func (p *AnthropicProvider) ModifyStreamRequestBody(body []byte) ([]byte, error) {
	return body, nil // No modification needed
}

// ExtractErrorCode extracts the error code from an error response
func (p *AnthropicProvider) ExtractErrorCode(statusCode int, body []byte) string {
	var errResp struct {
		Error struct {
			Type    string `json:"type"`
			Message string `json:"message"`
		} `json:"error"`
	}

	if err := json.Unmarshal(body, &errResp); err != nil {
		return "unknown_error"
	}

	if errResp.Error.Type != "" {
		return errResp.Error.Type
	}

	return "unknown_error"
}

// ExtractPromptContent extracts the prompt for hashing/logging
// Anthropic has both system (top-level) and messages fields
func (p *AnthropicProvider) ExtractPromptContent(body []byte) string {
	var req struct {
		System   string        `json:"system"`
		Messages []interface{} `json:"messages"`
	}

	if err := json.Unmarshal(body, &req); err != nil {
		return ""
	}

	// Concatenate system + messages for cross-provider hashing
	var parts []string

	if req.System != "" {
		parts = append(parts, "system:"+req.System)
	}

	if len(req.Messages) > 0 {
		msgsJSON, _ := json.Marshal(req.Messages)
		parts = append(parts, "messages:"+string(msgsJSON))
	}

	return strings.Join(parts, "|")
}

// ExtractCompletionContent extracts the completion text from a response
// Anthropic returns content as an array of content blocks
func (p *AnthropicProvider) ExtractCompletionContent(body []byte) string {
	var resp struct {
		Content []struct {
			Type string `json:"type"`
			Text string `json:"text"`
		} `json:"content"`
	}

	if err := json.Unmarshal(body, &resp); err != nil {
		return ""
	}

	var texts []string
	for _, block := range resp.Content {
		if block.Type == "text" {
			texts = append(texts, block.Text)
		}
	}

	return strings.Join(texts, "")
}

// NormalizeModelName normalizes Anthropic model names
// Strips date suffixes: claude-sonnet-4-5-20250929 → claude-sonnet-4-5
func (p *AnthropicProvider) NormalizeModelName(model string) string {
	// Exact match first
	normalizations := map[string]string{
		"claude-opus-4-5":           "claude-opus-4-5",
		"claude-opus-4-6":           "claude-opus-4-6",
		"claude-sonnet-4-5-20250929": "claude-sonnet-4-5",
		"claude-sonnet-4-20250514":   "claude-sonnet-4",
		"claude-haiku-4-5-20251001":  "claude-haiku-4-5",
		"claude-haiku-3-5-20241022":  "claude-haiku-3-5",
		"claude-3-haiku-20240307":    "claude-3-haiku",
	}

	if normalized, ok := normalizations[model]; ok {
		return normalized
	}

	// Fallback: strip -YYYYMMDD suffix via regex (Gap 8)
	re := regexp.MustCompile(`-\d{8}$`)
	return re.ReplaceAllString(model, "")
}
