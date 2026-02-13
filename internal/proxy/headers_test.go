package proxy

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestSanitizeRequestHeaders(t *testing.T) {
	tests := []struct {
		name          string
		inputHeaders  http.Header
		expectedKeys  []string
		excludedKeys  []string
	}{
		{
			name: "strips X-Preto headers",
			inputHeaders: http.Header{
				"X-Preto-Key":        []string{"pk_test_123"},
				"X-Preto-Request-Id": []string{"req_123"},
				"Authorization":      []string{"Bearer sk-123"},
				"Content-Type":       []string{"application/json"},
			},
			expectedKeys: []string{"Authorization", "Content-Type"},
			excludedKeys: []string{"X-Preto-Key", "X-Preto-Request-Id"},
		},
		{
			name: "preserves all non-Preto headers",
			inputHeaders: http.Header{
				"Authorization":      []string{"Bearer sk-123"},
				"Content-Type":       []string{"application/json"},
				"X-Custom-Header":    []string{"value"},
				"User-Agent":         []string{"test/1.0"},
			},
			expectedKeys: []string{"Authorization", "Content-Type", "X-Custom-Header", "User-Agent"},
			excludedKeys: []string{},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			req := httptest.NewRequest("POST", "/test", nil)
			req.Header = tt.inputHeaders

			sanitized := SanitizeRequestHeaders(req)

			// Check expected keys exist
			for _, key := range tt.expectedKeys {
				if sanitized.Get(key) == "" {
					t.Errorf("expected header %s to exist", key)
				}
			}

			// Check excluded keys don't exist
			for _, key := range tt.excludedKeys {
				if sanitized.Get(key) != "" {
					t.Errorf("expected header %s to be stripped", key)
				}
			}
		})
	}
}

func TestAddProxyHeaders(t *testing.T) {
	w := httptest.NewRecorder()
	requestID := "test-request-id"

	AddProxyHeaders(w, requestID)

	if got := w.Header().Get("X-Preto-Request-Id"); got != requestID {
		t.Errorf("expected X-Preto-Request-Id=%s, got %s", requestID, got)
	}

	if got := w.Header().Get("X-Preto-Version"); got != "1.0" {
		t.Errorf("expected X-Preto-Version=1.0, got %s", got)
	}
}
