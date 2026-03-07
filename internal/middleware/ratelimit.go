package middleware

import (
	"context"
	"fmt"
	"net/http"
	"time"

	"github.com/preto-ai/preto-proxy/internal/config"
	"github.com/preto-ai/preto-proxy/internal/models"
	"github.com/preto-ai/preto-proxy/pkg/httputil"
	"github.com/preto-ai/preto-proxy/pkg/redis"
	"go.uber.org/zap"
)

// RateLimiter implements per-workspace rate limiting using Redis
type RateLimiter struct {
	redis  *redis.Client
	config config.RateLimitConfig
	logger *zap.Logger
}

// NewRateLimiter creates a new rate limiter
func NewRateLimiter(redis *redis.Client, cfg config.RateLimitConfig, logger *zap.Logger) *RateLimiter {
	return &RateLimiter{
		redis:  redis,
		config: cfg,
		logger: logger,
	}
}

// Middleware enforces rate limiting and sets X-RateLimit-* response headers.
func (rl *RateLimiter) Middleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		workspaceCtx := GetWorkspaceContext(r.Context())
		if workspaceCtx == nil {
			httputil.ErrorResponse(w, models.ErrUnauthorized)
			return
		}

		wsID := fmt.Sprintf("%d", workspaceCtx.WorkspaceID)
		now := time.Now()

		// --- Per-second check ---
		secCount, secErr := rl.increment(r.Context(), fmt.Sprintf("rl_sec:%s:%d", wsID, now.Unix()), time.Second*2)
		if secErr != nil {
			rl.logger.Error("rate limit check failed", zap.Error(secErr), zap.String("workspace_id", wsID))
			next.ServeHTTP(w, r) // fail open
			return
		}

		// --- Per-minute check ---
		minKey := fmt.Sprintf("rl_min:%s:%d", wsID, now.Unix()/60)
		minCount, minErr := rl.increment(r.Context(), minKey, time.Second*61)
		if minErr != nil {
			rl.logger.Error("rate limit check failed", zap.Error(minErr), zap.String("workspace_id", wsID))
			next.ServeHTTP(w, r)
			return
		}

		// Set standard rate-limit headers (always, not just on rejection)
		secLimit := rl.config.Burst
		secRemaining := secLimit - int(secCount)
		if secRemaining < 0 {
			secRemaining = 0
		}
		resetAt := now.Unix() + 1
		w.Header().Set("X-RateLimit-Limit", fmt.Sprintf("%d", secLimit))
		w.Header().Set("X-RateLimit-Remaining", fmt.Sprintf("%d", secRemaining))
		w.Header().Set("X-RateLimit-Reset", fmt.Sprintf("%d", resetAt))
		w.Header().Set("X-RateLimit-Limit-Minute", fmt.Sprintf("%d", rl.config.RequestsPerMinute))
		w.Header().Set("X-RateLimit-Remaining-Minute", fmt.Sprintf("%d", max(0, rl.config.RequestsPerMinute-int(minCount))))

		// Enforce per-second burst limit
		if int(secCount) > rl.config.Burst {
			rl.logger.Warn("rate limit exceeded (per-second)", zap.String("workspace_id", wsID), zap.Int64("count", secCount))
			httputil.ErrorResponse(w, models.ErrRateLimitExceededResponse(1))
			return
		}

		// Enforce per-minute limit
		if rl.config.RequestsPerMinute > 0 && int(minCount) > rl.config.RequestsPerMinute {
			rl.logger.Warn("rate limit exceeded (per-minute)", zap.String("workspace_id", wsID), zap.Int64("count", minCount))
			httputil.ErrorResponse(w, models.ErrRateLimitExceededResponse(int(60-now.Unix()%60)))
			return
		}

		next.ServeHTTP(w, r)
	})
}

// increment atomically increments a Redis counter and sets its TTL on first write.
func (rl *RateLimiter) increment(ctx context.Context, key string, ttl time.Duration) (int64, error) {
	count, err := rl.redis.Client().Incr(ctx, key).Result()
	if err != nil {
		return 0, err
	}
	if count == 1 {
		rl.redis.Client().Expire(ctx, key, ttl)
	}
	return count, nil
}

func max(a, b int) int {
	if a > b {
		return a
	}
	return b
}
