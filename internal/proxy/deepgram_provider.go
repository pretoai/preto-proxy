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

// DeepgramProvider implements the Provider and CharacterBillingProvider interfaces
type DeepgramProvider struct {
	baseURL    *url.URL
	httpClient *http.Client
}

// NewDeepgramProvider creates a new Deepgram provider
func NewDeepgramProvider(baseURL string, cfg config.DeepgramConfig) (*DeepgramProvider, error) {
	if baseURL == "" {
		baseURL = "https://api.deepgram.com"
	}
	u, err := url.Parse(baseURL)
	if err != nil {
		return nil, fmt.Errorf("invalid base URL: %w", err)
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

	return &DeepgramProvider{
		baseURL:    u,
		httpClient: client,
	}, nil
}

func (p *DeepgramProvider) Name() string              { return "deepgram" }
func (p *DeepgramProvider) BaseURL() *url.URL          { return p.baseURL }
func (p *DeepgramProvider) HTTPClient() *http.Client   { return p.httpClient }

// RewritePath strips /v1/deepgram prefix
func (p *DeepgramProvider) RewritePath(proxyPath string) string {
	return strings.TrimPrefix(proxyPath, "/v1/deepgram")
}

// AuthHeaderName returns Authorization
func (p *DeepgramProvider) AuthHeaderName() string { return "Authorization" }

// CustomerAuthHeaderName returns Authorization
func (p *DeepgramProvider) CustomerAuthHeaderName() string { return "Authorization" }

// FormatAuthHeader uses Deepgram's "Token" prefix
func (p *DeepgramProvider) FormatAuthHeader(apiKey string) string {
	return "Token " + apiKey
}

// InjectRequiredHeaders adds no extra headers
func (p *DeepgramProvider) InjectRequiredHeaders(req *http.Request) {}

// ShouldStream returns false — TTS returns binary audio
func (p *DeepgramProvider) ShouldStream(body []byte) bool { return false }

// ExtractRequestModel extracts "model" from request body
func (p *DeepgramProvider) ExtractRequestModel(body []byte) string {
	var req map[string]interface{}
	if err := json.Unmarshal(body, &req); err != nil {
		return ""
	}
	if model, ok := req["model"].(string); ok {
		return model
	}
	return ""
}

// ExtractUsage returns zero tokens — TTS uses character billing
func (p *DeepgramProvider) ExtractUsage(statusCode int, body []byte) TokenUsage {
	return TokenUsage{}
}

// Streaming methods — TTS is non-streaming
func (p *DeepgramProvider) NewStreamAccumulator() *StreamTokenAccumulator {
	return &StreamTokenAccumulator{}
}
func (p *DeepgramProvider) ProcessStreamChunk(chunk []byte, acc *StreamTokenAccumulator) {}
func (p *DeepgramProvider) IsStreamComplete(chunk []byte) bool                           { return false }
func (p *DeepgramProvider) NeedsStreamBodyModification() bool                            { return false }
func (p *DeepgramProvider) ModifyStreamRequestBody(body []byte) ([]byte, error) {
	return body, nil
}

// ExtractErrorCode extracts error info
func (p *DeepgramProvider) ExtractErrorCode(statusCode int, body []byte) string {
	var errResp struct {
		ErrCode string `json:"err_code"`
		ErrMsg  string `json:"err_msg"`
	}
	if err := json.Unmarshal(body, &errResp); err != nil {
		return "unknown_error"
	}
	if errResp.ErrCode != "" {
		return errResp.ErrCode
	}
	return "unknown_error"
}

// ExtractPromptContent extracts the text for hashing
func (p *DeepgramProvider) ExtractPromptContent(body []byte) string {
	var req struct {
		Text string `json:"text"`
	}
	if err := json.Unmarshal(body, &req); err != nil {
		return ""
	}
	return req.Text
}

// ExtractCompletionContent returns empty — TTS produces audio
func (p *DeepgramProvider) ExtractCompletionContent(body []byte) string { return "" }

// NormalizeModelName returns model as-is
func (p *DeepgramProvider) NormalizeModelName(model string) string { return model }

// --- CharacterBillingProvider implementation ---

// IsCharacterBased returns true for all Deepgram TTS endpoints
func (p *DeepgramProvider) IsCharacterBased(endpoint string) bool { return true }

// ExtractCharacterCount counts runes in the "text" field
func (p *DeepgramProvider) ExtractCharacterCount(reqBody []byte) int {
	var req struct {
		Text string `json:"text"`
	}
	if err := json.Unmarshal(reqBody, &req); err != nil {
		return 0
	}
	return len([]rune(req.Text))
}

// BillingDimension returns "characters"
func (p *DeepgramProvider) BillingDimension() string { return "characters" }
