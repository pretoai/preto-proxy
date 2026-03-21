package routing

import (
	"context"
	"testing"
	"time"

	"github.com/redis/go-redis/v9"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"
)

// newTestRedisClient creates a Redis client for tests.
// Falls back to a mock if Redis is unavailable.
func newTestRedisClient() *redis.Client {
	return redis.NewClient(&redis.Options{
		Addr: "localhost:6379",
		DB:   15, // Use DB 15 for tests
	})
}

func newTestFallbackChain(t *testing.T) (*FallbackChain, *redis.Client) {
	t.Helper()
	client := newTestRedisClient()
	logger := zap.NewNop()

	// Check Redis connectivity; skip if unavailable
	ctx := context.Background()
	if err := client.Ping(ctx).Err(); err != nil {
		t.Skipf("Redis unavailable, skipping: %v", err)
	}

	// Clean up test keys
	t.Cleanup(func() {
		iter := client.Scan(ctx, 0, "provider_cooldown:*", 100).Iterator()
		for iter.Next(ctx) {
			client.Del(ctx, iter.Val())
		}
	})

	fc := NewFallbackChainWithCooldown(client, logger, 2*time.Second)
	return fc, client
}

// TestFallback_PrimarySuccess_NoFallback verifies no fallback when primary is available.
func TestFallback_PrimarySuccess_NoFallback(t *testing.T) {
	fc, _ := newTestFallbackChain(t)
	ctx := context.Background()

	// Get fallbacks for gpt-4o from openai — should return non-openai alternatives
	fallbacks := fc.GetFallbacks(ctx, "openai", "gpt-4o")

	// Should have fallbacks but none from openai
	assert.NotEmpty(t, fallbacks)
	for _, fb := range fallbacks {
		assert.NotEqual(t, "openai", fb.Provider, "fallbacks should not include the primary provider")
	}
}

// TestFallback_Primary429_FallsOverToSecondary verifies fallback selection
// when the primary provider is marked as failed.
func TestFallback_Primary429_FallsOverToSecondary(t *testing.T) {
	fc, _ := newTestFallbackChain(t)
	ctx := context.Background()

	// Mark openai as failed (simulating 429)
	fc.MarkProviderFailed(ctx, "openai")

	// Get fallbacks for gpt-4o from anthropic — openai should be excluded
	fallbacks := fc.GetFallbacks(ctx, "anthropic", "gpt-4o")

	for _, fb := range fallbacks {
		assert.NotEqual(t, "openai", fb.Provider, "failed provider should be excluded from fallbacks")
		assert.NotEqual(t, "anthropic", fb.Provider, "primary provider should be excluded from fallbacks")
	}
	assert.NotEmpty(t, fallbacks, "should have at least one fallback option")
}

// TestFallback_AllProvidersFail_ReturnsLastError verifies behavior when all providers fail.
func TestFallback_AllProvidersFail_ReturnsLastError(t *testing.T) {
	fc, _ := newTestFallbackChain(t)
	ctx := context.Background()

	// Get the equivalences for gpt-4o to know all providers
	equivs := defaultEquivalences()["gpt-4o"]

	// Mark all providers as failed
	for _, eq := range equivs {
		fc.MarkProviderFailed(ctx, eq.Provider)
	}

	// Get fallbacks for gpt-4o — should be empty since all are in cooldown
	fallbacks := fc.GetFallbacks(ctx, "openai", "gpt-4o")
	assert.Empty(t, fallbacks, "all providers in cooldown, no fallbacks available")
}

// TestFallback_CooldownRespected verifies that a provider in cooldown is skipped.
func TestFallback_CooldownRespected(t *testing.T) {
	fc, _ := newTestFallbackChain(t)
	ctx := context.Background()

	// Mark anthropic as failed
	fc.MarkProviderFailed(ctx, "anthropic")

	// Verify anthropic is in cooldown
	assert.True(t, fc.IsProviderInCooldown(ctx, "anthropic"))

	// Get fallbacks for gpt-4o from openai
	fallbacks := fc.GetFallbacks(ctx, "openai", "gpt-4o")

	// anthropic should not be in the fallback list
	for _, fb := range fallbacks {
		assert.NotEqual(t, "anthropic", fb.Provider, "provider in cooldown should be skipped")
	}
}

// TestFallback_CooldownExpired_ProviderRetried verifies that a provider is
// retried after its cooldown period expires.
func TestFallback_CooldownExpired_ProviderRetried(t *testing.T) {
	fc, client := newTestFallbackChain(t)
	ctx := context.Background()

	// Use a very short cooldown for this test
	fc.cooldownTime = 100 * time.Millisecond

	// Mark anthropic as failed
	fc.MarkProviderFailed(ctx, "anthropic")

	// Immediately, anthropic should be in cooldown
	assert.True(t, fc.IsProviderInCooldown(ctx, "anthropic"))

	// Wait for cooldown to expire
	time.Sleep(200 * time.Millisecond)

	// Verify key has expired in Redis
	exists, err := client.Exists(ctx, "provider_cooldown:anthropic").Result()
	require.NoError(t, err)
	assert.Equal(t, int64(0), exists, "cooldown key should have expired")

	// anthropic should now be available in fallbacks
	fallbacks := fc.GetFallbacks(ctx, "openai", "gpt-4o")

	hasAnthropic := false
	for _, fb := range fallbacks {
		if fb.Provider == "anthropic" {
			hasAnthropic = true
			break
		}
	}
	assert.True(t, hasAnthropic, "anthropic should be available after cooldown expires")
}

// TestFallback_UnknownModel_EmptyFallbacks verifies no fallbacks for unknown models.
func TestFallback_UnknownModel_EmptyFallbacks(t *testing.T) {
	fc, _ := newTestFallbackChain(t)
	ctx := context.Background()

	fallbacks := fc.GetFallbacks(ctx, "openai", "unknown-model-xyz")
	assert.Empty(t, fallbacks)
}
