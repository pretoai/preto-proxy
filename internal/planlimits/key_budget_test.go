package planlimits

import (
	"context"
	"fmt"
	"testing"
	"time"

	goredis "github.com/redis/go-redis/v9"

	"github.com/preto-ai/preto-proxy/pkg/redis"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"
)

// newRedisKeyBudgetChecker creates a KeyBudgetChecker backed by a real Redis connection.
// Skips the test if Redis is not available.
func newRedisKeyBudgetChecker(t *testing.T) *KeyBudgetChecker {
	t.Helper()
	rdb := goredis.NewClient(&goredis.Options{Addr: redisAddr()})
	ctx, cancel := context.WithTimeout(context.Background(), 500*time.Millisecond)
	defer cancel()
	if err := rdb.Ping(ctx).Err(); err != nil {
		t.Skipf("Redis not available at %s: %v", redisAddr(), err)
	}
	rc := redis.NewClientFromGoRedis(rdb)
	t.Cleanup(func() { rdb.Close() })
	return NewKeyBudgetChecker(rc, zap.NewNop())
}

// TestPerKeyBudget_UnderLimit_Allowed — spend within budget is allowed
func TestPerKeyBudget_UnderLimit_Allowed(t *testing.T) {
	checker := newRedisKeyBudgetChecker(t)
	ctx := context.Background()
	keyHash := fmt.Sprintf("key-under-%d", time.Now().UnixNano())

	result, err := checker.CheckKeyBudget(ctx, keyHash, 100.0, 50.0, "UTC")
	require.NoError(t, err)
	assert.False(t, result.Exceeded)
}

// TestPerKeyBudget_OverLimit_Rejected429 — spend over budget is blocked
func TestPerKeyBudget_OverLimit_Rejected429(t *testing.T) {
	checker := newRedisKeyBudgetChecker(t)
	ctx := context.Background()
	keyHash := fmt.Sprintf("key-over-%d", time.Now().UnixNano())

	// First reservation: $60 out of $100
	res1, err := checker.CheckKeyBudget(ctx, keyHash, 100.0, 60.0, "UTC")
	require.NoError(t, err)
	assert.False(t, res1.Exceeded)

	// Second reservation: $50 more would push to $110 > $100
	res2, err := checker.CheckKeyBudget(ctx, keyHash, 100.0, 50.0, "UTC")
	require.NoError(t, err)
	assert.True(t, res2.Exceeded)
	assert.Equal(t, BudgetModeHard, res2.Mode)
}

// TestPerKeyBudget_NullBudget_Unlimited — budget=0 means unlimited
func TestPerKeyBudget_NullBudget_Unlimited(t *testing.T) {
	checker := newRedisKeyBudgetChecker(t)
	ctx := context.Background()
	keyHash := fmt.Sprintf("key-unlimited-%d", time.Now().UnixNano())

	result, err := checker.CheckKeyBudget(ctx, keyHash, 0, 999999.0, "UTC")
	require.NoError(t, err)
	assert.False(t, result.Exceeded)
}

// TestPerKeyBudget_IsolatedFromWorkspace — key budget and workspace budget are separate
func TestPerKeyBudget_IsolatedFromWorkspace(t *testing.T) {
	rdb := goredis.NewClient(&goredis.Options{Addr: redisAddr()})
	ctx, cancel := context.WithTimeout(context.Background(), 500*time.Millisecond)
	defer cancel()
	if err := rdb.Ping(ctx).Err(); err != nil {
		t.Skipf("Redis not available at %s: %v", redisAddr(), err)
	}
	rc := redis.NewClientFromGoRedis(rdb)
	t.Cleanup(func() { rdb.Close() })

	wsChecker := NewChecker(rc, zap.NewNop())
	keyChecker := NewKeyBudgetChecker(rc, zap.NewNop())

	wsID := fmt.Sprintf("ws-iso-%d", time.Now().UnixNano())
	keyHash := fmt.Sprintf("key-iso-%d", time.Now().UnixNano())

	// Fill workspace budget near limit
	wsRes, err := wsChecker.ReserveBudget(ctx, wsID, BudgetModeHard, 100.0, 95.0, "UTC")
	require.NoError(t, err)
	assert.False(t, wsRes.Exceeded)

	// Key budget should still be independent and under its own limit
	keyRes, err := keyChecker.CheckKeyBudget(ctx, keyHash, 100.0, 50.0, "UTC")
	require.NoError(t, err)
	assert.False(t, keyRes.Exceeded, "key budget should be independent from workspace budget")
}

// TestPerKeyBudget_Settle — settle adjusts from estimated to actual
func TestPerKeyBudget_Settle(t *testing.T) {
	checker := newRedisKeyBudgetChecker(t)
	ctx := context.Background()
	keyHash := fmt.Sprintf("key-settle-%d", time.Now().UnixNano())

	// Reserve $10
	_, err := checker.CheckKeyBudget(ctx, keyHash, 1000.0, 10.0, "UTC")
	require.NoError(t, err)

	// Settle: actual was $7 (delta = -3)
	err = checker.SettleKeyBudget(ctx, keyHash, 10.0, 7.0, "UTC")
	require.NoError(t, err)

	spend, _ := checker.GetKeyMonthlySpend(ctx, keyHash, "UTC")
	assert.InDelta(t, 7.0, spend, 0.01)
}

// TestPerKeyBudget_Release — release returns spend to original level
func TestPerKeyBudget_Release(t *testing.T) {
	checker := newRedisKeyBudgetChecker(t)
	ctx := context.Background()
	keyHash := fmt.Sprintf("key-release-%d", time.Now().UnixNano())

	_, err := checker.CheckKeyBudget(ctx, keyHash, 1000.0, 25.0, "UTC")
	require.NoError(t, err)

	err = checker.ReleaseKeyBudget(ctx, keyHash, 25.0, "UTC")
	require.NoError(t, err)

	spend, _ := checker.GetKeyMonthlySpend(ctx, keyHash, "UTC")
	assert.InDelta(t, 0.0, spend, 0.01)
}

// TestPerKeyBudget_FailOpen — Redis unavailable = request allowed
func TestPerKeyBudget_FailOpen(t *testing.T) {
	rdb := goredis.NewClient(&goredis.Options{Addr: "localhost:1"}) // nothing on port 1
	rc := redis.NewClientFromGoRedis(rdb)
	checker := NewKeyBudgetChecker(rc, zap.NewNop())

	ctx, cancel := context.WithTimeout(context.Background(), 500*time.Millisecond)
	defer cancel()

	result, err := checker.CheckKeyBudget(ctx, "fail-open-key", 100.0, 50.0, "UTC")
	assert.NoError(t, err)
	assert.False(t, result.Exceeded, "fail-open: request must be allowed when Redis is down")
}
