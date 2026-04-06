package routing

import (
	"context"
	"fmt"
	"sync"
	"time"

	goredis "github.com/redis/go-redis/v9"
	"go.uber.org/zap"
)

// RetriableStatus returns true for HTTP status codes that warrant a fallback attempt.
// Covers provider overload (429), server errors (500, 502, 503, 504), and timeouts (524).
func RetriableStatus(statusCode int) bool {
	switch statusCode {
	case 429, 500, 502, 503, 504, 524:
		return true
	default:
		return false
	}
}

// WorkspaceFallbackConfig holds a workspace-level explicit fallback chain.
// Unlike the equivalence-based FallbackChain (which auto-detects cross-provider
// equivalents), this allows operators to specify exact provider+model targets.
type WorkspaceFallbackConfig struct {
	Enabled    bool
	MaxRetries int
	CooldownMs int
	Chain      []WorkspaceFallbackTarget
}

// WorkspaceFallbackTarget is a single entry in a workspace fallback chain.
type WorkspaceFallbackTarget struct {
	Provider string
	Model    string
	Priority int
}

// FallbackAttempt records the outcome of one fallback try.
type FallbackAttempt struct {
	Provider   string
	Model      string
	StatusCode int
	Error      string
	LatencyMs  int64
}

// WorkspaceFallbackResult is the outcome of executing a workspace fallback chain.
type WorkspaceFallbackResult struct {
	Succeeded        bool
	FinalProvider    string
	FinalModel       string
	Attempts         []FallbackAttempt
	ResponseBody     []byte
	ResponseHeaders  map[string]string
	ResponseStatus   int
}

// FallbackChain manages cross-provider fallback sequences.
//
// When a primary provider returns a retryable error (429, 500, 503),
// the chain selects the next available equivalent model from another
// provider, skipping any providers that are currently in cooldown.
type FallbackChain struct {
	redis        goredis.Cmdable
	logger       *zap.Logger
	cooldownTime time.Duration
	equivalences map[string][]ModelEquivalent
	mu           sync.RWMutex
}

// ModelEquivalent represents a model hosted on a specific provider.
type ModelEquivalent struct {
	Provider string
	Model    string
}

// FallbackResult captures the outcome of a fallback attempt.
type FallbackResult struct {
	UsedFallback    bool
	FinalProvider   string
	FinalModel      string
	AttemptsMade    int
	FailedProviders []string
}

// NewFallbackChain creates a new FallbackChain.
func NewFallbackChain(redis goredis.Cmdable, logger *zap.Logger) *FallbackChain {
	return &FallbackChain{
		redis:        redis,
		logger:       logger,
		cooldownTime: 60 * time.Second,
		equivalences: defaultEquivalences(),
	}
}

// NewFallbackChainWithCooldown creates a FallbackChain with a custom cooldown duration.
func NewFallbackChainWithCooldown(redis goredis.Cmdable, logger *zap.Logger, cooldown time.Duration) *FallbackChain {
	return &FallbackChain{
		redis:        redis,
		logger:       logger,
		cooldownTime: cooldown,
		equivalences: defaultEquivalences(),
	}
}

// GetFallbacks returns ordered fallback options for a model,
// excluding the original provider and any providers in cooldown.
func (fc *FallbackChain) GetFallbacks(ctx context.Context, provider, model string) []ModelEquivalent {
	fc.mu.RLock()
	defer fc.mu.RUnlock()

	key := normalizeModelKey(model)
	equivalents := fc.equivalences[key]

	var available []ModelEquivalent
	for _, eq := range equivalents {
		if eq.Provider == provider {
			continue
		}
		if fc.isInCooldown(ctx, eq.Provider) {
			fc.logger.Debug("provider in cooldown, skipping",
				zap.String("provider", eq.Provider),
				zap.String("model", eq.Model),
			)
			continue
		}
		available = append(available, eq)
	}
	return available
}

// MarkProviderFailed puts a provider in cooldown so it is skipped
// during fallback selection until the cooldown expires.
func (fc *FallbackChain) MarkProviderFailed(ctx context.Context, provider string) {
	key := fmt.Sprintf("provider_cooldown:%s", provider)
	fc.redis.Set(ctx, key, "1", fc.cooldownTime)
	fc.logger.Info("provider marked as failed, entering cooldown",
		zap.String("provider", provider),
		zap.Duration("cooldown", fc.cooldownTime),
	)
}

// IsProviderInCooldown checks whether a provider is currently in cooldown.
func (fc *FallbackChain) IsProviderInCooldown(ctx context.Context, provider string) bool {
	return fc.isInCooldown(ctx, provider)
}

// SetEquivalences replaces the default equivalence map with a custom one.
// This is useful for workspace-specific model mappings.
func (fc *FallbackChain) SetEquivalences(equivs map[string][]ModelEquivalent) {
	fc.mu.Lock()
	defer fc.mu.Unlock()
	fc.equivalences = equivs
}

func (fc *FallbackChain) isInCooldown(ctx context.Context, provider string) bool {
	key := fmt.Sprintf("provider_cooldown:%s", provider)
	exists, err := fc.redis.Exists(ctx, key).Result()
	if err != nil {
		// Fail open: if Redis is unavailable, don't skip the provider
		return false
	}
	return exists > 0
}

func normalizeModelKey(model string) string {
	// Normalize model names for equivalence lookup.
	// Currently returns as-is; can be extended to handle aliases.
	return model
}
