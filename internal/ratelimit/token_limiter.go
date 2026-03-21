package ratelimit

import (
	"context"

	goredis "github.com/redis/go-redis/v9"
	"go.uber.org/zap"
)

// KeyRateLimiter enforces per-API-key TPM and RPM limits
type KeyRateLimiter struct {
	tpm *TPMLimiter
}

// NewKeyRateLimiter creates a rate limiter for per-key enforcement
func NewKeyRateLimiter(redis *goredis.Client, logger *zap.Logger) *KeyRateLimiter {
	return &KeyRateLimiter{
		tpm: NewTPMLimiter(redis, logger),
	}
}

// CheckKeyTPM checks per-key TPM limit
func (k *KeyRateLimiter) CheckKeyTPM(ctx context.Context, keyHash string, estimatedTokens int64, limit int64) (*TPMCheckResult, error) {
	return k.tpm.CheckTPM(ctx, "apikey", keyHash, estimatedTokens, limit)
}

// CheckKeyRPM checks per-key RPM limit
func (k *KeyRateLimiter) CheckKeyRPM(ctx context.Context, keyHash string, limit int64) (*TPMCheckResult, error) {
	return k.tpm.CheckRPM(ctx, "apikey", keyHash, limit)
}
