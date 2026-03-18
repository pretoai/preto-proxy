package logging

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/preto-ai/preto-proxy/internal/models"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// mockProvider implements the Provider interface for testing
type mockProvider struct {
	name              string
	requestModel      string
	usage             TokenUsage
	errorCode         string
	promptContent     string
	completionContent string
}

func (m *mockProvider) Name() string { return m.name }
func (m *mockProvider) ExtractRequestModel(body []byte) string { return m.requestModel }
func (m *mockProvider) ExtractUsage(statusCode int, body []byte) TokenUsage {
	if statusCode < 200 || statusCode >= 300 {
		return TokenUsage{}
	}
	return m.usage
}
func (m *mockProvider) ExtractErrorCode(statusCode int, body []byte) string { return m.errorCode }
func (m *mockProvider) ExtractPromptContent(body []byte) string             { return m.promptContent }
func (m *mockProvider) ExtractCompletionContent(body []byte) string        { return m.completionContent }

func buildTestMetadata(
	t *testing.T,
	reqBody, respBody []byte,
	statusCode int,
	workspaceCtx *models.WorkspaceContext,
	provider Provider,
) *RequestMetadata {
	t.Helper()

	req := httptest.NewRequest(http.MethodPost, "/v1/openai/chat/completions", nil)
	resp := &http.Response{StatusCode: statusCode}

	requestID := uuid.New()
	startTime := time.Now().Add(-100 * time.Millisecond)

	meta, err := ExtractMetadata(req, resp, reqBody, respBody, provider, workspaceCtx, requestID, startTime)
	require.NoError(t, err)
	return meta
}

// UT-EXT-1: All 16 metadata fields extracted correctly for success response
func TestExtractMetadata_SuccessResponse_AllFields(t *testing.T) {
	reqBody := []byte(`{"model":"gpt-4o","messages":[{"role":"user","content":"Hello"}]}`)
	respBody := []byte(`{"model":"gpt-4o","usage":{"prompt_tokens":50,"completion_tokens":10,"total_tokens":60},"choices":[{"message":{"content":"Hi!"}}]}`)

	provider := &mockProvider{
		name:              "openai",
		requestModel:      "gpt-4o",
		usage:             TokenUsage{InputTokens: 50, OutputTokens: 10, TotalTokens: 60, Model: "gpt-4o"},
		promptContent:     `[{"role":"user","content":"Hello"}]`,
		completionContent: "Hi!",
	}

	wctx := &models.WorkspaceContext{
		WorkspaceID:          42,
		APIKeyID:             7,
		PromptLoggingEnabled: true,
	}

	meta := buildTestMetadata(t, reqBody, respBody, http.StatusOK, wctx, provider)

	assert.Equal(t, "openai", meta.Provider)
	assert.Equal(t, http.StatusOK, meta.HTTPStatus)
	assert.Equal(t, "success", meta.Status)
	assert.Equal(t, 50, meta.PromptTokens)
	assert.Equal(t, 10, meta.CompletionTokens)
	assert.Equal(t, 60, meta.TotalTokens)
	assert.Equal(t, "gpt-4o", meta.ModelRequested)
	assert.Equal(t, "gpt-4o", meta.ModelUsed)
	assert.Equal(t, int64(42), meta.WorkspaceID)
	assert.Equal(t, int64(7), meta.APIKeyID)
	assert.NotEmpty(t, meta.PromptHash)
	assert.GreaterOrEqual(t, meta.LatencyMs, int64(0))
}

// UT-EXT-2: Prompt logging ON → prompt and completion text stored
func TestExtractMetadata_PromptLogging_ON(t *testing.T) {
	reqBody := []byte(`{"model":"gpt-4o","messages":[{"role":"user","content":"Hello"}]}`)
	respBody := []byte(`{"model":"gpt-4o","choices":[{"message":{"content":"Hi!"}}]}`)

	provider := &mockProvider{
		name:              "openai",
		requestModel:      "gpt-4o",
		usage:             TokenUsage{InputTokens: 10, OutputTokens: 5, TotalTokens: 15, Model: "gpt-4o"},
		promptContent:     `[{"role":"user","content":"Hello"}]`,
		completionContent: "Hi!",
	}

	wctx := &models.WorkspaceContext{
		WorkspaceID:          1,
		PromptLoggingEnabled: true,
	}

	meta := buildTestMetadata(t, reqBody, respBody, http.StatusOK, wctx, provider)

	assert.NotEmpty(t, meta.PromptText)
	assert.NotEmpty(t, meta.CompletionText)
	assert.NotEmpty(t, meta.PromptHash)
}

// UT-EXT-3: Prompt logging OFF → text NULL but hash still computed
func TestExtractMetadata_PromptLogging_OFF(t *testing.T) {
	reqBody := []byte(`{"model":"gpt-4o","messages":[{"role":"user","content":"Hello"}]}`)
	respBody := []byte(`{"model":"gpt-4o","choices":[{"message":{"content":"Hi!"}}]}`)

	provider := &mockProvider{
		name:              "openai",
		requestModel:      "gpt-4o",
		usage:             TokenUsage{InputTokens: 10, OutputTokens: 5, TotalTokens: 15, Model: "gpt-4o"},
		promptContent:     `[{"role":"user","content":"Hello"}]`,
		completionContent: "Hi!",
	}

	wctx := &models.WorkspaceContext{
		WorkspaceID:          1,
		PromptLoggingEnabled: false,
	}

	meta := buildTestMetadata(t, reqBody, respBody, http.StatusOK, wctx, provider)

	assert.Empty(t, meta.PromptText, "prompt text must be NULL when logging is OFF")
	assert.Empty(t, meta.CompletionText, "completion text must be NULL when logging is OFF")
	assert.NotEmpty(t, meta.PromptHash, "hash must ALWAYS be computed regardless of logging flag")
}

// UT-EXT-4: Error response → status:"error", errorType and errorMessage populated
func TestExtractMetadata_ErrorResponse_LoggedWithErrorStatus(t *testing.T) {
	reqBody := []byte(`{"model":"gpt-4o","messages":[{"role":"user","content":"Hello"}]}`)
	respBody := []byte(`{"error":{"type":"rate_limit_exceeded","message":"Too many requests"}}`)

	provider := &mockProvider{
		name:          "openai",
		requestModel:  "gpt-4o",
		errorCode:     "rate_limit_exceeded",
		promptContent: `[{"role":"user","content":"Hello"}]`,
	}

	wctx := &models.WorkspaceContext{WorkspaceID: 1}

	meta := buildTestMetadata(t, reqBody, respBody, http.StatusTooManyRequests, wctx, provider)

	assert.Equal(t, "error", meta.Status)
	assert.Equal(t, "rate_limit_exceeded", meta.ErrorType)
	assert.Equal(t, "Too many requests", meta.ErrorMessage)
	assert.Equal(t, http.StatusTooManyRequests, meta.HTTPStatus)
	assert.Equal(t, 0, meta.PromptTokens)
	assert.Equal(t, 0, meta.CompletionTokens)
}

// UT-EXT-5: Custom tags captured from request headers
func TestExtractMetadata_CustomTags(t *testing.T) {
	reqBody := []byte(`{"model":"gpt-4o","messages":[]}`)
	respBody := []byte(`{"model":"gpt-4o"}`)

	provider := &mockProvider{
		name:         "openai",
		requestModel: "gpt-4o",
		usage:        TokenUsage{Model: "gpt-4o"},
	}
	wctx := &models.WorkspaceContext{WorkspaceID: 1}

	req := httptest.NewRequest(http.MethodPost, "/v1/openai/chat/completions", nil)
	req.Header.Set("X-Preto-Feature", "chat-assistant")
	req.Header.Set("X-Preto-User-Id", "user_42")
	req.Header.Set("X-Preto-Environment", "staging")

	resp := &http.Response{StatusCode: http.StatusOK}
	meta, err := ExtractMetadata(req, resp, reqBody, respBody, provider, wctx, uuid.New(), time.Now())
	require.NoError(t, err)

	assert.Equal(t, "chat-assistant", meta.Feature)
	assert.Equal(t, "user_42", meta.EndUserID)
	assert.Equal(t, "staging", meta.Environment)
}

// UT-EXT-6: No X-Preto-Environment header → Environment field is empty
func TestExtractMetadata_DefaultEnvironment(t *testing.T) {
	reqBody := []byte(`{"model":"gpt-4o","messages":[]}`)
	respBody := []byte(`{"model":"gpt-4o"}`)

	provider := &mockProvider{name: "openai", requestModel: "gpt-4o", usage: TokenUsage{Model: "gpt-4o"}}
	wctx := &models.WorkspaceContext{WorkspaceID: 1}

	meta := buildTestMetadata(t, reqBody, respBody, http.StatusOK, wctx, provider)

	assert.Empty(t, meta.Environment, "extractor leaves environment empty; DB default applies at write time")
}

// UT-EXT-7: ModelRequested from request, ModelUsed from response (Gap-7)
func TestExtractMetadata_ModelNormalization(t *testing.T) {
	reqBody := []byte(`{"model":"gpt-4o-2024-11-20","messages":[]}`)
	respBody := []byte(`{}`)

	provider := &mockProvider{
		name:         "openai",
		requestModel: "gpt-4o-2024-11-20",
		usage:        TokenUsage{Model: "gpt-4o"}, // response contains normalized name
	}
	wctx := &models.WorkspaceContext{WorkspaceID: 1}

	meta := buildTestMetadata(t, reqBody, respBody, http.StatusOK, wctx, provider)

	assert.Equal(t, "gpt-4o-2024-11-20", meta.ModelRequested, "raw request model used for pricing lookup")
	assert.Equal(t, "gpt-4o", meta.ModelUsed, "response model stored in ClickHouse")
}

// UT-EXT-8: stream:true in request body sets IsStreaming
func TestExtractMetadata_StreamingRequest(t *testing.T) {
	reqBody := []byte(`{"model":"gpt-4o","messages":[],"stream":true}`)
	respBody := []byte(`{}`)

	provider := &mockProvider{name: "openai", requestModel: "gpt-4o", usage: TokenUsage{Model: "gpt-4o"}}
	wctx := &models.WorkspaceContext{WorkspaceID: 1}

	meta := buildTestMetadata(t, reqBody, respBody, http.StatusOK, wctx, provider)

	assert.True(t, meta.IsStreaming)
}
