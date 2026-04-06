package proxy

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/preto-ai/preto-proxy/internal/cache"
	"github.com/preto-ai/preto-proxy/internal/config"
	"github.com/preto-ai/preto-proxy/internal/middleware"
	"github.com/preto-ai/preto-proxy/internal/models"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"
)

// --- helpers ---

// mockCacheStore implements cache.Cache in-memory for handler-level tests.
type mockCacheStore struct {
	store map[string]*cache.CachedResponse
}

func newMockCacheStore() *mockCacheStore {
	return &mockCacheStore{store: make(map[string]*cache.CachedResponse)}
}

func (m *mockCacheStore) Get(key string) (*cache.CacheResult, error) {
	if resp, ok := m.store[key]; ok {
		return &cache.CacheResult{Hit: true, Response: resp}, nil
	}
	return &cache.CacheResult{Hit: false}, nil
}

func (m *mockCacheStore) Set(key string, response *cache.CachedResponse, _ time.Duration) error {
	m.store[key] = response
	return nil
}

func (m *mockCacheStore) Delete(key string) error {
	delete(m.store, key)
	return nil
}

// injectWorkspaceCtx adds a WorkspaceContext to the request context.
func injectWorkspaceCtx(r *http.Request, wctx *models.WorkspaceContext) *http.Request {
	ctx := context.WithValue(r.Context(), middleware.WorkspaceContextKey, wctx)
	return r.WithContext(ctx)
}

// newUpstreamMock creates a test server that returns a valid OpenAI chat
// completion response. callCount is incremented on every request.
func newUpstreamMock(t *testing.T, callCount *int) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if callCount != nil {
			*callCount++
		}
		w.Header().Set("Content-Type", "application/json")
		resp := map[string]interface{}{
			"id":    "chatcmpl-test123",
			"model": "gpt-4o",
			"choices": []map[string]interface{}{
				{"index": 0, "message": map[string]interface{}{
					"role": "assistant", "content": "Hello from upstream",
				}, "finish_reason": "stop"},
			},
			"usage": map[string]interface{}{
				"prompt_tokens":     10,
				"completion_tokens": 5,
				"total_tokens":      15,
			},
		}
		json.NewEncoder(w).Encode(resp)
	}))
}

// testOpenAICfg returns a minimal OpenAI config suitable for testing.
func testOpenAICfg() config.OpenAIConfig {
	cfg := config.OpenAIConfig{
		MaxIdleConns:    10,
		MaxConnsPerHost: 10,
	}
	cfg.Timeout.Connect = 10 * time.Second
	cfg.Timeout.Read = 30 * time.Second
	cfg.Timeout.Stream = 60 * time.Second
	cfg.IdleConnTimeout = 90 * time.Second
	return cfg
}

// buildHandlerWithCache builds a Handler whose OpenAI provider targets
// upstreamURL and whose cache field is set to c.
func buildHandlerWithCache(t *testing.T, upstreamURL string, c cache.Cache) *Handler {
	t.Helper()

	provider, err := NewOpenAIProvider(upstreamURL, testOpenAICfg())
	require.NoError(t, err)

	registry := NewRegistry()
	registry.Register(provider)

	h := NewHandler(registry, nil, nil, nil, nil, nil, zap.NewNop())
	// Phase 2 field — will be added to Handler struct.
	h.cache = c
	return h
}

// defaultWorkspaceCtx returns a minimal WorkspaceContext for cache tests.
func defaultWorkspaceCtx() *models.WorkspaceContext {
	return &models.WorkspaceContext{
		WorkspaceID:    1,
		APIKeyID:       1,
		HasProviderKey: true,
		ProviderKeys:   map[string]string{"openai": "sk-test"},
		ProviderKey:    "sk-test",
	}
}

func chatBody() string {
	return `{"model":"gpt-4o","messages":[{"role":"user","content":"Hello"}],"temperature":0.7}`
}

// --- tests ---

// TestHandler_CacheHit_ZeroCost verifies that when the cache holds a matching
// response the handler returns it directly, never forwards to the provider,
// and the logged cost is zero (no upstream tokens consumed).
func TestHandler_CacheHit_ZeroCost(t *testing.T) {
	upstreamCalls := 0
	upstream := newUpstreamMock(t, &upstreamCalls)
	defer upstream.Close()

	mc := newMockCacheStore()

	// Pre-populate cache for the exact request body
	body := []byte(chatBody())
	cacheKey := cache.GenerateKey(1, body)
	require.NoError(t, mc.Set(cacheKey, &cache.CachedResponse{
		StatusCode: http.StatusOK,
		Headers:    map[string]string{"Content-Type": "application/json"},
		Body: []byte(`{"id":"cached","model":"gpt-4o","choices":[{"message":{"role":"assistant","content":"cached response"}}],` +
			`"usage":{"prompt_tokens":0,"completion_tokens":0,"total_tokens":0}}`),
		Model:    "gpt-4o",
		CachedAt: time.Now(),
	}, 1*time.Hour))

	h := buildHandlerWithCache(t, upstream.URL, mc)

	req := httptest.NewRequest(http.MethodPost, "/v1/openai/chat/completions",
		strings.NewReader(chatBody()))
	req.Header.Set("Content-Type", "application/json")
	req = injectWorkspaceCtx(req, defaultWorkspaceCtx())

	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, req)

	// Verify cached response returned
	assert.Equal(t, http.StatusOK, rr.Code, "cache hit must return 200")
	assert.Equal(t, 0, upstreamCalls, "cache hit must NOT forward to upstream provider")

	respBytes, err := io.ReadAll(rr.Body)
	require.NoError(t, err)
	assert.Contains(t, string(respBytes), "cached response",
		"body must come from the cached entry")

	// Usage tokens should be zero (no upstream call)
	var parsed map[string]interface{}
	require.NoError(t, json.Unmarshal(respBytes, &parsed))
	usage := parsed["usage"].(map[string]interface{})
	assert.Equal(t, float64(0), usage["prompt_tokens"])
	assert.Equal(t, float64(0), usage["completion_tokens"])
}

// TestHandler_CacheMiss_ForwardsToProvider verifies that a cache miss causes
// the handler to forward the request to the upstream provider. The provider's
// response is returned to the client and stored in cache for future lookups.
func TestHandler_CacheMiss_ForwardsToProvider(t *testing.T) {
	upstreamCalls := 0
	upstream := newUpstreamMock(t, &upstreamCalls)
	defer upstream.Close()

	mc := newMockCacheStore()
	h := buildHandlerWithCache(t, upstream.URL, mc)

	req := httptest.NewRequest(http.MethodPost, "/v1/openai/chat/completions",
		strings.NewReader(chatBody()))
	req.Header.Set("Content-Type", "application/json")
	req = injectWorkspaceCtx(req, defaultWorkspaceCtx())

	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, req)

	assert.Equal(t, http.StatusOK, rr.Code, "cache miss must still return 200 from provider")
	assert.Equal(t, 1, upstreamCalls, "cache miss must forward exactly one request to upstream")

	respBytes, err := io.ReadAll(rr.Body)
	require.NoError(t, err)
	assert.Contains(t, string(respBytes), "Hello from upstream",
		"response body must come from the upstream provider")

	// Verify the response was stored in cache for subsequent requests
	cacheKey := cache.GenerateKey(1, []byte(chatBody()))
	result, err := mc.Get(cacheKey)
	require.NoError(t, err)
	assert.True(t, result.Hit, "response must be stored in cache after a miss")

	// X-Preto-Cache header should indicate a miss
	assert.Equal(t, "MISS", rr.Header().Get("X-Preto-Cache"),
		"must set X-Preto-Cache: MISS on cache miss")
}

// TestHandler_CacheHit_CorrectHeaders verifies that a cached response includes
// the X-Preto-Cache: HIT header and the standard X-Preto-Request-Id, so
// downstream consumers can distinguish cache hits from fresh provider calls.
func TestHandler_CacheHit_CorrectHeaders(t *testing.T) {
	upstreamCalls := 0
	upstream := newUpstreamMock(t, &upstreamCalls)
	defer upstream.Close()

	mc := newMockCacheStore()

	body := []byte(chatBody())
	cacheKey := cache.GenerateKey(1, body)
	require.NoError(t, mc.Set(cacheKey, &cache.CachedResponse{
		StatusCode: http.StatusOK,
		Headers: map[string]string{
			"Content-Type":      "application/json",
			"X-Custom-Upstream": "preserved",
		},
		Body:     []byte(`{"id":"cached","model":"gpt-4o","choices":[{"message":{"content":"ok"}}]}`),
		Model:    "gpt-4o",
		CachedAt: time.Now(),
	}, 1*time.Hour))

	h := buildHandlerWithCache(t, upstream.URL, mc)

	req := httptest.NewRequest(http.MethodPost, "/v1/openai/chat/completions",
		strings.NewReader(chatBody()))
	req.Header.Set("Content-Type", "application/json")
	req = injectWorkspaceCtx(req, defaultWorkspaceCtx())

	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, req)

	assert.Equal(t, http.StatusOK, rr.Code)
	assert.Equal(t, "HIT", rr.Header().Get("X-Preto-Cache"),
		"cache hit must include X-Preto-Cache: HIT")
	assert.NotEmpty(t, rr.Header().Get("X-Preto-Request-Id"),
		"cache hit must still include X-Preto-Request-Id")
	assert.Equal(t, 0, upstreamCalls,
		"no upstream call should be made on cache hit")
}
