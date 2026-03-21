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
	"github.com/preto-ai/preto-proxy/internal/guardrails"
	"github.com/preto-ai/preto-proxy/internal/models"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"
)

// --- helpers ---

// captureUpstream creates a mock upstream that records the request body it
// receives and returns a valid OpenAI chat completion echoing the first
// message content from the request.
func captureUpstream(t *testing.T, capturedBody *[]byte) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(r.Body)
		if err != nil {
			http.Error(w, "read error", http.StatusInternalServerError)
			return
		}
		if capturedBody != nil {
			*capturedBody = body
		}

		// Extract the user message to echo it back as the assistant response
		var req map[string]interface{}
		echoContent := "echo"
		if json.Unmarshal(body, &req) == nil {
			if msgs, ok := req["messages"].([]interface{}); ok && len(msgs) > 0 {
				if msg, ok := msgs[0].(map[string]interface{}); ok {
					if content, ok := msg["content"].(string); ok {
						echoContent = "Processed: " + content
					}
				}
			}
		}

		w.Header().Set("Content-Type", "application/json")
		resp := map[string]interface{}{
			"id":    "chatcmpl-guardrails",
			"model": "gpt-4o",
			"choices": []map[string]interface{}{
				{"index": 0, "message": map[string]interface{}{
					"role":    "assistant",
					"content": echoContent,
				}, "finish_reason": "stop"},
			},
			"usage": map[string]interface{}{
				"prompt_tokens":     12,
				"completion_tokens": 8,
				"total_tokens":      20,
			},
		}
		json.NewEncoder(w).Encode(resp)
	}))
}

// buildGuardrailsHandler creates a Handler with an OpenAI provider targeting
// upstreamURL and the given guardrails masker attached.
func buildGuardrailsHandler(t *testing.T, upstreamURL string, masker *guardrails.Masker) *Handler {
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

	h := NewHandler(registry, nil, nil, nil, nil, nil, zap.NewNop())
	// Phase 2 field — will be added to Handler struct.
	h.masker = masker
	return h
}

// guardrailsWorkspaceCtx returns a WorkspaceContext with guardrails enabled.
func guardrailsWorkspaceCtx(enabled bool) *models.WorkspaceContext {
	return &models.WorkspaceContext{
		WorkspaceID:      1,
		APIKeyID:         1,
		HasProviderKey:   true,
		ProviderKeys:     map[string]string{"openai": "sk-test"},
		ProviderKey:      "sk-test",
		GuardrailsEnabled: enabled,
	}
}

func chatBodyWithContent(content string) string {
	b, _ := json.Marshal(map[string]interface{}{
		"model":       "gpt-4o",
		"messages":    []map[string]string{{"role": "user", "content": content}},
		"temperature": 0.7,
	})
	return string(b)
}

// --- tests ---

// TestHandler_PIIMasking_EndToEnd verifies the full guardrails flow:
// 1. Client sends a request containing PII (email address)
// 2. Handler masks PII before forwarding to the upstream provider
// 3. Provider receives masked text (placeholder, not original PII)
// 4. Client receives the response with original PII restored (unmasked)
func TestHandler_PIIMasking_EndToEnd(t *testing.T) {
	var upstreamReceivedBody []byte
	upstream := captureUpstream(t, &upstreamReceivedBody)
	defer upstream.Close()

	masker := guardrails.NewMasker()
	h := buildGuardrailsHandler(t, upstream.URL, masker)

	userContent := "My email is alice@example.com and I need help"
	req := httptest.NewRequest(http.MethodPost, "/v1/openai/chat/completions",
		strings.NewReader(chatBodyWithContent(userContent)))
	req.Header.Set("Content-Type", "application/json")
	req = injectWorkspaceCtx(req, guardrailsWorkspaceCtx(true))

	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, req)

	require.Equal(t, http.StatusOK, rr.Code, "guardrailed request must return 200")

	// 1. Verify the upstream received masked content (no raw email)
	require.NotEmpty(t, upstreamReceivedBody, "upstream must receive a request body")
	upstreamBodyStr := string(upstreamReceivedBody)
	assert.NotContains(t, upstreamBodyStr, "alice@example.com",
		"upstream must NOT receive raw PII — email must be masked")
	assert.Contains(t, upstreamBodyStr, "[EMAIL_1]",
		"upstream must receive the masked placeholder")

	// 2. Verify the client response body does NOT contain the placeholder
	// (the handler should unmask on the response path if the provider echoes it)
	respBytes, err := io.ReadAll(rr.Body)
	require.NoError(t, err)
	respStr := string(respBytes)

	// The upstream echoes "Processed: <content>" where content has placeholders.
	// On the response path the handler should unmask placeholders back to originals.
	// If the echo contains the placeholder, it should be unmasked before reaching client.
	assert.NotContains(t, respStr, "[EMAIL_1]",
		"client response must have PII placeholders unmasked")
}

// TestHandler_Guardrails_Disabled_NoMasking verifies that when guardrails are
// disabled for the workspace, the request text passes through to the upstream
// provider completely unchanged — no masking or modification occurs.
func TestHandler_Guardrails_Disabled_NoMasking(t *testing.T) {
	var upstreamReceivedBody []byte
	upstream := captureUpstream(t, &upstreamReceivedBody)
	defer upstream.Close()

	masker := guardrails.NewMasker()
	h := buildGuardrailsHandler(t, upstream.URL, masker)

	userContent := "My email is bob@example.com please help"
	req := httptest.NewRequest(http.MethodPost, "/v1/openai/chat/completions",
		strings.NewReader(chatBodyWithContent(userContent)))
	req.Header.Set("Content-Type", "application/json")
	// Guardrails disabled
	req = injectWorkspaceCtx(req, guardrailsWorkspaceCtx(false))

	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, req)

	require.Equal(t, http.StatusOK, rr.Code, "request must succeed with guardrails off")

	// Verify the upstream received the original unmasked content
	require.NotEmpty(t, upstreamReceivedBody)
	upstreamBodyStr := string(upstreamReceivedBody)
	assert.Contains(t, upstreamBodyStr, "bob@example.com",
		"with guardrails disabled, upstream must receive the original PII unchanged")
	assert.NotContains(t, upstreamBodyStr, "[EMAIL_1]",
		"with guardrails disabled, no placeholders should be injected")

	// Verify the client gets the response unchanged
	respBytes, err := io.ReadAll(rr.Body)
	require.NoError(t, err)
	assert.Contains(t, string(respBytes), "bob@example.com",
		"client response must contain the original content when guardrails are off")
}
