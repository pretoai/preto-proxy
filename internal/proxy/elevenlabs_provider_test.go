package proxy

import (
	"testing"
	"time"

	"github.com/preto-ai/preto-proxy/internal/config"
)

func newTestElevenLabsProvider(t *testing.T) *ElevenLabsProvider {
	t.Helper()
	cfg := config.ElevenLabsConfig{
		Timeout: config.TimeoutConfig{
			Connect: 5 * time.Second,
			Read:    30 * time.Second,
		},
		MaxIdleConns:    10,
		MaxConnsPerHost: 10,
		IdleConnTimeout: 90 * time.Second,
	}
	p, err := NewElevenLabsProvider("", cfg)
	if err != nil {
		t.Fatalf("NewElevenLabsProvider: %v", err)
	}
	return p
}

func TestElevenLabsProvider_Name(t *testing.T) {
	p := newTestElevenLabsProvider(t)
	if got := p.Name(); got != "elevenlabs" {
		t.Errorf("Name() = %q, want %q", got, "elevenlabs")
	}
}

func TestElevenLabsProvider_DefaultBaseURL(t *testing.T) {
	p := newTestElevenLabsProvider(t)
	if got := p.BaseURL().String(); got != "https://api.elevenlabs.io" {
		t.Errorf("BaseURL() = %q, want %q", got, "https://api.elevenlabs.io")
	}
}

func TestElevenLabsProvider_CustomBaseURL(t *testing.T) {
	cfg := config.ElevenLabsConfig{
		Timeout:         config.TimeoutConfig{Read: 5 * time.Second},
		MaxIdleConns:    5,
		MaxConnsPerHost: 5,
		IdleConnTimeout: 30 * time.Second,
	}
	p, err := NewElevenLabsProvider("https://custom.elevenlabs.io", cfg)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got := p.BaseURL().String(); got != "https://custom.elevenlabs.io" {
		t.Errorf("BaseURL() = %q, want custom URL", got)
	}
}

func TestElevenLabsProvider_RewritePath(t *testing.T) {
	p := newTestElevenLabsProvider(t)
	tests := []struct {
		input, want string
	}{
		{"/v1/elevenlabs/v1/text-to-speech/abc123", "/v1/text-to-speech/abc123"},
		{"/v1/elevenlabs/v1/models", "/v1/models"},
		{"/v1/text-to-speech/abc123", "/v1/text-to-speech/abc123"}, // no prefix to strip
	}
	for _, tt := range tests {
		if got := p.RewritePath(tt.input); got != tt.want {
			t.Errorf("RewritePath(%q) = %q, want %q", tt.input, got, tt.want)
		}
	}
}

func TestElevenLabsProvider_AuthHeaders(t *testing.T) {
	p := newTestElevenLabsProvider(t)

	if got := p.AuthHeaderName(); got != "xi-api-key" {
		t.Errorf("AuthHeaderName() = %q, want %q", got, "xi-api-key")
	}
	if got := p.CustomerAuthHeaderName(); got != "xi-api-key" {
		t.Errorf("CustomerAuthHeaderName() = %q, want %q", got, "xi-api-key")
	}
	// No Bearer prefix
	if got := p.FormatAuthHeader("my-key"); got != "my-key" {
		t.Errorf("FormatAuthHeader('my-key') = %q, want %q", got, "my-key")
	}
}

func TestElevenLabsProvider_ShouldStream(t *testing.T) {
	p := newTestElevenLabsProvider(t)
	if got := p.ShouldStream([]byte(`{"text":"hello"}`)); got != false {
		t.Error("ShouldStream() should return false for TTS")
	}
}

func TestElevenLabsProvider_ExtractRequestModel(t *testing.T) {
	p := newTestElevenLabsProvider(t)
	tests := []struct {
		body string
		want string
	}{
		{`{"model_id":"eleven_multilingual_v2","text":"hello"}`, "eleven_multilingual_v2"},
		{`{"text":"hello"}`, ""},
		{`invalid json`, ""},
	}
	for _, tt := range tests {
		if got := p.ExtractRequestModel([]byte(tt.body)); got != tt.want {
			t.Errorf("ExtractRequestModel(%q) = %q, want %q", tt.body, got, tt.want)
		}
	}
}

func TestElevenLabsProvider_ExtractUsage_ReturnsZero(t *testing.T) {
	p := newTestElevenLabsProvider(t)
	usage := p.ExtractUsage(200, []byte("binary audio data"))
	if usage.InputTokens != 0 || usage.OutputTokens != 0 {
		t.Errorf("ExtractUsage should return zero tokens, got %+v", usage)
	}
}

func TestElevenLabsProvider_ExtractErrorCode(t *testing.T) {
	p := newTestElevenLabsProvider(t)
	tests := []struct {
		body string
		want string
	}{
		{`{"detail":{"status":"invalid_api_key","message":"bad key"}}`, "invalid_api_key"},
		{`{"detail":{"message":"something went wrong"}}`, "unknown_error"},
		{`not json`, "unknown_error"},
	}
	for _, tt := range tests {
		if got := p.ExtractErrorCode(400, []byte(tt.body)); got != tt.want {
			t.Errorf("ExtractErrorCode(%q) = %q, want %q", tt.body, got, tt.want)
		}
	}
}

func TestElevenLabsProvider_ExtractPromptContent(t *testing.T) {
	p := newTestElevenLabsProvider(t)
	body := `{"text":"Hello, how are you?"}`
	if got := p.ExtractPromptContent([]byte(body)); got != "Hello, how are you?" {
		t.Errorf("ExtractPromptContent got %q", got)
	}
}

func TestElevenLabsProvider_CompletionContent_Empty(t *testing.T) {
	p := newTestElevenLabsProvider(t)
	if got := p.ExtractCompletionContent([]byte("audio bytes")); got != "" {
		t.Errorf("ExtractCompletionContent should be empty for TTS, got %q", got)
	}
}

// --- CharacterBillingProvider tests ---

func TestElevenLabsProvider_IsCharacterBased(t *testing.T) {
	p := newTestElevenLabsProvider(t)
	// All ElevenLabs endpoints are character-based
	if got := p.IsCharacterBased("/v1/text-to-speech/abc123"); got != true {
		t.Error("IsCharacterBased should return true")
	}
}

func TestElevenLabsProvider_ExtractCharacterCount(t *testing.T) {
	p := newTestElevenLabsProvider(t)
	tests := []struct {
		body string
		want int
	}{
		{`{"text":"hello"}`, 5},
		{`{"text":"Hello, World! 🌍"}`, 15},                                          // emoji = 1 rune
		{`{"text":"日本語テスト"}`, 6},                                                      // CJK characters
		{`{"text":""}`, 0},                                                            // empty
		{`{"model_id":"eleven_multilingual_v2"}`, 0},                                  // no text field
		{`invalid json`, 0},                                                           // bad JSON
	}
	for _, tt := range tests {
		if got := p.ExtractCharacterCount([]byte(tt.body)); got != tt.want {
			t.Errorf("ExtractCharacterCount(%q) = %d, want %d", tt.body, got, tt.want)
		}
	}
}

func TestElevenLabsProvider_BillingDimension(t *testing.T) {
	p := newTestElevenLabsProvider(t)
	if got := p.BillingDimension(); got != "characters" {
		t.Errorf("BillingDimension() = %q, want %q", got, "characters")
	}
}

func TestElevenLabsProvider_NormalizeModelName(t *testing.T) {
	p := newTestElevenLabsProvider(t)
	if got := p.NormalizeModelName("eleven_multilingual_v2"); got != "eleven_multilingual_v2" {
		t.Errorf("NormalizeModelName should return as-is, got %q", got)
	}
}
