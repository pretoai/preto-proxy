// +build integration

package integration

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/preto-ai/preto-proxy/internal/config"
	"github.com/preto-ai/preto-proxy/internal/health"
	"github.com/preto-ai/preto-proxy/internal/proxy"
	"github.com/preto-ai/preto-proxy/internal/server"
	"go.uber.org/zap"
)

func TestProxyIntegration_ChatCompletion(t *testing.T) {
	// Create mock OpenAI server
	mockServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Verify request was forwarded correctly
		if r.URL.Path != "/v1/chat/completions" {
			t.Errorf("expected path /v1/chat/completions, got %s", r.URL.Path)
		}

		// Verify X-Preto headers were stripped
		if r.Header.Get("X-Preto-Key") != "" {
			t.Error("X-Preto-Key should have been stripped")
		}

		// Return mock response
		resp := map[string]interface{}{
			"id":      "test-123",
			"object":  "chat.completion",
			"created": 1677858242,
			"model":   "gpt-4o-mini",
			"choices": []map[string]interface{}{
				{
					"index": 0,
					"message": map[string]interface{}{
						"role":    "assistant",
						"content": "Test response",
					},
					"finish_reason": "stop",
				},
			},
			"usage": map[string]interface{}{
				"prompt_tokens":     10,
				"completion_tokens": 5,
				"total_tokens":      15,
			},
		}

		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(resp)
	}))
	defer mockServer.Close()

	// Create logger
	logger, _ := zap.NewDevelopment()

	// Create OpenAI provider pointing to mock server
	provider, err := proxy.NewOpenAIProvider(mockServer.URL)
	if err != nil {
		t.Fatalf("failed to create provider: %v", err)
	}

	// Create proxy handler
	openaiCfg := config.OpenAIConfig{
		BaseURL:         mockServer.URL,
		MaxIdleConns:    10,
		MaxConnsPerHost: 10,
	}
	openaiCfg.Timeout.Connect = 10000000000    // 10s
	openaiCfg.Timeout.Read = 120000000000      // 120s

	proxyHandler := proxy.NewHandler(provider, openaiCfg, logger)

	// Create test router (without health handler for simplicity)
	healthHandler := &health.Handler{} // Mock
	router := server.NewRouter(healthHandler, proxyHandler, logger)

	// Create test request
	reqBody := map[string]interface{}{
		"model": "gpt-4o-mini",
		"messages": []map[string]string{
			{"role": "user", "content": "Hello"},
		},
	}
	body, _ := json.Marshal(reqBody)

	req := httptest.NewRequest("POST", "/v1/openai/chat/completions", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Preto-Key", "pk_test_123") // Should be stripped

	// Execute request
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)

	// Verify response
	if w.Code != http.StatusOK {
		t.Errorf("expected status 200, got %d", w.Code)
	}

	// Verify X-Preto headers in response
	if w.Header().Get("X-Preto-Request-Id") == "" {
		t.Error("expected X-Preto-Request-Id header in response")
	}

	// Verify response body
	var resp map[string]interface{}
	if err := json.NewDecoder(w.Body).Decode(&resp); err != nil {
		t.Fatalf("failed to decode response: %v", err)
	}

	if resp["id"] != "test-123" {
		t.Errorf("expected id test-123, got %v", resp["id"])
	}
}
