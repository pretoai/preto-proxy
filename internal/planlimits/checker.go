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
	BudgetModeNone BudgetMode = "none"
	BudgetModeSoft BudgetMode = "soft"
	BudgetModeHard BudgetMode = "hard"

	maxRetries    = 3
	retryInterval = 100 * time.Millisecond
)

// BudgetCheckResult is the result of a budget check
type BudgetCheckResult struct {
	Exceeded bool
	Mode     BudgetMode
	SpendUSD float64
	LimitUSD float64
	// Status is the detailed budget status:
	//   "ok"           — spend < 90% of cap
	//   "approaching"  — spend between 90–100% of cap
	//   "grace"        — spend between 100–110% of cap (grace buffer, allowed)
	//   "exceeded"     — spend > 110% of cap (hard block in hard mode)
	Status string
}

// Lua script for atomic check-and-reserve: increments spend and returns new value + detailed status.
// This eliminates the TOCTOU race between reading current spend and incrementing.
// Status tiers:
//   "exceeded"   — new_val > limit * 1.1  (hard block threshold; 10% grace buffer above cap)
//   "grace"      — new_val > limit         (inside the 10% grace buffer; allow with warning)
//   "approaching"— new_val >= limit * 0.9  (within 10% of cap; allow with warning)
//   "ok"         — below 90% of cap
var reserveBudgetScript = `
local key = KEYS[1]
local amount = tonumber(ARGV[1])
local limit = tonumber(ARGV[2])

local current = tonumber(redis.call('GET', key) or '0')
local new_val = current + amount

redis.call('SET', key, tostring(new_val))
redis.call('EXPIRE', key, 7776000)

if new_val > limit * 1.1 then
    return {1, tostring(new_val), "exceeded"}
elseif new_val > limit then
    return {1, tostring(new_val), "grace"}
elseif new_val >= limit * 0.9 then
    return {0, tostring(new_val), "approaching"}
else
    return {0, tostring(new_val), "ok"}
end
`

// Checker checks plan limits for workspaces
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
func (c *Checker) CheckPlanLimit(ctx context.Context, workspace *models.WorkspaceContext) bool {
	if workspace.PlanLimit == 0 {
		return true
	}

	if workspace.CurrentUsage >= workspace.PlanLimit {
		c.logger.Warn("workspace exceeded plan limit",
			zap.Int64("workspace_id", workspace.WorkspaceID),
			zap.Int64("plan_limit", workspace.PlanLimit),
			zap.Int64("current_usage", workspace.CurrentUsage),
		)
		go c.incrementUntrackedRequests(fmt.Sprintf("%d", workspace.WorkspaceID), workspace.Timezone)
		return false
	}

	return true
}

func (c *Checker) incrementUntrackedRequests(workspaceID string, timezone string) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()

	monthKey := fmt.Sprintf("untracked:%s:%s", workspaceID, c.monthString(timezone))

	_, err := c.redis.Incr(ctx, monthKey)
	if err != nil {
		c.logger.Error("failed to increment untracked requests",
			zap.Error(err),
			zap.String("workspace_id", workspaceID),
		)
		return
	}

	c.redis.Expire(ctx, monthKey, 90*24*time.Hour)
}

// GetUntrackedRequests retrieves the count of untracked requests
func (c *Checker) GetUntrackedRequests(ctx context.Context, workspaceID string, month time.Time) (int64, error) {
	monthKey := fmt.Sprintf("untracked:%s:%s", workspaceID, month.Format("2006-01"))

	count, err := c.redis.Client().Get(ctx, monthKey).Int64()
	if err != nil {
		return 0, nil
	}

	return count, nil
}

// ReserveBudget reserves estimated cost before forwarding the request.
// Uses Lua script for atomic check-and-increment to prevent TOCTOU race conditions.
func (c *Checker) ReserveBudget(ctx context.Context, workspaceID string, mode BudgetMode, limitUSD float64, estimatedCostUSD float64, timezone string) (BudgetCheckResult, error) {
	if mode == BudgetModeNone || limitUSD <= 0 {
		return BudgetCheckResult{Exceeded: false}, nil
	}

	monthKey := c.monthlySpendKey(workspaceID, timezone)

	// Use Lua script for atomic check-and-reserve
	result, err := c.redis.Client().Eval(ctx, reserveBudgetScript, []string{monthKey},
		fmt.Sprintf("%.6f", estimatedCostUSD),
		fmt.Sprintf("%.6f", limitUSD),
	).Result()
	if err != nil {
		// Redis failure - fail open (allow request)
		c.logger.Error("failed to reserve budget (Lua)", zap.Error(err), zap.String("workspace_id", workspaceID))
		return BudgetCheckResult{Exceeded: false}, nil
	}

	// Parse Lua script result: {exceeded_int, spend_str, status_str}
	vals, ok := result.([]interface{})
	if !ok || len(vals) < 3 {
		c.logger.Error("unexpected Lua script result", zap.Any("result", result))
		return BudgetCheckResult{Exceeded: false, Status: "ok"}, nil
	}

	exceeded := vals[0].(int64) == 1
	spendStr, _ := vals[1].(string)
	status, _ := vals[2].(string)
	var spendUSD float64
	fmt.Sscanf(spendStr, "%f", &spendUSD)

	return BudgetCheckResult{
		Exceeded: exceeded,
		Mode:     mode,
		SpendUSD: spendUSD,
		LimitUSD: limitUSD,
		Status:   status,
	}, nil
}

// SettleBudget adjusts the spend counter from estimated to actual cost.
// Retries up to 3 times on failure to prevent budget ledger corruption.
func (c *Checker) SettleBudget(ctx context.Context, workspaceID string, estimatedCostUSD, actualCostUSD float64, timezone string) error {
	delta := actualCostUSD - estimatedCostUSD
	if delta == 0 {
		return nil
	}
	monthKey := c.monthlySpendKey(workspaceID, timezone)

	var lastErr error
	for attempt := 0; attempt < maxRetries; attempt++ {
		_, err := c.redis.Client().IncrByFloat(ctx, monthKey, delta).Result()
		if err == nil {
			return nil
		}
		lastErr = err
		c.logger.Warn("settle budget retry",
			zap.Int("attempt", attempt+1),
			zap.Error(err),
			zap.String("workspace_id", workspaceID),
		)
		if attempt < maxRetries-1 {
			time.Sleep(retryInterval * time.Duration(attempt+1))
		}
	}

	c.logger.Error("settle budget failed after retries",
		zap.Error(lastErr),
		zap.String("workspace_id", workspaceID),
		zap.Float64("delta", delta),
	)
	return lastErr
}

// ReleaseBudget releases the reservation when a request fails.
// Retries up to 3 times on failure.
func (c *Checker) ReleaseBudget(ctx context.Context, workspaceID string, estimatedCostUSD float64, timezone string) error {
	monthKey := c.monthlySpendKey(workspaceID, timezone)

	var lastErr error
	for attempt := 0; attempt < maxRetries; attempt++ {
		_, err := c.redis.Client().IncrByFloat(ctx, monthKey, -estimatedCostUSD).Result()
		if err == nil {
			return nil
		}
		lastErr = err
		c.logger.Warn("release budget retry",
			zap.Int("attempt", attempt+1),
			zap.Error(err),
			zap.String("workspace_id", workspaceID),
		)
		if attempt < maxRetries-1 {
			time.Sleep(retryInterval * time.Duration(attempt+1))
		}
	}

	c.logger.Error("release budget failed after retries",
		zap.Error(lastErr),
		zap.String("workspace_id", workspaceID),
	)
	return lastErr
}

// GetMonthlySpend returns the current monthly spend in USD for a workspace.
func (c *Checker) GetMonthlySpend(ctx context.Context, workspaceID string, timezone string) (float64, error) {
	monthKey := c.monthlySpendKey(workspaceID, timezone)
	val, err := c.redis.Client().Get(ctx, monthKey).Float64()
	if err != nil {
		return 0, nil
	}
	return val, nil
}

// monthString returns the current month string in the given timezone
func (c *Checker) monthString(timezone string) string {
	loc, err := time.LoadLocation(timezone)
	if err != nil {
		// Fallback to UTC if invalid timezone
		return time.Now().UTC().Format("2006-01")
	}
	return time.Now().In(loc).Format("2006-01")
}

func (c *Checker) monthlySpendKey(workspaceID string, timezone string) string {
	return fmt.Sprintf("ws:%s:monthly_spend:%s", workspaceID, c.monthString(timezone))
}
