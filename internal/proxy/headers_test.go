package proxy

import (
	"net/http/httptest"
	"testing"
)

func TestAddProxyHeaders(t *testing.T) {
	w := httptest.NewRecorder()
	requestID := "test-request-id"

	AddProxyHeaders(w, requestID)

	if got := w.Header().Get("X-Preto-Request-Id"); got != requestID {
		t.Errorf("expected X-Preto-Request-Id=%s, got %s", requestID, got)
	}

	if got := w.Header().Get("X-Preto-Version"); got != "1.1" {
		t.Errorf("expected X-Preto-Version=1.1, got %s", got)
	}
}

// Header sanitization tests have been moved to header_sanitizer_test.go
// to test the new provider-aware sanitization logic
