package planlimits

import (
	"context"
	"fmt"
	"time"

	"github.com/preto-ai/preto-proxy/pkg/redis"
	"go.uber.org/zap"
)

// KeyBudgetChecker enforces per-API-key monthly budgets
type KeyBudgetChecker struct {
	redis  *redis.Client
	logger *zap.Logger
}

// NewKeyBudgetChecker creates a new per-key budget checker
func NewKeyBudgetChecker(redis *redis.Client, logger *zap.Logger) *KeyBudgetChecker {
	return &KeyBudgetChecker{redis: redis, logger: logger}
}

// CheckKeyBudget checks if a per-key budget would be exceeded.
// Uses the same Lua reserve script as workspace budget for atomicity.
func (k *KeyBudgetChecker) CheckKeyBudget(ctx context.Context, keyHash string, budgetUSD float64, estimatedCostUSD float64, timezone string) (BudgetCheckResult, error) {
	if budgetUSD <= 0 {
		// No budget set = unlimited
		return BudgetCheckResult{Exceeded: false}, nil
	}

	monthKey := k.keySpendKey(keyHash, timezone)

	result, err := k.redis.Client().Eval(ctx, reserveBudgetScript, []string{monthKey},
		fmt.Sprintf("%.6f", estimatedCostUSD),
		fmt.Sprintf("%.6f", budgetUSD),
	).Result()
	if err != nil {
		k.logger.Error("key budget check failed, allowing", zap.Error(err))
		return BudgetCheckResult{Exceeded: false}, nil
	}

	vals, ok := result.([]interface{})
	if !ok || len(vals) < 2 {
		return BudgetCheckResult{Exceeded: false}, nil
	}

	exceeded := vals[0].(int64) == 1
	spendStr, _ := vals[1].(string)
	var spendUSD float64
	fmt.Sscanf(spendStr, "%f", &spendUSD)

	return BudgetCheckResult{
		Exceeded: exceeded,
		Mode:     BudgetModeHard, // Per-key is always hard enforcement
		SpendUSD: spendUSD,
		LimitUSD: budgetUSD,
	}, nil
}

// SettleKeyBudget adjusts the spend counter from estimated to actual cost.
func (k *KeyBudgetChecker) SettleKeyBudget(ctx context.Context, keyHash string, estimatedCostUSD, actualCostUSD float64, timezone string) error {
	delta := actualCostUSD - estimatedCostUSD
	if delta == 0 {
		return nil
	}
	monthKey := k.keySpendKey(keyHash, timezone)
	_, err := k.redis.Client().IncrByFloat(ctx, monthKey, delta).Result()
	return err
}

// ReleaseKeyBudget releases the reservation when a request fails.
func (k *KeyBudgetChecker) ReleaseKeyBudget(ctx context.Context, keyHash string, estimatedCostUSD float64, timezone string) error {
	monthKey := k.keySpendKey(keyHash, timezone)
	_, err := k.redis.Client().IncrByFloat(ctx, monthKey, -estimatedCostUSD).Result()
	return err
}

// GetKeyMonthlySpend returns the current monthly spend in USD for a key.
func (k *KeyBudgetChecker) GetKeyMonthlySpend(ctx context.Context, keyHash string, timezone string) (float64, error) {
	monthKey := k.keySpendKey(keyHash, timezone)
	val, err := k.redis.Client().Get(ctx, monthKey).Float64()
	if err != nil {
		return 0, nil
	}
	return val, nil
}

func (k *KeyBudgetChecker) keySpendKey(keyHash, timezone string) string {
	loc, err := time.LoadLocation(timezone)
	if err != nil {
		return fmt.Sprintf("apikey:%s:monthly_spend:%s", keyHash, time.Now().UTC().Format("2006-01"))
	}
	return fmt.Sprintf("apikey:%s:monthly_spend:%s", keyHash, time.Now().In(loc).Format("2006-01"))
}
