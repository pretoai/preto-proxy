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

// ElevenLabsProvider implements the Provider and CharacterBillingProvider interfaces
type ElevenLabsProvider struct {
	baseURL    *url.URL
	httpClient *http.Client
}

// NewElevenLabsProvider creates a new ElevenLabs provider
func NewElevenLabsProvider(baseURL string, cfg config.ElevenLabsConfig) (*ElevenLabsProvider, error) {
	if baseURL == "" {
		baseURL = "https://api.elevenlabs.io"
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

	return &ElevenLabsProvider{
		baseURL:    u,
		httpClient: client,
	}, nil
}

func (p *ElevenLabsProvider) Name() string       { return "elevenlabs" }
func (p *ElevenLabsProvider) BaseURL() *url.URL   { return p.baseURL }
func (p *ElevenLabsProvider) HTTPClient() *http.Client { return p.httpClient }

// RewritePath strips /v1/elevenlabs prefix
func (p *ElevenLabsProvider) RewritePath(proxyPath string) string {
	return strings.TrimPrefix(proxyPath, "/v1/elevenlabs")
}

// AuthHeaderName returns the ElevenLabs auth header
func (p *ElevenLabsProvider) AuthHeaderName() string { return "xi-api-key" }

// CustomerAuthHeaderName returns the customer auth header
func (p *ElevenLabsProvider) CustomerAuthHeaderName() string { return "xi-api-key" }

// FormatAuthHeader returns the key directly (no Bearer prefix)
func (p *ElevenLabsProvider) FormatAuthHeader(apiKey string) string { return apiKey }

// InjectRequiredHeaders adds no extra headers
func (p *ElevenLabsProvider) InjectRequiredHeaders(req *http.Request) {}

// ShouldStream returns false — TTS returns binary audio, not SSE
func (p *ElevenLabsProvider) ShouldStream(body []byte) bool { return false }

// ExtractRequestModel extracts model_id from the request body
func (p *ElevenLabsProvider) ExtractRequestModel(body []byte) string {
	var req struct {
		ModelID string `json:"model_id"`
	}
	if err := json.Unmarshal(body, &req); err != nil {
		return ""
	}
	return req.ModelID
}

// ExtractUsage returns zero tokens — TTS uses character billing
func (p *ElevenLabsProvider) ExtractUsage(statusCode int, body []byte) TokenUsage {
	return TokenUsage{}
}

// Streaming methods — TTS is non-streaming (audio binary)
func (p *ElevenLabsProvider) NewStreamAccumulator() *StreamTokenAccumulator {
	return &StreamTokenAccumulator{}
}
func (p *ElevenLabsProvider) ProcessStreamChunk(chunk []byte, acc *StreamTokenAccumulator) {}
func (p *ElevenLabsProvider) IsStreamComplete(chunk []byte) bool                           { return false }
func (p *ElevenLabsProvider) NeedsStreamBodyModification() bool                            { return false }
func (p *ElevenLabsProvider) ModifyStreamRequestBody(body []byte) ([]byte, error) {
	return body, nil
}

// ExtractErrorCode extracts error info from ElevenLabs error responses
func (p *ElevenLabsProvider) ExtractErrorCode(statusCode int, body []byte) string {
	var errResp struct {
		Detail struct {
			Status  string `json:"status"`
			Message string `json:"message"`
		} `json:"detail"`
	}
	if err := json.Unmarshal(body, &errResp); err != nil {
		return "unknown_error"
	}
	if errResp.Detail.Status != "" {
		return errResp.Detail.Status
	}
	return "unknown_error"
}

// ExtractPromptContent extracts the text for hashing
func (p *ElevenLabsProvider) ExtractPromptContent(body []byte) string {
	var req struct {
		Text string `json:"text"`
	}
	if err := json.Unmarshal(body, &req); err != nil {
		return ""
	}
	return req.Text
}

// ExtractCompletionContent returns empty — TTS produces audio, not text
func (p *ElevenLabsProvider) ExtractCompletionContent(body []byte) string { return "" }

// NormalizeModelName returns model as-is for ElevenLabs
func (p *ElevenLabsProvider) NormalizeModelName(model string) string { return model }

// --- CharacterBillingProvider implementation ---

// IsCharacterBased returns true for all ElevenLabs endpoints (TTS)
func (p *ElevenLabsProvider) IsCharacterBased(endpoint string) bool { return true }

// ExtractCharacterCount counts runes in the "text" field
func (p *ElevenLabsProvider) ExtractCharacterCount(reqBody []byte) int {
	var req struct {
		Text string `json:"text"`
	}
	if err := json.Unmarshal(reqBody, &req); err != nil {
		return 0
	}
	return len([]rune(req.Text))
}

// BillingDimension returns "characters"
func (p *ElevenLabsProvider) BillingDimension() string { return "characters" }
