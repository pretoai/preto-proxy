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

// VertexAIProvider implements the Provider interface for Google Vertex AI.
//
// Vertex AI uses regional endpoints and OAuth2 Bearer authentication.
// When the OpenAI-compatible endpoint is used (e.g. via google-genai),
// request/response formats match OpenAI. This provider handles both
// the native and OpenAI-compatible formats.
type VertexAIProvider struct {
	name       string
	baseURL    *url.URL
	region     string
	project    string
	httpClient *http.Client
}

// NewVertexAIProvider creates a new Vertex AI provider.
func NewVertexAIProvider(region, project string) (*VertexAIProvider, error) {
	if region == "" {
		region = "us-central1"
	}

	baseURLStr := "https://" + region + "-aiplatform.googleapis.com"
	u, err := url.Parse(baseURLStr)
	if err != nil {
		return nil, fmt.Errorf("invalid Vertex AI base URL: %w", err)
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

	return &VertexAIProvider{
		name:       "vertexai",
		baseURL:    u,
		region:     region,
		project:    project,
		httpClient: client,
	}, nil
}

// Name returns the provider name.
func (p *VertexAIProvider) Name() string { return p.name }

// BaseURL returns the Vertex AI regional endpoint URL.
func (p *VertexAIProvider) BaseURL() *url.URL { return p.baseURL }

// HTTPClient returns the provider's HTTP client.
func (p *VertexAIProvider) HTTPClient() *http.Client { return p.httpClient }

// RewritePath rewrites the proxy path for Vertex AI.
// Input:  "/v1/vertexai/chat/completions"
// Output: "/v1/projects/{project}/locations/{region}/publishers/google/models/gemini-pro:generateContent"
//
// For the OpenAI-compatible endpoint, we strip the provider prefix.
func (p *VertexAIProvider) RewritePath(proxyPath string) string {
	path := strings.TrimPrefix(proxyPath, "/v1/vertexai")
	return "/v1" + path
}

// AuthHeaderName returns the auth header name for Vertex AI (OAuth2 Bearer).
func (p *VertexAIProvider) AuthHeaderName() string { return "Authorization" }

// FormatAuthHeader formats the OAuth2 token with Bearer prefix.
func (p *VertexAIProvider) FormatAuthHeader(token string) string { return "Bearer " + token }

// CustomerAuthHeaderName returns the header customers use to pass their Vertex AI token.
func (p *VertexAIProvider) CustomerAuthHeaderName() string { return "X-Vertex-Api-Key" }

// InjectRequiredHeaders is a no-op for Vertex AI.
func (p *VertexAIProvider) InjectRequiredHeaders(req *http.Request) {}

// ShouldStream checks if the request body has "stream": true.
func (p *VertexAIProvider) ShouldStream(body []byte) bool {
	var parsed map[string]interface{}
	if err := json.Unmarshal(body, &parsed); err != nil {
		return false
	}
	stream, _ := parsed["stream"].(bool)
	return stream
}

// ExtractRequestModel extracts the model name from the request body.
func (p *VertexAIProvider) ExtractRequestModel(body []byte) string {
	var parsed map[string]interface{}
	if err := json.Unmarshal(body, &parsed); err != nil {
		return ""
	}
	model, _ := parsed["model"].(string)
	return model
}

// ExtractUsage extracts token usage from a non-streaming response.
// Vertex AI's OpenAI-compatible endpoint uses the same format as OpenAI.
func (p *VertexAIProvider) ExtractUsage(statusCode int, body []byte) TokenUsage {
	if statusCode < 200 || statusCode >= 300 {
		return TokenUsage{}
	}

	var resp struct {
		Usage struct {
			PromptTokens     uint32 `json:"prompt_tokens"`
			CompletionTokens uint32 `json:"completion_tokens"`
			TotalTokens      uint32 `json:"total_tokens"`
		} `json:"usage"`
		Model string `json:"model"`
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

// ExtractErrorCode extracts the error code from an error response.
func (p *VertexAIProvider) ExtractErrorCode(statusCode int, body []byte) string {
	var resp struct {
		Error struct {
			Code    string `json:"code"`
			Status  string `json:"status"`
			Message string `json:"message"`
		} `json:"error"`
	}
	if err := json.Unmarshal(body, &resp); err != nil {
		return "unknown_error"
	}
	if resp.Error.Code != "" {
		return resp.Error.Code
	}
	if resp.Error.Status != "" {
		return resp.Error.Status
	}
	return "unknown_error"
}

// ExtractPromptContent extracts the prompt for hashing/logging.
func (p *VertexAIProvider) ExtractPromptContent(body []byte) string {
	var req struct {
		Messages []interface{} `json:"messages"`
	}
	if err := json.Unmarshal(body, &req); err != nil {
		return ""
	}
	data, _ := json.Marshal(req.Messages)
	return string(data)
}

// ExtractCompletionContent extracts the completion text from a response.
func (p *VertexAIProvider) ExtractCompletionContent(body []byte) string {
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

// NormalizeModelName normalizes Vertex AI model names.
func (p *VertexAIProvider) NormalizeModelName(model string) string { return model }

// NewStreamAccumulator creates a new stream token accumulator.
func (p *VertexAIProvider) NewStreamAccumulator() *StreamTokenAccumulator {
	return &StreamTokenAccumulator{}
}

// ProcessStreamChunk processes a streaming chunk and updates the accumulator.
// Vertex AI's OpenAI-compatible endpoint uses "data: {json}\n\n" format.
func (p *VertexAIProvider) ProcessStreamChunk(chunk []byte, acc *StreamTokenAccumulator) {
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

	if model, ok := chunkData["model"].(string); ok && acc.Model == "" {
		acc.Model = model
	}

	if usage, ok := chunkData["usage"].(map[string]interface{}); ok {
		if pt, ok := usage["prompt_tokens"].(float64); ok {
			acc.InputTokens = uint32(pt)
		}
		if ct, ok := usage["completion_tokens"].(float64); ok {
			acc.OutputTokens = uint32(ct)
		}
	}
}

// IsStreamComplete checks if the stream is complete.
func (p *VertexAIProvider) IsStreamComplete(chunk []byte) bool {
	return bytes.Contains(chunk, []byte("data: [DONE]"))
}

// NeedsStreamBodyModification returns true — inject stream_options like OpenAI.
func (p *VertexAIProvider) NeedsStreamBodyModification() bool { return true }

// ModifyStreamRequestBody injects stream_options.include_usage for token tracking.
func (p *VertexAIProvider) ModifyStreamRequestBody(body []byte) ([]byte, error) {
	var req map[string]interface{}
	if err := json.Unmarshal(body, &req); err != nil {
		return body, err
	}

	stream, ok := req["stream"].(bool)
	if !ok || !stream {
		return body, nil
	}

	streamOptions, hasStreamOptions := req["stream_options"].(map[string]interface{})
	if hasStreamOptions {
		if streamOptions["include_usage"] == nil {
			streamOptions["include_usage"] = true
		}
	} else {
		req["stream_options"] = map[string]interface{}{
			"include_usage": true,
		}
	}

	return json.Marshal(req)
}
