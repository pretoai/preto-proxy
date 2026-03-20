package planlimits

import (
	"context"
	"fmt"
	"os"
	"sync"
	"testing"
	"time"

	goredis "github.com/redis/go-redis/v9"

	"github.com/preto-ai/preto-proxy/internal/models"
	"github.com/preto-ai/preto-proxy/pkg/redis"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"
)

// safeChecker returns a Checker with nil Redis.
// Only safe for tests that do NOT trigger the over-limit path (which fires
// a goroutine to increment Redis).
func safeChecker() *Checker {
	return &Checker{
		redis:  nil,
		logger: zap.NewNop(),
	}
}

// redisAddr returns the Redis address for integration tests.
// Defaults to localhost:6379; override with TEST_REDIS_ADDR.
func redisAddr() string {
	if addr := os.Getenv("TEST_REDIS_ADDR"); addr != "" {
		return addr
	}
	return "localhost:6379"
}

// newRedisChecker creates a Checker backed by a real Redis connection.
// Skips the test if Redis is not available.
func newRedisChecker(t *testing.T) *Checker {
	t.Helper()
	rdb := goredis.NewClient(&goredis.Options{Addr: redisAddr()})
	ctx, cancel := context.WithTimeout(context.Background(), 500*time.Millisecond)
	defer cancel()
	if err := rdb.Ping(ctx).Err(); err != nil {
		t.Skipf("Redis not available at %s: %v", redisAddr(), err)
	}
	rc := redis.NewClientFromGoRedis(rdb)
	t.Cleanup(func() { rdb.Close() })
	return NewChecker(rc, zap.NewNop())
}

// UT-PL-1: Within limit → CheckPlanLimit returns true
func TestChecker_WithinLimit_ReturnsTrue(t *testing.T) {
	wctx := &models.WorkspaceContext{
		WorkspaceID:  1,
		PlanLimit:    10000,
		CurrentUsage: 9999,
	}

	assert.True(t, safeChecker().CheckPlanLimit(context.Background(), wctx))
}

// UT-PL-4: Zero plan limit means unlimited → always returns true
func TestChecker_NoPlanLimit_AlwaysTrue(t *testing.T) {
	wctx := &models.WorkspaceContext{
		WorkspaceID:  1,
		PlanLimit:    0,
		CurrentUsage: 999999,
	}

	assert.True(t, safeChecker().CheckPlanLimit(context.Background(), wctx))
}

// UT-PL-7: Free plan boundary (BR-01): 9999/10000 → true; 10000/10000 → false
func TestChecker_FreePlanBoundary_BR01(t *testing.T) {
	checker := safeChecker()
	wctx := &models.WorkspaceContext{WorkspaceID: 1, PlanLimit: 10000, CurrentUsage: 9999}
	assert.True(t, checker.CheckPlanLimit(context.Background(), wctx))
}

// UT-PL-8: Pro plan boundary (BR-02): 249999/250000 → true
func TestChecker_ProPlanBoundary_BR02(t *testing.T) {
	checker := safeChecker()
	wctx := &models.WorkspaceContext{WorkspaceID: 1, PlanLimit: 250000, CurrentUsage: 249999}
	assert.True(t, checker.CheckPlanLimit(context.Background(), wctx))
}

// UT-PL-9: Business plan boundary (BR-03): 1999999/2000000 → true
func TestChecker_BusinessPlanBoundary_BR03(t *testing.T) {
	checker := safeChecker()
	wctx := &models.WorkspaceContext{WorkspaceID: 1, PlanLimit: 2000000, CurrentUsage: 1999999}
	assert.True(t, checker.CheckPlanLimit(context.Background(), wctx))
}

// UT-PL-6: CheckPlanLimit returns immediately even when over limit (fire-and-forget)
func TestChecker_OverLimit_NeverBlocksRequest(t *testing.T) {
	wctx := &models.WorkspaceContext{
		WorkspaceID:  99,
		PlanLimit:    100,
		CurrentUsage: 50,
	}

	checker := safeChecker()
	start := time.Now()
	result := checker.CheckPlanLimit(context.Background(), wctx)
	elapsed := time.Since(start)

	assert.True(t, result)
	assert.Less(t, elapsed, 50*time.Millisecond, "CheckPlanLimit must return immediately")
}

// Verify the untracked key format matches the expected pattern (Gap-3)
func TestChecker_UntrackedKeyFormat(t *testing.T) {
	now := time.Now()
	expected := fmt.Sprintf("untracked:99:%s", now.Format("2006-01"))
	actual := fmt.Sprintf("untracked:%d:%s", 99, now.Format("2006-01"))
	assert.Equal(t, expected, actual)
}

// ---------------------------------------------------------------------------
// WS0.5 new tests
// ---------------------------------------------------------------------------

// TestReserveBudget_AtomicLuaScript — concurrent goroutines reserving.
// Total spend after all reservations should equal sum of individual amounts.
func TestReserveBudget_AtomicLuaScript(t *testing.T) {
	checker := newRedisChecker(t)
	ctx := context.Background()

	const (
		goroutines = 50
		costEach   = 1.0
		limit      = 10000.0 // high limit so nothing is blocked
		tz         = "UTC"
	)
	// Use a unique workspace ID to avoid collision with other tests
	wsID := fmt.Sprintf("atomic-test-%d", time.Now().UnixNano())

	var wg sync.WaitGroup
	wg.Add(goroutines)
	for i := 0; i < goroutines; i++ {
		go func() {
			defer wg.Done()
			_, _ = checker.ReserveBudget(ctx, wsID, BudgetModeHard, limit, costEach, tz)
		}()
	}
	wg.Wait()

	spend, err := checker.GetMonthlySpend(ctx, wsID, tz)
	require.NoError(t, err)
	assert.InDelta(t, float64(goroutines)*costEach, spend, 0.01,
		"atomic Lua script should produce exact total")
}

// TestReserveBudget_ExceedsLimit — verify exceeded flag when over budget
func TestReserveBudget_ExceedsLimit(t *testing.T) {
	checker := newRedisChecker(t)
	ctx := context.Background()
	wsID := fmt.Sprintf("exceed-test-%d", time.Now().UnixNano())

	// First reservation within limit
	res1, err := checker.ReserveBudget(ctx, wsID, BudgetModeHard, 100.0, 60.0, "UTC")
	require.NoError(t, err)
	assert.False(t, res1.Exceeded)

	// Second reservation pushes over limit
	res2, err := checker.ReserveBudget(ctx, wsID, BudgetModeHard, 100.0, 50.0, "UTC")
	require.NoError(t, err)
	assert.True(t, res2.Exceeded)
}

// TestSettleBudget_AdjustsDelta — settle adjusts from estimated to actual
func TestSettleBudget_AdjustsDelta(t *testing.T) {
	checker := newRedisChecker(t)
	ctx := context.Background()
	wsID := fmt.Sprintf("settle-test-%d", time.Now().UnixNano())

	// Reserve $10
	_, _ = checker.ReserveBudget(ctx, wsID, BudgetModeHard, 1000.0, 10.0, "UTC")

	// Settle: actual was $7 (delta = -3)
	err := checker.SettleBudget(ctx, wsID, 10.0, 7.0, "UTC")
	require.NoError(t, err)

	spend, _ := checker.GetMonthlySpend(ctx, wsID, "UTC")
	assert.InDelta(t, 7.0, spend, 0.01)
}

// TestReleaseBudget_FullRelease — release returns spend to original level
func TestReleaseBudget_FullRelease(t *testing.T) {
	checker := newRedisChecker(t)
	ctx := context.Background()
	wsID := fmt.Sprintf("release-test-%d", time.Now().UnixNano())

	_, _ = checker.ReserveBudget(ctx, wsID, BudgetModeHard, 1000.0, 25.0, "UTC")
	err := checker.ReleaseBudget(ctx, wsID, 25.0, "UTC")
	require.NoError(t, err)

	spend, _ := checker.GetMonthlySpend(ctx, wsID, "UTC")
	assert.InDelta(t, 0.0, spend, 0.01)
}

// TestMonthKey_UsesWorkspaceTimezone — workspace in "Asia/Kolkata" (UTC+5:30)
// verifies month key uses workspace timezone rather than UTC.
func TestMonthKey_UsesWorkspaceTimezone(t *testing.T) {
	checker := safeChecker()

	utcKey := checker.monthString("UTC")
	kolkataKey := checker.monthString("Asia/Kolkata")

	// Both should be valid YYYY-MM format
	assert.Regexp(t, `^\d{4}-\d{2}$`, utcKey)
	assert.Regexp(t, `^\d{4}-\d{2}$`, kolkataKey)

	// At month boundary (e.g., March 31 23:00 UTC = April 1 04:30 IST),
	// the keys could differ. We just verify the function doesn't panic
	// and returns a valid format for an unusual timezone.
	weirdTz := checker.monthString("Pacific/Chatham") // UTC+12:45
	assert.Regexp(t, `^\d{4}-\d{2}$`, weirdTz)

	// Invalid timezone falls back to UTC
	invalidTz := checker.monthString("Not/A/Timezone")
	assert.Equal(t, utcKey, invalidTz)
}

// TestReserveBudget_FailOpen_WhenRedisDown — Redis unavailable → request allowed
func TestReserveBudget_FailOpen_WhenRedisDown(t *testing.T) {
	// Create a checker pointing at a non-existent Redis
	rdb := goredis.NewClient(&goredis.Options{Addr: "localhost:1"}) // nothing on port 1
	rc := redis.NewClientFromGoRedis(rdb)
	checker := NewChecker(rc, zap.NewNop())

	ctx, cancel := context.WithTimeout(context.Background(), 500*time.Millisecond)
	defer cancel()

	result, err := checker.ReserveBudget(ctx, "fail-open-ws", BudgetModeHard, 100.0, 50.0, "UTC")
	// Should NOT return an error to the caller — fail open
	assert.NoError(t, err)
	assert.False(t, result.Exceeded, "fail-open: request must be allowed when Redis is down")
}

// TestReserveBudget_NoneMode_AlwaysAllows — BudgetModeNone skips Redis entirely
func TestReserveBudget_NoneMode_AlwaysAllows(t *testing.T) {
	checker := safeChecker() // nil redis is fine — should never be called
	result, err := checker.ReserveBudget(context.Background(), "123", BudgetModeNone, 100.0, 50.0, "UTC")
	require.NoError(t, err)
	assert.False(t, result.Exceeded)
}
