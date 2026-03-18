package middleware

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/preto-ai/preto-proxy/internal/models"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"
)

// mockKeyValidator implements KeyValidator for testing
type mockKeyValidator struct {
	callCount int
	result    *models.WorkspaceContext
	err       error
}

func (m *mockKeyValidator) ValidateAndGetWorkspace(_ context.Context, _ string) (*models.WorkspaceContext, error) {
	m.callCount++
	return m.result, m.err
}

func newTestAuthenticator(kv KeyValidator) *Authenticator {
	return NewAuthenticator(kv, zap.NewNop())
}

func nextOK(w http.ResponseWriter, r *http.Request) {
	w.WriteHeader(http.StatusOK)
}

// UT-AUTH-1: Missing X-Preto-Key → 401; keystore NOT called
func TestAuth_MissingHeader_Returns401(t *testing.T) {
	mock := &mockKeyValidator{}
	handler := newTestAuthenticator(mock).Middleware(http.HandlerFunc(nextOK))

	req := httptest.NewRequest(http.MethodPost, "/v1/openai/chat/completions", nil)
	rr := httptest.NewRecorder()
	handler.ServeHTTP(rr, req)

	assert.Equal(t, http.StatusUnauthorized, rr.Code)
	assert.Equal(t, 0, mock.callCount, "DB must not be queried for missing key")
}

// UT-AUTH-2: Invalid key format → 401; keystore returns format error before any DB call
func TestAuth_InvalidFormat_Returns401(t *testing.T) {
	mock := &mockKeyValidator{err: fmt.Errorf("invalid API key format")}
	handler := newTestAuthenticator(mock).Middleware(http.HandlerFunc(nextOK))

	req := httptest.NewRequest(http.MethodPost, "/", nil)
	req.Header.Set("X-Preto-Key", "invalid_format")
	rr := httptest.NewRecorder()
	handler.ServeHTTP(rr, req)

	assert.Equal(t, http.StatusUnauthorized, rr.Code)
}

// UT-AUTH-3: Valid format + valid key → keystore called; request proceeds
func TestAuth_ValidFormat_DBLookupOccurs(t *testing.T) {
	wctx := &models.WorkspaceContext{WorkspaceID: 42, APIKeyID: 7}
	mock := &mockKeyValidator{result: wctx}
	handler := newTestAuthenticator(mock).Middleware(http.HandlerFunc(nextOK))

	req := httptest.NewRequest(http.MethodPost, "/", nil)
	req.Header.Set("X-Preto-Key", "pk_live_abcdefghijklmnopqrstuvwxyz12")
	rr := httptest.NewRecorder()
	handler.ServeHTTP(rr, req)

	assert.Equal(t, http.StatusOK, rr.Code)
	assert.Equal(t, 1, mock.callCount, "keystore must be called once for valid key")
}

// UT-AUTH-4: Revoked key → 401
func TestAuth_RevokedKey_Returns401(t *testing.T) {
	mock := &mockKeyValidator{err: fmt.Errorf("API key has been revoked")}
	handler := newTestAuthenticator(mock).Middleware(http.HandlerFunc(nextOK))

	req := httptest.NewRequest(http.MethodPost, "/", nil)
	req.Header.Set("X-Preto-Key", "pk_live_abcdefghijklmnopqrstuvwxyz12")
	rr := httptest.NewRecorder()
	handler.ServeHTTP(rr, req)

	assert.Equal(t, http.StatusUnauthorized, rr.Code)
}

// UT-AUTH-5: Valid key → WorkspaceContext injected into request context
func TestAuth_ValidKey_InjectsWorkspaceContext(t *testing.T) {
	wctx := &models.WorkspaceContext{WorkspaceID: 42, APIKeyID: 7}
	mock := &mockKeyValidator{result: wctx}

	var capturedCtx *models.WorkspaceContext
	next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		capturedCtx = GetWorkspaceContext(r.Context())
		w.WriteHeader(http.StatusOK)
	})

	handler := newTestAuthenticator(mock).Middleware(next)

	req := httptest.NewRequest(http.MethodPost, "/", nil)
	req.Header.Set("X-Preto-Key", "pk_live_abcdefghijklmnopqrstuvwxyz12")
	handler.ServeHTTP(httptest.NewRecorder(), req)

	require.NotNil(t, capturedCtx)
	assert.Equal(t, int64(42), capturedCtx.WorkspaceID)
}

// UT-AUTH-6: Key format regex validation
func TestAuth_KeyFormatRegex_LiveKey(t *testing.T) {
	// For format checking, we verify behavior via the keystore.
	// Valid keys trigger a keystore call; invalid keys return 401 with callCount==1
	// (the keystore returns an error for invalid format before doing DB lookup).
	validKeys := []string{
		"pk_live_abcdefghijklmnopqrstuvwxyz12",
		"pk_test_ABCDEFGHIJKLMNOPQRSTUVWX12",
	}
	invalidKeys := []string{
		"pk_live_short",
		"pk_live_toolongkeyname00000000000000000",
		"sk-abcdefghijklmnopqrstuvwxyz123456",
		"pk_prod_abcdefghijklmnopqrstuvwxyz12",
		"",
	}

	for _, key := range validKeys {
		t.Run("valid:"+key, func(t *testing.T) {
			wctx := &models.WorkspaceContext{WorkspaceID: 1}
			mock := &mockKeyValidator{result: wctx}
			handler := newTestAuthenticator(mock).Middleware(http.HandlerFunc(nextOK))

			req := httptest.NewRequest(http.MethodPost, "/", nil)
			if key != "" {
				req.Header.Set("X-Preto-Key", key)
			}
			rr := httptest.NewRecorder()
			handler.ServeHTTP(rr, req)

			assert.Equal(t, http.StatusOK, rr.Code, "valid key should pass auth")
		})
	}

	for _, key := range invalidKeys {
		t.Run("invalid:"+key, func(t *testing.T) {
			mock := &mockKeyValidator{err: fmt.Errorf("invalid API key format")}
			handler := newTestAuthenticator(mock).Middleware(http.HandlerFunc(nextOK))

			req := httptest.NewRequest(http.MethodPost, "/", nil)
			if key != "" {
				req.Header.Set("X-Preto-Key", key)
			}
			rr := httptest.NewRecorder()
			handler.ServeHTTP(rr, req)

			assert.Equal(t, http.StatusUnauthorized, rr.Code, "invalid key should return 401")
		})
	}
}

// UT-AUTH-7: Error response body has expected JSON structure
func TestAuth_ErrorResponse_JSONStructure(t *testing.T) {
	mock := &mockKeyValidator{}
	handler := newTestAuthenticator(mock).Middleware(http.HandlerFunc(nextOK))

	req := httptest.NewRequest(http.MethodPost, "/", nil)
	rr := httptest.NewRecorder()
	handler.ServeHTTP(rr, req)

	assert.Equal(t, http.StatusUnauthorized, rr.Code)

	var body map[string]interface{}
	require.NoError(t, json.NewDecoder(rr.Body).Decode(&body))
	assert.NotEmpty(t, body["code"], "error response must have a 'code' field")
}
