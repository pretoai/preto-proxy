package planlimits

import (
	"context"
	"fmt"
	"time"

	"github.com/preto-ai/preto-proxy/internal/models"
	"github.com/preto-ai/preto-proxy/pkg/redis"
	"go.uber.org/zap"
)

// BudgetMode represents the budget enforcement mode
type BudgetMode string

const (
	BudgetModeNone BudgetMode = "none" // No enforcement
	BudgetModeSoft BudgetMode = "soft" // Log but don't block
	BudgetModeHard BudgetMode = "hard" // Block with 429
)

// BudgetCheckResult is the result of a budget check
type BudgetCheckResult struct {
	Exceeded bool
	Mode     BudgetMode
	SpendUSD float64
	LimitUSD float64
}

// Checker checks plan limits for workspaces
// Gap #5: Plan limits NEVER block requests - they only control logging
type Checker struct {
	redis  *redis.Client
	logger *zap.Logger
}

// NewChecker creates a new plan limit checker
func NewChecker(redis *redis.Client, logger *zap.Logger) *Checker {
	return &Checker{
		redis:  redis,
		logger: logger,
	}
}

// CheckPlanLimit checks if a workspace has exceeded its plan limit
// Gap #5: Returns (shouldLog bool, error)
// - If within limit: shouldLog=true
// - If over limit: shouldLog=false, increments untracked counter
// - Never returns an error that would block the request
func (c *Checker) CheckPlanLimit(ctx context.Context, workspace *models.WorkspaceContext) bool {
	// If no plan limit set, allow logging
	if workspace.PlanLimit == 0 {
		return true
	}

	// Check if over limit
	if workspace.CurrentUsage >= workspace.PlanLimit {
		c.logger.Warn("workspace exceeded plan limit",
			zap.Int64("workspace_id", workspace.WorkspaceID),
			zap.Int64("plan_limit", workspace.PlanLimit),
			zap.Int64("current_usage", workspace.CurrentUsage),
		)

		// Gap #5: Increment untracked requests counter
		go c.incrementUntrackedRequests(fmt.Sprintf("%d", workspace.WorkspaceID))

		// Return false = skip logging
		return false
	}

	// Within limit - allow logging
	return true
}

// Gap #5: Increment untracked requests counter (fire-and-forget)
func (c *Checker) incrementUntrackedRequests(workspaceID string) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()

	// Get current month key
	monthKey := fmt.Sprintf("untracked:%s:%s", workspaceID, time.Now().Format("2006-01"))

	_, err := c.redis.Incr(ctx, monthKey)
	if err != nil {
		c.logger.Error("failed to increment untracked requests",
			zap.Error(err),
			zap.String("workspace_id", workspaceID),
		)
		return
	}

	// Set expiration (90 days)
	c.redis.Expire(ctx, monthKey, 90*24*time.Hour)
}

// GetUntrackedRequests retrieves the count of untracked requests
func (c *Checker) GetUntrackedRequests(ctx context.Context, workspaceID string, month time.Time) (int64, error) {
	monthKey := fmt.Sprintf("untracked:%s:%s", workspaceID, month.Format("2006-01"))

	count, err := c.redis.Client().Get(ctx, monthKey).Int64()
	if err != nil {
		// Key not found = 0 untracked requests
		return 0, nil
	}

	return count, nil
}

// ReserveBudget reserves estimated cost before forwarding the request.
// Returns (result, error). If hard block exceeded, caller should return 429.
func (c *Checker) ReserveBudget(ctx context.Context, workspaceID string, mode BudgetMode, limitUSD float64, estimatedCostUSD float64) (BudgetCheckResult, error) {
	if mode == BudgetModeNone || limitUSD <= 0 {
		return BudgetCheckResult{Exceeded: false}, nil
	}

	monthKey := c.monthlySpendKey(workspaceID)

	// Atomically increment and get new value
	newVal, err := c.redis.Client().IncrByFloat(ctx, monthKey, estimatedCostUSD).Result()
	if err != nil {
		// Redis failure - allow request (fail open)
		c.logger.Error("failed to reserve budget", zap.Error(err), zap.String("workspace_id", workspaceID))
		return BudgetCheckResult{Exceeded: false}, nil
	}

	// Set TTL on first write (90 days)
	c.redis.Client().Expire(ctx, monthKey, 90*24*time.Hour)

	if newVal > limitUSD {
		return BudgetCheckResult{
			Exceeded: true,
			Mode:     mode,
			SpendUSD: newVal,
			LimitUSD: limitUSD,
		}, nil
	}

	return BudgetCheckResult{
		Exceeded: false,
		Mode:     mode,
		SpendUSD: newVal,
		LimitUSD: limitUSD,
	}, nil
}

// SettleBudget adjusts the spend counter from estimated to actual cost.
// Called async after response completes.
func (c *Checker) SettleBudget(ctx context.Context, workspaceID string, estimatedCostUSD, actualCostUSD float64) error {
	delta := actualCostUSD - estimatedCostUSD
	if delta == 0 {
		return nil
	}
	monthKey := c.monthlySpendKey(workspaceID)
	_, err := c.redis.Client().IncrByFloat(ctx, monthKey, delta).Result()
	return err
}

// ReleaseBudget releases the reservation when a request fails.
func (c *Checker) ReleaseBudget(ctx context.Context, workspaceID string, estimatedCostUSD float64) error {
	monthKey := c.monthlySpendKey(workspaceID)
	_, err := c.redis.Client().IncrByFloat(ctx, monthKey, -estimatedCostUSD).Result()
	return err
}

// GetMonthlySpend returns the current monthly spend in USD for a workspace.
func (c *Checker) GetMonthlySpend(ctx context.Context, workspaceID string) (float64, error) {
	monthKey := c.monthlySpendKey(workspaceID)
	val, err := c.redis.Client().Get(ctx, monthKey).Float64()
	if err != nil {
		return 0, nil // Key not found = zero spend
	}
	return val, nil
}

func (c *Checker) monthlySpendKey(workspaceID string) string {
	return fmt.Sprintf("ws:%s:monthly_spend:%s", workspaceID, time.Now().Format("2006-01"))
}
