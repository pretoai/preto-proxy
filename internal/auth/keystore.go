package auth

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/preto-ai/preto-proxy/internal/models"
	"github.com/preto-ai/preto-proxy/pkg/redis"
	"go.uber.org/zap"
)

var (
	// Gap #7: API key format validation
	apiKeyRegex = regexp.MustCompile(`^pk_(live|test)_[a-zA-Z0-9]{32}$`)
)

// KeyStore handles API key validation and caching
type KeyStore struct {
	pg     *pgxpool.Pool
	redis  *redis.Client
	crypto *Crypto
	logger *zap.Logger
}

// NewKeyStore creates a new key store
func NewKeyStore(pg *pgxpool.Pool, redis *redis.Client, crypto *Crypto, logger *zap.Logger) *KeyStore {
	return &KeyStore{
		pg:     pg,
		redis:  redis,
		crypto: crypto,
		logger: logger,
	}
}

// ValidateAndGetWorkspace validates an API key and returns workspace context
// Gap #6: Uses Redis caching with 5min TTL
func (ks *KeyStore) ValidateAndGetWorkspace(ctx context.Context, apiKey string) (*models.WorkspaceContext, error) {
	// Gap #7: Validate API key format before DB lookup
	if !apiKeyRegex.MatchString(apiKey) {
		return nil, fmt.Errorf("invalid API key format")
	}

	// Check Redis cache first
	cacheKey := fmt.Sprintf("apikey:%s", HashAPIKey(apiKey))
	cached, err := ks.redis.Get(ctx, cacheKey)
	if err == nil && cached != "" {
		var workspace models.WorkspaceContext
		if err := json.Unmarshal([]byte(cached), &workspace); err == nil {
			ks.logger.Debug("cache hit for API key")
			// Gap #6: Fire-and-forget async update of last_used_at
			go ks.updateLastUsedAt(apiKey)
			return &workspace, nil
		}
	}

	// Cache miss - lookup in PostgreSQL
	keyHash := HashAPIKey(apiKey)

	var workspaceCtx models.WorkspaceContext
	var keyID int64
	var workspaceID int64
	var isActive bool
	var promptLoggingEnabled bool

	query := `
		SELECT
			ak.id,
			ak.workspace_id,
			ak.is_active,
			COALESCE(w.log_prompts, true) as prompt_logging_enabled,
			COALESCE(w.monthly_budget, 0) as plan_limit,
			0 as current_usage
		FROM preto_api_keys ak
		LEFT JOIN workspaces w ON w.id = ak.workspace_id
		WHERE ak.key_hash = $1
	`

	err = ks.pg.QueryRow(ctx, query, keyHash).Scan(
		&keyID,
		&workspaceID,
		&isActive,
		&promptLoggingEnabled,
		&workspaceCtx.PlanLimit,
		&workspaceCtx.CurrentUsage,
	)

	if err != nil {
		ks.logger.Warn("database query failed",
			zap.Error(err),
			zap.String("query", query),
			zap.String("key_hash", keyHash),
		)
		return nil, fmt.Errorf("API key not found or invalid")
	}

	if !isActive {
		return nil, fmt.Errorf("API key has been revoked")
	}

	workspaceCtx.APIKeyID = keyID
	workspaceCtx.WorkspaceID = workspaceID
	workspaceCtx.PromptLoggingEnabled = promptLoggingEnabled

	// Check for stored provider key
	var encryptedKey string
	err = ks.pg.QueryRow(ctx, `
		SELECT encrypted_key
		FROM stored_provider_keys
		WHERE workspace_id = $1 AND provider = $2 AND is_active = true
	`, workspaceID, "openai").Scan(&encryptedKey)

	if err == nil {
		// Decrypt provider key
		decrypted, err := ks.crypto.Decrypt(encryptedKey)
		if err == nil {
			workspaceCtx.HasProviderKey = true
			workspaceCtx.ProviderKey = decrypted
		}
	}

	// Cache for 5 minutes (Gap #6)
	cacheData, _ := json.Marshal(workspaceCtx)
	ks.redis.Set(ctx, cacheKey, string(cacheData), 5*time.Minute)

	// Gap #6: Fire-and-forget async update of last_used_at
	go ks.updateLastUsedAt(apiKey)

	return &workspaceCtx, nil
}

// Gap #6: Async fire-and-forget update of last_used_at
func (ks *KeyStore) updateLastUsedAt(apiKey string) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()

	keyHash := HashAPIKey(apiKey)

	_, err := ks.pg.Exec(ctx, `
		UPDATE preto_api_keys
		SET last_used_at = NOW()
		WHERE key_hash = $1
	`, keyHash)

	if err != nil {
		ks.logger.Warn("failed to update last_used_at",
			zap.Error(err),
		)
	}
}
