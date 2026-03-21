package integrations

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"
)

func testLogger() *zap.Logger {
	l, _ := zap.NewDevelopment()
	return l
}

func TestLangfuse_TraceIngestion(t *testing.T) {
	var mu sync.Mutex
	var receivedBody map[string]interface{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]interface{}
		err := json.NewDecoder(r.Body).Decode(&body)
		require.NoError(t, err)
		mu.Lock()
		receivedBody = body
		mu.Unlock()
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()

	client := NewLangfuseClient(&LangfuseConfig{
		PublicKey:     "pk-test",
		SecretKey:     "sk-test",
		Host:          server.URL,
		Enabled:       true,
		BatchSize:     1, // Flush after 1 event
		FlushInterval: 1 * time.Minute,
	}, testLogger())
	require.NotNil(t, client)
	defer client.Stop()

	client.LogTrace(map[string]interface{}{
		"type": "trace-create",
		"body": map[string]interface{}{"name": "test-trace"},
	})

	// Wait for async flush
	time.Sleep(200 * time.Millisecond)

	mu.Lock()
	defer mu.Unlock()
	assert.NotNil(t, receivedBody)
	batch, ok := receivedBody["batch"].([]interface{})
	assert.True(t, ok)
	assert.Len(t, batch, 1)
}

func TestLangfuse_BatchFlush_After100Events(t *testing.T) {
	var flushCount atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		flushCount.Add(1)
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()

	client := NewLangfuseClient(&LangfuseConfig{
		PublicKey:     "pk-test",
		SecretKey:     "sk-test",
		Host:          server.URL,
		Enabled:       true,
		BatchSize:     100,
		FlushInterval: 1 * time.Minute, // Long interval so only batch size triggers
	}, testLogger())
	require.NotNil(t, client)
	defer client.Stop()

	for i := 0; i < 100; i++ {
		client.LogTrace(map[string]interface{}{"id": i})
	}

	// Wait for async flush
	time.Sleep(500 * time.Millisecond)

	assert.GreaterOrEqual(t, flushCount.Load(), int32(1))
}

func TestLangfuse_BatchFlush_After5Seconds(t *testing.T) {
	var flushCount atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		flushCount.Add(1)
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()

	client := NewLangfuseClient(&LangfuseConfig{
		PublicKey:     "pk-test",
		SecretKey:     "sk-test",
		Host:          server.URL,
		Enabled:       true,
		BatchSize:     1000,                   // Large batch so size doesn't trigger
		FlushInterval: 100 * time.Millisecond, // Short interval for testing
	}, testLogger())
	require.NotNil(t, client)
	defer client.Stop()

	client.LogTrace(map[string]interface{}{"id": 1})

	// Wait for timer-based flush
	time.Sleep(300 * time.Millisecond)

	assert.GreaterOrEqual(t, flushCount.Load(), int32(1))
}

func TestLangfuse_AuthHeaders(t *testing.T) {
	var mu sync.Mutex
	var authHeader string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		authHeader = r.Header.Get("Authorization")
		mu.Unlock()
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()

	client := NewLangfuseClient(&LangfuseConfig{
		PublicKey:     "pk-lf-abc123",
		SecretKey:     "sk-lf-xyz789",
		Host:          server.URL,
		Enabled:       true,
		BatchSize:     1,
		FlushInterval: 1 * time.Minute,
	}, testLogger())
	require.NotNil(t, client)
	defer client.Stop()

	client.LogTrace(map[string]interface{}{"test": true})

	time.Sleep(200 * time.Millisecond)

	// Basic auth header should be present
	mu.Lock()
	defer mu.Unlock()
	assert.NotEmpty(t, authHeader)
	assert.Contains(t, authHeader, "Basic ")
}

func TestLangfuse_Disabled_NoTraffic(t *testing.T) {
	client := NewLangfuseClient(&LangfuseConfig{
		PublicKey: "pk-test",
		SecretKey: "sk-test",
		Enabled:   false,
	}, testLogger())

	assert.Nil(t, client)
}

func TestLangfuse_EmptyPublicKey_NoTraffic(t *testing.T) {
	client := NewLangfuseClient(&LangfuseConfig{
		PublicKey: "",
		SecretKey: "sk-test",
		Enabled:   true,
	}, testLogger())

	assert.Nil(t, client)
}
