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

// UT-HDR-2: Two calls produce different X-Preto-Request-Id values
func TestAddProxyHeaders_UUIDUnique(t *testing.T) {
	w1 := httptest.NewRecorder()
	w2 := httptest.NewRecorder()

	AddProxyHeaders(w1, "request-id-001")
	AddProxyHeaders(w2, "request-id-002")

	id1 := w1.Header().Get("X-Preto-Request-Id")
	id2 := w2.Header().Get("X-Preto-Request-Id")

	if id1 == id2 {
		t.Errorf("expected different request IDs, both are %q", id1)
	}
}

// UT-HDR-3: X-Preto-Version header is present and non-empty
func TestAddProxyHeaders_VersionHeader(t *testing.T) {
	w := httptest.NewRecorder()
	AddProxyHeaders(w, "some-id")

	version := w.Header().Get("X-Preto-Version")
	if version == "" {
		t.Error("expected X-Preto-Version to be present and non-empty")
	}
}
