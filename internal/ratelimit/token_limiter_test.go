package ratelimit

import (
	"context"
	"testing"

	"github.com/alicebob/miniredis/v2"
	goredis "github.com/redis/go-redis/v9"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"
)

func newTestKeyRateLimiter(t *testing.T) (*KeyRateLimiter, *miniredis.Miniredis) {
	t.Helper()
	mr := miniredis.RunT(t)
	rdb := goredis.NewClient(&goredis.Options{Addr: mr.Addr()})
	t.Cleanup(func() { rdb.Close() })
	return NewKeyRateLimiter(rdb, zap.NewNop()), mr
}

// TestTPM_UnderLimit_Allowed - per-key TPM under limit
func TestKeyTPM_UnderLimit_Allowed(t *testing.T) {
	limiter, _ := newTestKeyRateLimiter(t)
	ctx := context.Background()

	res, err := limiter.CheckKeyTPM(ctx, "keyhash-1", 5000, 10000)
	require.NoError(t, err)
	assert.True(t, res.Allowed)
	assert.Equal(t, int64(5000), res.CurrentTPM)
}

// TestTPM_OverLimit_429WithRetryAfter - per-key TPM over limit returns retry-after
func TestKeyTPM_OverLimit_429WithRetryAfter(t *testing.T) {
	limiter, _ := newTestKeyRateLimiter(t)
	ctx := context.Background()

	// Fill to limit
	res, err := limiter.CheckKeyTPM(ctx, "keyhash-2", 10000, 10000)
	require.NoError(t, err)
	assert.True(t, res.Allowed)

	// Over limit
	res, err = limiter.CheckKeyTPM(ctx, "keyhash-2", 1, 10000)
	require.NoError(t, err)
	assert.False(t, res.Allowed)
	assert.Greater(t, res.RetryAfterSec, int64(0))
}

// TestKeyRPM_UnderLimit - per-key RPM under limit
func TestKeyRPM_UnderLimit(t *testing.T) {
	limiter, _ := newTestKeyRateLimiter(t)
	ctx := context.Background()

	res, err := limiter.CheckKeyRPM(ctx, "keyhash-3", 100)
	require.NoError(t, err)
	assert.True(t, res.Allowed)
}

// TestKeyTPM_NullLimit_Unlimited - limit=0 means unlimited
func TestKeyTPM_NullLimit_Unlimited(t *testing.T) {
	limiter, _ := newTestKeyRateLimiter(t)
	ctx := context.Background()

	res, err := limiter.CheckKeyTPM(ctx, "keyhash-4", 999999, 0)
	require.NoError(t, err)
	assert.True(t, res.Allowed)
}

// TestKeyTPM_IsolatedFromWorkspace - key and workspace counters are separate
func TestKeyTPM_IsolatedFromWorkspace(t *testing.T) {
	mr := miniredis.RunT(t)
	rdb := goredis.NewClient(&goredis.Options{Addr: mr.Addr()})
	t.Cleanup(func() { rdb.Close() })

	keyLimiter := NewKeyRateLimiter(rdb, zap.NewNop())
	wsLimiter := NewTPMLimiter(rdb, zap.NewNop())
	ctx := context.Background()

	// Fill workspace TPM to near limit
	_, err := wsLimiter.CheckTPM(ctx, "workspace", "ws-99", 9000, 10000)
	require.NoError(t, err)

	// Key should still be allowed (different entity type)
	res, err := keyLimiter.CheckKeyTPM(ctx, "keyhash-in-ws-99", 9000, 10000)
	require.NoError(t, err)
	assert.True(t, res.Allowed)
}
