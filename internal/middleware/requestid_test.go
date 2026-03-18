package middleware

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// UT-RID-1: Every request receives a unique UUID in context
func TestRequestID_GeneratesUUID(t *testing.T) {
	var capturedID string
	next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		capturedID = GetRequestID(r.Context())
		w.WriteHeader(http.StatusOK)
	})

	handler := RequestID(next)
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	rr := httptest.NewRecorder()
	handler.ServeHTTP(rr, req)

	require.NotEmpty(t, capturedID)
	// UUID v4 format: 8-4-4-4-12 hex chars with version 4 digit
	assert.Regexp(t, `^[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$`, capturedID)
}

// UT-RID-2: X-Request-ID response header matches the ID stored in context
func TestRequestID_AddsResponseHeader(t *testing.T) {
	var contextID string
	next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		contextID = GetRequestID(r.Context())
		w.WriteHeader(http.StatusOK)
	})

	handler := RequestID(next)
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	rr := httptest.NewRecorder()
	handler.ServeHTTP(rr, req)

	headerID := rr.Header().Get("X-Request-ID")
	require.NotEmpty(t, headerID)
	assert.Equal(t, contextID, headerID)
}

// UT-RID-3: 100 requests produce 100 unique IDs
func TestRequestID_UniqueAcrossRequests(t *testing.T) {
	seen := make(map[string]bool, 100)

	next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		id := GetRequestID(r.Context())
		seen[id] = true
		w.WriteHeader(http.StatusOK)
	})

	handler := RequestID(next)
	for i := 0; i < 100; i++ {
		req := httptest.NewRequest(http.MethodGet, "/", nil)
		handler.ServeHTTP(httptest.NewRecorder(), req)
	}

	assert.Len(t, seen, 100, "all 100 request IDs must be unique")
}
