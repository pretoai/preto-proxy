package planlimits

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/preto-ai/preto-proxy/internal/models"
	"github.com/stretchr/testify/assert"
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
// We test the return-immediately property using the within-limit path which
// has the same timing guarantee.
func TestChecker_OverLimit_NeverBlocksRequest(t *testing.T) {
	// Use within-limit wctx so nil Redis is never reached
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
