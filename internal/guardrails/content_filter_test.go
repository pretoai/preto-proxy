package guardrails

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"go.uber.org/zap"
)

// TestKeywordBlocklist_BlocksMatchingContent verifies blocked keywords are caught
func TestKeywordBlocklist_BlocksMatchingContent(t *testing.T) {
	logger := zap.NewNop()
	cf := NewContentFilter([]string{"hack", "exploit"}, "", logger)

	result := cf.Filter(context.Background(), "how to hack a system")

	assert.True(t, result.Blocked)
	assert.Equal(t, "content matches blocked keyword", result.Reason)
}

// TestKeywordBlocklist_AllowsCleanContent verifies clean content passes through
func TestKeywordBlocklist_AllowsCleanContent(t *testing.T) {
	logger := zap.NewNop()
	cf := NewContentFilter([]string{"hack", "exploit"}, "", logger)

	result := cf.Filter(context.Background(), "how to cook pasta")

	assert.False(t, result.Blocked)
}

// TestKeywordBlocklist_CaseInsensitive verifies matching is case-insensitive
func TestKeywordBlocklist_CaseInsensitive(t *testing.T) {
	logger := zap.NewNop()
	cf := NewContentFilter([]string{"hack"}, "", logger)

	result := cf.Filter(context.Background(), "HACK the planet")

	assert.True(t, result.Blocked)
}

// TestExternalWebhook_Timeout_FailOpen verifies webhook timeout allows content through
func TestExternalWebhook_Timeout_FailOpen(t *testing.T) {
	// Use a server that blocks until a channel signals, so we can clean up quickly
	unblock := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		<-unblock
		w.WriteHeader(http.StatusOK)
	}))
	defer func() {
		close(unblock) // unblock the handler so server can close quickly
		server.Close()
	}()

	logger := zap.NewNop()
	cf := NewContentFilter(nil, server.URL, logger)

	// Use a context with a short deadline to trigger timeout
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()

	result := cf.Filter(ctx, "some content")

	// Should fail open (allow) on timeout
	assert.False(t, result.Blocked, "webhook timeout should fail open")
}

// TestExternalWebhook_Forbidden_Blocks verifies 403 from webhook blocks content
func TestExternalWebhook_Forbidden_Blocks(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusForbidden)
	}))
	defer server.Close()

	logger := zap.NewNop()
	cf := NewContentFilter(nil, server.URL, logger)

	result := cf.Filter(context.Background(), "some content")

	assert.True(t, result.Blocked)
	assert.Equal(t, "blocked by external content filter", result.Reason)
}
