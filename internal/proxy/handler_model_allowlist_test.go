package proxy

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/preto-ai/preto-proxy/internal/config"
	"github.com/preto-ai/preto-proxy/internal/models"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"
)

// --- helpers ---

// newUpstreamEcho creates a mock upstream that returns a valid OpenAI response
// echoing the model name extracted from the request body.
func newUpstreamEcho(t *testing.T) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		var parsed map[string]interface{}
		model := "unknown"
		if err := json.Unmarshal(body, &parsed); err == nil {
			if m, ok := parsed["model"].(string); ok {
				model = m
			}
		}

		w.Header().Set("Content-Type", "application/json")
		resp := map[string]interface{}{
			"id":    "chatcmpl-echo",
			"model": model,
			"choices": []map[string]interface{}{
				{"index": 0, "message": map[string]interface{}{
					"role": "assistant", "content": "response for " + model,
				}, "finish_reason": "stop"},
			},
			"usage": map[string]interface{}{
				"prompt_tokens":     5,
				"completion_tokens": 3,
				"total_tokens":      8,
			},
		}
		json.NewEncoder(w).Encode(resp)
	}))
}

// buildAllowlistHandler creates a Handler with an OpenAI provider targeting
// upstreamURL. No cache or other optional dependencies are attached.
func buildAllowlistHandler(t *testing.T, upstreamURL string) *Handler {
	t.Helper()

	cfg := config.OpenAIConfig{
		MaxIdleConns:    10,
		MaxConnsPerHost: 10,
	}
	cfg.Timeout.Connect = 10 * time.Second
	cfg.Timeout.Read = 30 * time.Second
	cfg.Timeout.Stream = 60 * time.Second
	cfg.IdleConnTimeout = 90 * time.Second

	provider, err := NewOpenAIProvider(upstreamURL, cfg)
	require.NoError(t, err)

	registry := NewRegistry()
	registry.Register(provider)

	return NewHandler(registry, nil, nil, nil, nil, nil, zap.NewNop())
}

// workspaceWithAllowedModels returns a WorkspaceContext with the given model
// allowlist. An empty/nil slice means no restriction (all models allowed).
func workspaceWithAllowedModels(allowedModels []string) *models.WorkspaceContext {
	return &models.WorkspaceContext{
		WorkspaceID:    42,
		APIKeyID:       7,
		HasProviderKey: true,
		ProviderKeys:   map[string]string{"openai": "sk-test-key"},
		ProviderKey:    "sk-test-key",
		AllowedModels:  allowedModels,
	}
}

func chatBodyWithModel(model string) string {
	b, _ := json.Marshal(map[string]interface{}{
		"model":       model,
		"messages":    []map[string]string{{"role": "user", "content": "Hi"}},
		"temperature": 0.7,
	})
	return string(b)
}

// --- tests ---

// TestModelAllowlist_AllowedModel_Proceeds verifies that when the workspace
// allowlist includes the requested model, the request proceeds to the upstream
// provider and returns a successful response.
func TestModelAllowlist_AllowedModel_Proceeds(t *testing.T) {
	upstream := newUpstreamEcho(t)
	defer upstream.Close()

	h := buildAllowlistHandler(t, upstream.URL)
	wctx := workspaceWithAllowedModels([]string{"gpt-4o", "gpt-4o-mini"})

	req := httptest.NewRequest(http.MethodPost, "/v1/openai/chat/completions",
		strings.NewReader(chatBodyWithModel("gpt-4o")))
	req.Header.Set("Content-Type", "application/json")
	req = injectWorkspaceCtx(req, wctx)

	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, req)

	assert.Equal(t, http.StatusOK, rr.Code,
		"allowed model must proceed and return 200")

	respBody, err := io.ReadAll(rr.Body)
	require.NoError(t, err)
	assert.Contains(t, string(respBody), "response for gpt-4o",
		"upstream must receive the allowed model request")
}

// TestModelAllowlist_BlockedModel_403 verifies that when the workspace
// allowlist does NOT include the requested model, the handler rejects the
// request with 403 Forbidden before forwarding to the provider.
func TestModelAllowlist_BlockedModel_403(t *testing.T) {
	upstream := newUpstreamEcho(t)
	defer upstream.Close()

	h := buildAllowlistHandler(t, upstream.URL)
	wctx := workspaceWithAllowedModels([]string{"gpt-4o-mini"})

	req := httptest.NewRequest(http.MethodPost, "/v1/openai/chat/completions",
		strings.NewReader(chatBodyWithModel("gpt-4")))
	req.Header.Set("Content-Type", "application/json")
	req = injectWorkspaceCtx(req, wctx)

	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, req)

	assert.Equal(t, http.StatusForbidden, rr.Code,
		"blocked model must return 403 Forbidden")

	respBody, err := io.ReadAll(rr.Body)
	require.NoError(t, err)

	// Verify error response contains a meaningful message
	var errResp map[string]interface{}
	if json.Unmarshal(respBody, &errResp) == nil {
		// Accept either top-level or nested error structure
		if errObj, ok := errResp["error"].(map[string]interface{}); ok {
			assert.Contains(t, errObj["message"], "model",
				"error message should reference the model restriction")
		} else if msg, ok := errResp["message"].(string); ok {
			assert.Contains(t, msg, "model",
				"error message should reference the model restriction")
		}
	}
}

// TestModelAllowlist_EmptyList_AllModelsAllowed verifies that when the
// workspace has no model allowlist (empty or nil), all models are permitted
// and requests proceed normally to the upstream provider.
func TestModelAllowlist_EmptyList_AllModelsAllowed(t *testing.T) {
	upstream := newUpstreamEcho(t)
	defer upstream.Close()

	h := buildAllowlistHandler(t, upstream.URL)

	tests := []struct {
		name          string
		allowedModels []string
		requestModel  string
	}{
		{
			name:          "nil allowlist permits any model",
			allowedModels: nil,
			requestModel:  "gpt-4",
		},
		{
			name:          "empty allowlist permits any model",
			allowedModels: []string{},
			requestModel:  "claude-3-opus",
		},
		{
			name:          "empty allowlist permits gpt-4o-mini",
			allowedModels: []string{},
			requestModel:  "gpt-4o-mini",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			wctx := workspaceWithAllowedModels(tt.allowedModels)

			req := httptest.NewRequest(http.MethodPost, "/v1/openai/chat/completions",
				strings.NewReader(chatBodyWithModel(tt.requestModel)))
			req.Header.Set("Content-Type", "application/json")
			req = injectWorkspaceCtx(req, wctx)

			rr := httptest.NewRecorder()
			h.ServeHTTP(rr, req)

			assert.Equal(t, http.StatusOK, rr.Code,
				"empty/nil allowlist must allow all models through")
		})
	}
}
