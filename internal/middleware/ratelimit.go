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

// Middleware enforces rate limiting
func (rl *RateLimiter) Middleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		workspaceCtx := GetWorkspaceContext(r.Context())
		if workspaceCtx == nil {
			// Should not happen if auth middleware is in place
			httputil.ErrorResponse(w, models.ErrUnauthorized)
			return
		}

		// Check rate limit using sliding window
		allowed, err := rl.checkRateLimit(r.Context(), fmt.Sprintf("%d", workspaceCtx.WorkspaceID))
		if err != nil {
			rl.logger.Error("rate limit check failed",
				zap.Error(err),
				zap.String("workspace_id", fmt.Sprintf("%d", workspaceCtx.WorkspaceID)),
			)
			// On error, allow request (fail open)
			next.ServeHTTP(w, r)
			return
		}

		if !allowed {
			rl.logger.Warn("rate limit exceeded",
				zap.String("workspace_id", fmt.Sprintf("%d", workspaceCtx.WorkspaceID)),
			)
			httputil.ErrorResponse(w, models.ErrRateLimitExceededResponse(60))
			return
		}

		next.ServeHTTP(w, r)
	})
}

// checkRateLimit implements sliding window rate limiting
func (rl *RateLimiter) checkRateLimit(ctx context.Context, workspaceID string) (bool, error) {
	now := time.Now().Unix()
	window := int64(1) // 1 second window

	key := fmt.Sprintf("ratelimit:%s:%d", workspaceID, now)

	// Increment counter for this second
	count, err := rl.redis.Client().Incr(ctx, key).Result()
	if err != nil {
		return false, err
	}

	// Set expiration on first increment
	if count == 1 {
		rl.redis.Client().Expire(ctx, key, time.Duration(window+1)*time.Second)
	}

	// Check if over limit
	if count > int64(rl.config.Burst) {
		return false, nil
	}

	// Calculate average over the window
	if count > int64(rl.config.RequestsPerSecond) {
		// Allow burst tolerance
		if count <= int64(rl.config.Burst) {
			return true, nil
		}
		return false, nil
	}

	return true, nil
}
