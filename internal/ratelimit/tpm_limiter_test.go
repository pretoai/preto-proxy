package ratelimit

import (
	"context"
	"sync"
	"testing"

	"github.com/alicebob/miniredis/v2"
	goredis "github.com/redis/go-redis/v9"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"
)

func newTestTPMLimiter(t *testing.T) (*TPMLimiter, *miniredis.Miniredis) {
	t.Helper()
	mr := miniredis.RunT(t)
	rdb := goredis.NewClient(&goredis.Options{Addr: mr.Addr()})
	t.Cleanup(func() { rdb.Close() })
	return NewTPMLimiter(rdb, zap.NewNop()), mr
}

// TestWorkspaceTPM_UnderLimit - 100k limit, 50k used, 10k request = allowed
func TestWorkspaceTPM_UnderLimit(t *testing.T) {
	limiter, _ := newTestTPMLimiter(t)
	ctx := context.Background()

	// Pre-fill 50k tokens
	res, err := limiter.CheckTPM(ctx, "workspace", "ws-1", 50000, 100000)
	require.NoError(t, err)
	assert.True(t, res.Allowed)

	// Request 10k more - should be allowed (60k < 100k)
	res, err = limiter.CheckTPM(ctx, "workspace", "ws-1", 10000, 100000)
	require.NoError(t, err)
	assert.True(t, res.Allowed)
	assert.Equal(t, int64(60000), res.CurrentTPM)
}

// TestWorkspaceTPM_OverLimit_429 - 100k limit, 95k used, 10k request = blocked
func TestWorkspaceTPM_OverLimit_429(t *testing.T) {
	limiter, _ := newTestTPMLimiter(t)
	ctx := context.Background()

	// Pre-fill 95k tokens
	res, err := limiter.CheckTPM(ctx, "workspace", "ws-2", 95000, 100000)
	require.NoError(t, err)
	assert.True(t, res.Allowed)

	// Request 10k more - should be blocked (95k + 10k > 100k)
	res, err = limiter.CheckTPM(ctx, "workspace", "ws-2", 10000, 100000)
	require.NoError(t, err)
	assert.False(t, res.Allowed)
	assert.Equal(t, int64(95000), res.CurrentTPM)
	assert.Greater(t, res.RetryAfterSec, int64(0))
}

// TestWorkspaceTPM_LuaAtomicity - concurrent goroutines, verify counter correct
func TestWorkspaceTPM_LuaAtomicity(t *testing.T) {
	limiter, _ := newTestTPMLimiter(t)
	ctx := context.Background()

	const (
		goroutines = 100
		tokensEach = int64(1000)
		limit      = int64(1000000) // high limit so nothing is blocked
	)

	var wg sync.WaitGroup
	wg.Add(goroutines)
	for i := 0; i < goroutines; i++ {
		go func() {
			defer wg.Done()
			_, _ = limiter.CheckTPM(ctx, "workspace", "ws-atomic", tokensEach, limit)
		}()
	}
	wg.Wait()

	// Verify: all goroutines should have incremented, total = 100 * 1000 = 100000
	res, err := limiter.CheckTPM(ctx, "workspace", "ws-atomic", 0, limit)
	require.NoError(t, err)
	assert.Equal(t, int64(goroutines)*tokensEach, res.CurrentTPM)
}

// TestWorkspaceTPM_NullLimit_Unlimited - limit=0 = always allowed
func TestWorkspaceTPM_NullLimit_Unlimited(t *testing.T) {
	limiter, _ := newTestTPMLimiter(t)
	ctx := context.Background()

	res, err := limiter.CheckTPM(ctx, "workspace", "ws-unlimited", 999999, 0)
	require.NoError(t, err)
	assert.True(t, res.Allowed)
}

// TestRPM_UnderLimit_Allowed - RPM counter works
func TestRPM_UnderLimit_Allowed(t *testing.T) {
	limiter, _ := newTestTPMLimiter(t)
	ctx := context.Background()

	// Under limit: 5 requests, limit 10
	for i := 0; i < 5; i++ {
		res, err := limiter.CheckRPM(ctx, "workspace", "ws-rpm", 10)
		require.NoError(t, err)
		assert.True(t, res.Allowed)
	}

	// 5 more to reach limit
	for i := 0; i < 5; i++ {
		_, _ = limiter.CheckRPM(ctx, "workspace", "ws-rpm", 10)
	}

	// 11th request should be blocked
	res, err := limiter.CheckRPM(ctx, "workspace", "ws-rpm", 10)
	require.NoError(t, err)
	assert.False(t, res.Allowed)
}

// TestRecordTokens_AdjustsCounter - adjusts from estimated to actual
func TestRecordTokens_AdjustsCounter(t *testing.T) {
	limiter, _ := newTestTPMLimiter(t)
	ctx := context.Background()

	// Estimated 1000 tokens
	res, err := limiter.CheckTPM(ctx, "workspace", "ws-adjust", 1000, 100000)
	require.NoError(t, err)
	assert.True(t, res.Allowed)
	assert.Equal(t, int64(1000), res.CurrentTPM)

	// Actual was 800 (delta = -200)
	err = limiter.RecordTokens(ctx, "workspace", "ws-adjust", 1000, 800)
	require.NoError(t, err)

	// Check current count is 800
	res, err = limiter.CheckTPM(ctx, "workspace", "ws-adjust", 0, 100000)
	require.NoError(t, err)
	assert.Equal(t, int64(800), res.CurrentTPM)
}

// TestRecordTokens_NoDelta_NoOp - zero delta is a no-op
func TestRecordTokens_NoDelta_NoOp(t *testing.T) {
	limiter, _ := newTestTPMLimiter(t)
	ctx := context.Background()

	err := limiter.RecordTokens(ctx, "workspace", "ws-noop", 500, 500)
	require.NoError(t, err)
}
