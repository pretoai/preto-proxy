package ratelimit

import (
	"context"
	"fmt"
	"time"

	goredis "github.com/redis/go-redis/v9"
	"go.uber.org/zap"
)

// Lua script for atomic check-and-increment TPM counter
// Returns: {allowed (0/1), current_count, retry_after_seconds}
var tpmCheckScript = `
local key = KEYS[1]
local tokens = tonumber(ARGV[1])
local limit = tonumber(ARGV[2])
local window = tonumber(ARGV[3])

local current = tonumber(redis.call('GET', key) or '0')

if current + tokens > limit then
    local ttl = redis.call('TTL', key)
    if ttl < 0 then ttl = window end
    return {0, current, ttl}
end

local new_val = redis.call('INCRBY', key, tokens)
if new_val == tokens then
    redis.call('EXPIRE', key, window)
end

return {1, new_val, 0}
`

// TPMLimiter enforces tokens-per-minute limits
type TPMLimiter struct {
	redis  *goredis.Client
	logger *zap.Logger
	window time.Duration
}

// TPMCheckResult is the result of a TPM check
type TPMCheckResult struct {
	Allowed       bool
	CurrentTPM    int64
	RetryAfterSec int64
}

// NewTPMLimiter creates a new TPM rate limiter
func NewTPMLimiter(redis *goredis.Client, logger *zap.Logger) *TPMLimiter {
	return &TPMLimiter{
		redis:  redis,
		logger: logger,
		window: 60 * time.Second,
	}
}

// CheckTPM checks if a request with estimated tokens is within the TPM limit.
// This is a pre-flight check using estimated token count.
func (l *TPMLimiter) CheckTPM(ctx context.Context, entityType, entityID string, estimatedTokens int64, limit int64) (*TPMCheckResult, error) {
	if limit <= 0 {
		return &TPMCheckResult{Allowed: true}, nil
	}

	key := l.tpmKey(entityType, entityID)

	result, err := l.redis.Eval(ctx, tpmCheckScript, []string{key},
		estimatedTokens, limit, int(l.window.Seconds()),
	).Result()
	if err != nil {
		// Fail open on Redis error
		l.logger.Error("TPM check failed, allowing request", zap.Error(err))
		return &TPMCheckResult{Allowed: true}, nil
	}

	vals, ok := result.([]interface{})
	if !ok || len(vals) < 3 {
		return &TPMCheckResult{Allowed: true}, nil
	}

	allowed := vals[0].(int64) == 1
	currentTPM := vals[1].(int64)
	retryAfter := vals[2].(int64)

	return &TPMCheckResult{
		Allowed:       allowed,
		CurrentTPM:    currentTPM,
		RetryAfterSec: retryAfter,
	}, nil
}

// RecordTokens records actual token usage after response.
// Adjusts the counter from estimated to actual.
func (l *TPMLimiter) RecordTokens(ctx context.Context, entityType, entityID string, estimatedTokens, actualTokens int64) error {
	delta := actualTokens - estimatedTokens
	if delta == 0 {
		return nil
	}

	key := l.tpmKey(entityType, entityID)
	_, err := l.redis.IncrBy(ctx, key, delta).Result()
	return err
}

// CheckRPM checks requests-per-minute limit
func (l *TPMLimiter) CheckRPM(ctx context.Context, entityType, entityID string, limit int64) (*TPMCheckResult, error) {
	if limit <= 0 {
		return &TPMCheckResult{Allowed: true}, nil
	}

	key := l.rpmKey(entityType, entityID)

	result, err := l.redis.Eval(ctx, tpmCheckScript, []string{key},
		1, limit, int(l.window.Seconds()),
	).Result()
	if err != nil {
		l.logger.Error("RPM check failed, allowing request", zap.Error(err))
		return &TPMCheckResult{Allowed: true}, nil
	}

	vals, ok := result.([]interface{})
	if !ok || len(vals) < 3 {
		return &TPMCheckResult{Allowed: true}, nil
	}

	return &TPMCheckResult{
		Allowed:       vals[0].(int64) == 1,
		CurrentTPM:    vals[1].(int64),
		RetryAfterSec: vals[2].(int64),
	}, nil
}

func (l *TPMLimiter) tpmKey(entityType, entityID string) string {
	minute := time.Now().UTC().Format("200601021504")
	return fmt.Sprintf("tpm:%s:%s:%s", entityType, entityID, minute)
}

func (l *TPMLimiter) rpmKey(entityType, entityID string) string {
	minute := time.Now().UTC().Format("200601021504")
	return fmt.Sprintf("rpm:%s:%s:%s", entityType, entityID, minute)
}
