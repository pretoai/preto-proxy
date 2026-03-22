package proxy

import (
	"testing"
	"time"

	"github.com/preto-ai/preto-proxy/internal/config"
)

func newTestDeepgramProvider(t *testing.T) *DeepgramProvider {
	t.Helper()
	cfg := config.DeepgramConfig{
		Timeout: config.TimeoutConfig{
			Connect: 5 * time.Second,
			Read:    30 * time.Second,
		},
		MaxIdleConns:    10,
		MaxConnsPerHost: 10,
		IdleConnTimeout: 90 * time.Second,
	}
	p, err := NewDeepgramProvider("", cfg)
	if err != nil {
		t.Fatalf("NewDeepgramProvider: %v", err)
	}
	return p
}

func TestDeepgramProvider_Name(t *testing.T) {
	p := newTestDeepgramProvider(t)
	if got := p.Name(); got != "deepgram" {
		t.Errorf("Name() = %q, want %q", got, "deepgram")
	}
}

func TestDeepgramProvider_DefaultBaseURL(t *testing.T) {
	p := newTestDeepgramProvider(t)
	if got := p.BaseURL().String(); got != "https://api.deepgram.com" {
		t.Errorf("BaseURL() = %q, want %q", got, "https://api.deepgram.com")
	}
}

func TestDeepgramProvider_CustomBaseURL(t *testing.T) {
	cfg := config.DeepgramConfig{
		Timeout:         config.TimeoutConfig{Read: 5 * time.Second},
		MaxIdleConns:    5,
		MaxConnsPerHost: 5,
		IdleConnTimeout: 30 * time.Second,
	}
	p, err := NewDeepgramProvider("https://custom.deepgram.com", cfg)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got := p.BaseURL().String(); got != "https://custom.deepgram.com" {
		t.Errorf("BaseURL() = %q, want custom URL", got)
	}
}

func TestDeepgramProvider_RewritePath(t *testing.T) {
	p := newTestDeepgramProvider(t)
	tests := []struct {
		input, want string
	}{
		{"/v1/deepgram/v1/speak", "/v1/speak"},
		{"/v1/deepgram/v1/models", "/v1/models"},
		{"/v1/speak", "/v1/speak"}, // no prefix to strip
	}
	for _, tt := range tests {
		if got := p.RewritePath(tt.input); got != tt.want {
			t.Errorf("RewritePath(%q) = %q, want %q", tt.input, got, tt.want)
		}
	}
}

func TestDeepgramProvider_AuthHeaders(t *testing.T) {
	p := newTestDeepgramProvider(t)

	if got := p.AuthHeaderName(); got != "Authorization" {
		t.Errorf("AuthHeaderName() = %q, want %q", got, "Authorization")
	}
	if got := p.CustomerAuthHeaderName(); got != "Authorization" {
		t.Errorf("CustomerAuthHeaderName() = %q, want %q", got, "Authorization")
	}
	// Deepgram uses "Token" prefix
	if got := p.FormatAuthHeader("my-key"); got != "Token my-key" {
		t.Errorf("FormatAuthHeader('my-key') = %q, want %q", got, "Token my-key")
	}
}

func TestDeepgramProvider_ShouldStream(t *testing.T) {
	p := newTestDeepgramProvider(t)
	if got := p.ShouldStream([]byte(`{"text":"hello"}`)); got != false {
		t.Error("ShouldStream() should return false for TTS")
	}
}

func TestDeepgramProvider_ExtractRequestModel(t *testing.T) {
	p := newTestDeepgramProvider(t)
	tests := []struct {
		body string
		want string
	}{
		{`{"model":"aura-2","text":"hello"}`, "aura-2"},
		{`{"text":"hello"}`, ""},
		{`{"model":123}`, ""}, // model is not a string
		{`invalid json`, ""},
	}
	for _, tt := range tests {
		if got := p.ExtractRequestModel([]byte(tt.body)); got != tt.want {
			t.Errorf("ExtractRequestModel(%q) = %q, want %q", tt.body, got, tt.want)
		}
	}
}

func TestDeepgramProvider_ExtractUsage_ReturnsZero(t *testing.T) {
	p := newTestDeepgramProvider(t)
	usage := p.ExtractUsage(200, []byte("binary audio data"))
	if usage.InputTokens != 0 || usage.OutputTokens != 0 {
		t.Errorf("ExtractUsage should return zero tokens, got %+v", usage)
	}
}

func TestDeepgramProvider_ExtractErrorCode(t *testing.T) {
	p := newTestDeepgramProvider(t)
	tests := []struct {
		body string
		want string
	}{
		{`{"err_code":"INVALID_AUTH","err_msg":"bad key"}`, "INVALID_AUTH"},
		{`{"err_msg":"something went wrong"}`, "unknown_error"},
		{`not json`, "unknown_error"},
	}
	for _, tt := range tests {
		if got := p.ExtractErrorCode(400, []byte(tt.body)); got != tt.want {
			t.Errorf("ExtractErrorCode(%q) = %q, want %q", tt.body, got, tt.want)
		}
	}
}

func TestDeepgramProvider_ExtractPromptContent(t *testing.T) {
	p := newTestDeepgramProvider(t)
	body := `{"text":"Good morning!"}`
	if got := p.ExtractPromptContent([]byte(body)); got != "Good morning!" {
		t.Errorf("ExtractPromptContent got %q", got)
	}
}

func TestDeepgramProvider_CompletionContent_Empty(t *testing.T) {
	p := newTestDeepgramProvider(t)
	if got := p.ExtractCompletionContent([]byte("audio bytes")); got != "" {
		t.Errorf("ExtractCompletionContent should be empty for TTS, got %q", got)
	}
}

// --- CharacterBillingProvider tests ---

func TestDeepgramProvider_IsCharacterBased(t *testing.T) {
	p := newTestDeepgramProvider(t)
	if got := p.IsCharacterBased("/v1/speak"); got != true {
		t.Error("IsCharacterBased should return true")
	}
}

func TestDeepgramProvider_ExtractCharacterCount(t *testing.T) {
	p := newTestDeepgramProvider(t)
	tests := []struct {
		body string
		want int
	}{
		{`{"text":"hello"}`, 5},
		{`{"text":"Hello, World! 🌍"}`, 15},
		{`{"text":"日本語テスト"}`, 6},
		{`{"text":""}`, 0},
		{`{"model":"aura-2"}`, 0},
		{`invalid json`, 0},
	}
	for _, tt := range tests {
		if got := p.ExtractCharacterCount([]byte(tt.body)); got != tt.want {
			t.Errorf("ExtractCharacterCount(%q) = %d, want %d", tt.body, got, tt.want)
		}
	}
}

func TestDeepgramProvider_BillingDimension(t *testing.T) {
	p := newTestDeepgramProvider(t)
	if got := p.BillingDimension(); got != "characters" {
		t.Errorf("BillingDimension() = %q, want %q", got, "characters")
	}
}

func TestDeepgramProvider_NormalizeModelName(t *testing.T) {
	p := newTestDeepgramProvider(t)
	if got := p.NormalizeModelName("aura-2"); got != "aura-2" {
		t.Errorf("NormalizeModelName should return as-is, got %q", got)
	}
}
