package proxy

import (
	"bytes"
	"net/http/httptest"
	"testing"

	"github.com/preto-ai/preto-proxy/internal/config"
)

func TestAnthropicProvider_Name(t *testing.T) {
	provider, _ := newTestAnthropicProvider()

	if got := provider.Name(); got != "anthropic" {
		t.Errorf("expected provider name 'anthropic', got '%s'", got)
	}
}

func TestAnthropicProvider_RewritePath(t *testing.T) {
	provider, _ := newTestAnthropicProvider()

	tests := []struct {
		name     string
		input    string
		expected string
	}{
		{
			name:     "rewrites messages endpoint",
			input:    "/v1/anthropic/messages",
			expected: "/messages",
		},
		{
			name:     "rewrites complete endpoint",
			input:    "/v1/anthropic/complete",
			expected: "/complete",
		},
		{
			name:     "handles nested paths",
			input:    "/v1/anthropic/messages/stream",
			expected: "/messages/stream",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := provider.RewritePath(tt.input)
			if got != tt.expected {
				t.Errorf("RewritePath(%s) = %s, want %s", tt.input, got, tt.expected)
			}
		})
	}
}

func TestAnthropicProvider_AuthHeaderName(t *testing.T) {
	provider, _ := newTestAnthropicProvider()

	if got := provider.AuthHeaderName(); got != "x-api-key" {
		t.Errorf("expected auth header 'x-api-key', got '%s'", got)
	}
}

func TestAnthropicProvider_FormatAuthHeader(t *testing.T) {
	provider, _ := newTestAnthropicProvider()

	tests := []struct {
		name     string
		apiKey   string
		expected string
	}{
		{
			name:     "formats API key without Bearer prefix",
			apiKey:   "sk-ant-123456",
			expected: "sk-ant-123456",
		},
		{
			name:     "does not add prefix",
			apiKey:   "test-key",
			expected: "test-key",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := provider.FormatAuthHeader(tt.apiKey)
			if got != tt.expected {
				t.Errorf("FormatAuthHeader(%s) = %s, want %s", tt.apiKey, got, tt.expected)
			}
		})
	}
}

func TestAnthropicProvider_CustomerAuthHeaderName(t *testing.T) {
	provider, _ := newTestAnthropicProvider()

	if got := provider.CustomerAuthHeaderName(); got != "x-api-key" {
		t.Errorf("expected customer auth header 'x-api-key', got '%s'", got)
	}
}

func TestAnthropicProvider_InjectRequiredHeaders(t *testing.T) {
	provider, _ := newTestAnthropicProvider()

	t.Run("injects default API version when not present", func(t *testing.T) {
		req := httptest.NewRequest("POST", "/v1/messages", nil)

		provider.InjectRequiredHeaders(req)

		if got := req.Header.Get("anthropic-version"); got != "2023-06-01" {
			t.Errorf("expected anthropic-version=2023-06-01, got %s", got)
		}
	})

	t.Run("preserves existing API version", func(t *testing.T) {
		req := httptest.NewRequest("POST", "/v1/messages", nil)
		req.Header.Set("anthropic-version", "2024-01-01")

		provider.InjectRequiredHeaders(req)

		if got := req.Header.Get("anthropic-version"); got != "2024-01-01" {
			t.Errorf("expected anthropic-version=2024-01-01, got %s", got)
		}
	})
}

func TestAnthropicProvider_ShouldStream(t *testing.T) {
	provider, _ := newTestAnthropicProvider()

	tests := []struct {
		name          string
		requestBody   string
		expectedStream bool
	}{
		{
			name:          "detects streaming request",
			requestBody:   `{"model":"claude-3-opus","stream":true}`,
			expectedStream: true,
		},
		{
			name:          "detects non-streaming request",
			requestBody:   `{"model":"claude-3-opus","stream":false}`,
			expectedStream: false,
		},
		{
			name:          "defaults to non-streaming when field missing",
			requestBody:   `{"model":"claude-3-opus"}`,
			expectedStream: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			req := httptest.NewRequest("POST", "/v1/messages", bytes.NewBufferString(tt.requestBody))
			req.Header.Set("Content-Type", "application/json")

			got := provider.ShouldStream(req)
			if got != tt.expectedStream {
				t.Errorf("ShouldStream() = %v, want %v", got, tt.expectedStream)
			}
		})
	}
}

func TestAnthropicProvider_ExtractRequestModel(t *testing.T) {
	provider, _ := newTestAnthropicProvider()

	tests := []struct {
		name     string
		body     string
		expected string
	}{
		{
			name:     "extracts model from request",
			body:     `{"model":"claude-opus-4-5","messages":[]}`,
			expected: "claude-opus-4-5",
		},
		{
			name:     "extracts dated model",
			body:     `{"model":"claude-sonnet-4-5-20250929","messages":[]}`,
			expected: "claude-sonnet-4-5-20250929",
		},
		{
			name:     "returns empty for missing model",
			body:     `{"messages":[]}`,
			expected: "",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := provider.ExtractRequestModel([]byte(tt.body))
			if got != tt.expected {
				t.Errorf("ExtractRequestModel() = %s, want %s", got, tt.expected)
			}
		})
	}
}

func TestAnthropicProvider_ExtractUsage(t *testing.T) {
	provider, _ := newTestAnthropicProvider()

	tests := []struct {
		name               string
		statusCode         int
		body               string
		expectedInput      uint32
		expectedOutput     uint32
		expectedTotal      uint32
	}{
		{
			name:       "extracts usage from successful response",
			statusCode: 200,
			body: `{
				"id": "msg_123",
				"model": "claude-opus-4-5",
				"usage": {
					"input_tokens": 100,
					"output_tokens": 50
				}
			}`,
			expectedInput:  100,
			expectedOutput: 50,
			expectedTotal:  150,
		},
		{
			name:       "handles zero tokens",
			statusCode: 200,
			body: `{
				"id": "msg_123",
				"usage": {
					"input_tokens": 0,
					"output_tokens": 0
				}
			}`,
			expectedInput:  0,
			expectedOutput: 0,
			expectedTotal:  0,
		},
		{
			name:       "returns zero for error response",
			statusCode: 400,
			body:       `{"error":{"type":"invalid_request_error"}}`,
			expectedInput:  0,
			expectedOutput: 0,
			expectedTotal:  0,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			usage := provider.ExtractUsage(tt.statusCode, []byte(tt.body))

			if usage.InputTokens != tt.expectedInput {
				t.Errorf("InputTokens = %d, want %d", usage.InputTokens, tt.expectedInput)
			}
			if usage.OutputTokens != tt.expectedOutput {
				t.Errorf("OutputTokens = %d, want %d", usage.OutputTokens, tt.expectedOutput)
			}
			if usage.TotalTokens != tt.expectedTotal {
				t.Errorf("TotalTokens = %d, want %d", usage.TotalTokens, tt.expectedTotal)
			}
		})
	}
}

func TestAnthropicProvider_ExtractErrorCode(t *testing.T) {
	provider, _ := newTestAnthropicProvider()

	tests := []struct {
		name       string
		statusCode int
		body       string
		expected   string
	}{
		{
			name:       "extracts error type from error response",
			statusCode: 400,
			body:       `{"type":"error","error":{"type":"invalid_request_error","message":"Invalid request"}}`,
			expected:   "invalid_request_error",
		},
		{
			name:       "extracts overloaded error",
			statusCode: 529,
			body:       `{"type":"error","error":{"type":"overloaded_error","message":"Overloaded"}}`,
			expected:   "overloaded_error",
		},
		{
			name:       "returns unknown_error for success response",
			statusCode: 200,
			body:       `{"id":"msg_123"}`,
			expected:   "unknown_error",
		},
		{
			name:       "returns unknown_error for malformed error",
			statusCode: 500,
			body:       `{"message":"Internal error"}`,
			expected:   "unknown_error",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := provider.ExtractErrorCode(tt.statusCode, []byte(tt.body))
			if got != tt.expected {
				t.Errorf("ExtractErrorCode() = %s, want %s", got, tt.expected)
			}
		})
	}
}

func TestAnthropicProvider_NormalizeModelName(t *testing.T) {
	provider, _ := newTestAnthropicProvider()

	tests := []struct {
		input    string
		expected string
	}{
		// Date suffix stripping
		{"claude-opus-4-5-20250929", "claude-opus-4-5"},
		{"claude-sonnet-4-5-20250929", "claude-sonnet-4-5"},
		{"claude-haiku-4-5-20251001", "claude-haiku-4-5"},

		// Already normalized
		{"claude-opus-4-5", "claude-opus-4-5"},
		{"claude-3-opus", "claude-3-opus"},

		// No date suffix
		{"claude-instant-1.2", "claude-instant-1.2"},

		// Edge cases
		{"claude-20241231", "claude"},
		{"model-with-numbers-12345678", "model-with-numbers"},
	}

	for _, tt := range tests {
		t.Run(tt.input, func(t *testing.T) {
			got := provider.NormalizeModelName(tt.input)
			if got != tt.expected {
				t.Errorf("NormalizeModelName(%s) = %s, want %s", tt.input, got, tt.expected)
			}
		})
	}
}

func TestAnthropicProvider_NeedsStreamBodyModification(t *testing.T) {
	provider, _ := newTestAnthropicProvider()

	// Anthropic always includes usage, so no modification needed
	if provider.NeedsStreamBodyModification() {
		t.Error("expected NeedsStreamBodyModification() = false for Anthropic")
	}
}

func TestAnthropicProvider_ProcessStreamChunk(t *testing.T) {
	provider, _ := newTestAnthropicProvider()

	tests := []struct {
		name          string
		chunk         string
		expectedInput uint32
		expectedOutput uint32
		expectedComplete bool
		expectedError bool
	}{
		{
			name: "processes message_start event",
			chunk: `event: message_start
data: {"type":"message_start","message":{"usage":{"input_tokens":100}}}

`,
			expectedInput: 100,
			expectedOutput: 0,
			expectedComplete: false,
		},
		{
			name: "processes message_delta event",
			chunk: `event: message_delta
data: {"type":"message_delta","usage":{"output_tokens":50}}

`,
			expectedInput: 0,
			expectedOutput: 50,
			expectedComplete: false,
		},
		{
			name: "processes message_stop event",
			chunk: `event: message_stop
data: {"type":"message_stop"}

`,
			expectedInput: 0,
			expectedOutput: 0,
			expectedComplete: true,
		},
		{
			name: "processes error event",
			chunk: `event: error
data: {"type":"error","error":{"type":"overloaded_error","message":"Overloaded"}}

`,
			expectedInput: 0,
			expectedOutput: 0,
			expectedComplete: true,
			expectedError: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			acc := provider.NewStreamAccumulator()
			provider.ProcessStreamChunk([]byte(tt.chunk), acc)

			if acc.InputTokens != tt.expectedInput {
				t.Errorf("InputTokens = %d, want %d", acc.InputTokens, tt.expectedInput)
			}
			if acc.OutputTokens != tt.expectedOutput {
				t.Errorf("OutputTokens = %d, want %d", acc.OutputTokens, tt.expectedOutput)
			}
			if acc.Complete != tt.expectedComplete {
				t.Errorf("Complete = %v, want %v", acc.Complete, tt.expectedComplete)
			}
			if tt.expectedError && acc.Error == nil {
				t.Error("expected error but got none")
			}
			if !tt.expectedError && acc.Error != nil {
				t.Errorf("unexpected error: %v", acc.Error)
			}
		})
	}
}

func TestAnthropicProvider_IsStreamComplete(t *testing.T) {
	provider, _ := newTestAnthropicProvider()

	tests := []struct {
		name     string
		chunk    string
		expected bool
	}{
		{
			name: "detects message_stop event",
			chunk: `event: message_stop
data: {"type":"message_stop"}

`,
			expected: true,
		},
		{
			name: "does not detect error event as stream complete",
			chunk: `event: error
data: {"type":"error"}

`,
			expected: false,
		},
		{
			name: "does not complete on content_block",
			chunk: `event: content_block_delta
data: {"type":"content_block_delta"}

`,
			expected: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := provider.IsStreamComplete([]byte(tt.chunk))
			if got != tt.expected {
				t.Errorf("IsStreamComplete() = %v, want %v", got, tt.expected)
			}
		})
	}
}

func TestAnthropicProvider_ExtractPromptContent(t *testing.T) {
	provider, _ := newTestAnthropicProvider()

	tests := []struct {
		name     string
		body     string
		contains string // Check if result contains this substring
	}{
		{
			name:     "extracts messages as JSON string",
			body:     `{"messages":[{"role":"user","content":"Hello"}]}`,
			contains: "messages:",
		},
		{
			name:     "includes system message when present",
			body:     `{"system":"You are helpful","messages":[{"role":"user","content":"Hello"}]}`,
			contains: "system:You are helpful",
		},
		{
			name:     "returns empty for no messages",
			body:     `{"model":"claude-3-opus"}`,
			contains: "",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := provider.ExtractPromptContent([]byte(tt.body))
			if tt.contains == "" {
				if got != "" {
					t.Errorf("ExtractPromptContent() = %q, want empty string", got)
				}
			} else if !bytes.Contains([]byte(got), []byte(tt.contains)) {
				t.Errorf("ExtractPromptContent() = %q, want to contain %q", got, tt.contains)
			}
		})
	}
}

func TestAnthropicProvider_ExtractCompletionContent(t *testing.T) {
	provider, _ := newTestAnthropicProvider()

	tests := []struct {
		name     string
		body     string
		expected string
	}{
		{
			name:     "extracts single text content",
			body:     `{"content":[{"type":"text","text":"Hello, world!"}]}`,
			expected: "Hello, world!",
		},
		{
			name:     "extracts multiple text blocks concatenated",
			body:     `{"content":[{"type":"text","text":"First"},{"type":"text","text":"Second"}]}`,
			expected: "FirstSecond",
		},
		{
			name:     "ignores non-text content",
			body:     `{"content":[{"type":"image"},{"type":"text","text":"Hello"}]}`,
			expected: "Hello",
		},
		{
			name:     "returns empty for no content",
			body:     `{"id":"msg_123"}`,
			expected: "",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := provider.ExtractCompletionContent([]byte(tt.body))
			if got != tt.expected {
				t.Errorf("ExtractCompletionContent() = %q, want %q", got, tt.expected)
			}
		})
	}
}

// Helper function to create a test Anthropic provider
func newTestAnthropicProvider() (*AnthropicProvider, error) {
	cfg := config.AnthropicConfig{
		BaseURL:           "https://api.anthropic.com",
		DefaultAPIVersion: "2023-06-01",
		MaxIdleConns:      10,
		MaxConnsPerHost:   10,
	}
	cfg.Timeout.Connect = 10000000000  // 10s
	cfg.Timeout.Read = 120000000000    // 120s
	cfg.Timeout.Stream = 300000000000  // 300s
	cfg.IdleConnTimeout = 90000000000  // 90s

	return NewAnthropicProvider("https://api.anthropic.com", cfg)
}
