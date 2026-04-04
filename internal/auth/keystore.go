package auth

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/preto-ai/preto-proxy/internal/logging"
	"github.com/preto-ai/preto-proxy/internal/models"
	"github.com/preto-ai/preto-proxy/pkg/redis"
	"go.uber.org/zap"
)

var (
	// Gap #7: API key format validation
	apiKeyRegex = regexp.MustCompile(`^pk_(live|test)_[a-zA-Z0-9]{32}$`)
)

// cachedWorkspace is the Redis-safe representation of a WorkspaceContext.
// Provider keys are stored AES-GCM encrypted — never plaintext in Redis.
type cachedWorkspace struct {
	WorkspaceID               int64
	APIKeyID                  int64
	PromptLoggingEnabled      bool
	PlanLimit                 int64
	HasProviderKey            bool
	EncryptedKeys             map[string]string // provider → AES-GCM ciphertext
	GuardrailsEnabled         bool
	PIIMaskingTemplate        string
	DocumentPIIMaskingEnabled bool
}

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

// ValidateAndGetWorkspace validates an API key and returns workspace context.
// Uses Redis caching with a 5-minute TTL. Provider keys are never stored in
// Redis in plaintext — they are AES-GCM encrypted before caching and decrypted
// on retrieval. CurrentUsage is always read fresh from Redis (not from the cache)
// so plan-limit checks reflect actual accumulated spend.
func (ks *KeyStore) ValidateAndGetWorkspace(ctx context.Context, apiKey string) (*models.WorkspaceContext, error) {
	if !apiKeyRegex.MatchString(apiKey) {
		return nil, fmt.Errorf("invalid API key format")
	}

	cacheKey := fmt.Sprintf("apikey:%s", HashAPIKey(apiKey))

	// --- Cache hit path ---
	if cached, err := ks.redis.Get(ctx, cacheKey); err == nil && cached != "" {
		var cw cachedWorkspace
		if err := json.Unmarshal([]byte(cached), &cw); err == nil {
			workspaceCtx := &models.WorkspaceContext{
				WorkspaceID:               cw.WorkspaceID,
				APIKeyID:                  cw.APIKeyID,
				PromptLoggingEnabled:      cw.PromptLoggingEnabled,
				PlanLimit:                 cw.PlanLimit,
				HasProviderKey:            cw.HasProviderKey,
				GuardrailsEnabled:         cw.GuardrailsEnabled,
				PIIMaskingTemplate:        cw.PIIMaskingTemplate,
				DocumentPIIMaskingEnabled: cw.DocumentPIIMaskingEnabled,
			}
			// Decrypt cached provider keys
			if len(cw.EncryptedKeys) > 0 {
				workspaceCtx.ProviderKeys = make(map[string]string, len(cw.EncryptedKeys))
				for provider, enc := range cw.EncryptedKeys {
					if plain, decErr := ks.crypto.Decrypt(enc); decErr == nil {
						workspaceCtx.ProviderKeys[provider] = plain
					}
				}
				if key, ok := workspaceCtx.ProviderKeys["openai"]; ok {
					workspaceCtx.ProviderKey = key
				}
			}
			// Always read current spend fresh — cache TTL would make it stale
			workspaceCtx.CurrentUsage = ks.readMonthlyCostCents(ctx, cw.WorkspaceID)
			ks.logger.Debug("cache hit for API key")
			go ks.updateLastUsedAt(apiKey)
			return workspaceCtx, nil
		}
	}

	// --- Cache miss: lookup in PostgreSQL ---
	keyHash := HashAPIKey(apiKey)

	var (
		workspaceCtx              models.WorkspaceContext
		keyID, workspaceID        int64
		isActive                  bool
		promptLoggingEnabled      bool
		guardrailsEnabled         bool
		piiMaskingTemplate        string
		documentPIIMaskingEnabled bool
	)

	query := `
		SELECT
			ak.id,
			ak.workspace_id,
			ak.is_active,
			COALESCE(w.log_prompts, true)                          AS prompt_logging_enabled,
			COALESCE(w.monthly_budget, 0)                          AS plan_limit,
			COALESCE(gc.pii_masking_enabled, false)                AS guardrails_enabled,
			COALESCE(w.pii_masking_template, 'observe')            AS pii_masking_template,
			COALESCE(w.document_pii_masking_enabled, false)        AS document_pii_masking_enabled
		FROM preto_api_keys ak
		LEFT JOIN workspaces w ON w.id = ak.workspace_id
		LEFT JOIN guardrail_configs gc ON gc.workspace_id = w.id
		WHERE ak.key_hash = $1
	`
	err := ks.pg.QueryRow(ctx, query, keyHash).Scan(
		&keyID,
		&workspaceID,
		&isActive,
		&promptLoggingEnabled,
		&workspaceCtx.PlanLimit,
		&guardrailsEnabled,
		&piiMaskingTemplate,
		&documentPIIMaskingEnabled,
	)
	if err != nil {
		ks.logger.Warn("database query failed",
			zap.Error(err),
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
	workspaceCtx.GuardrailsEnabled = guardrailsEnabled
	workspaceCtx.PIIMaskingTemplate = piiMaskingTemplate
	workspaceCtx.DocumentPIIMaskingEnabled = documentPIIMaskingEnabled

	// Load all active stored provider keys
	cw := cachedWorkspace{
		WorkspaceID:               workspaceID,
		APIKeyID:                  keyID,
		PromptLoggingEnabled:      promptLoggingEnabled,
		PlanLimit:                 workspaceCtx.PlanLimit,
		GuardrailsEnabled:         guardrailsEnabled,
		PIIMaskingTemplate:        piiMaskingTemplate,
		DocumentPIIMaskingEnabled: documentPIIMaskingEnabled,
	}
	rows, rowsErr := ks.pg.Query(ctx, `
		SELECT provider, encrypted_key
		FROM stored_provider_keys
		WHERE workspace_id = $1 AND is_active = true
	`, workspaceID)
	if rowsErr == nil {
		defer rows.Close()
		providerKeys := make(map[string]string)
		encryptedKeys := make(map[string]string)
		for rows.Next() {
			var provider, encryptedKey string
			if scanErr := rows.Scan(&provider, &encryptedKey); scanErr != nil {
				continue
			}
			plain, decErr := ks.crypto.Decrypt(encryptedKey)
			if decErr != nil {
				continue
			}
			providerKeys[provider] = plain
			// Re-encrypt with a fresh nonce for Redis storage
			if reenc, encErr := ks.crypto.Encrypt(plain); encErr == nil {
				encryptedKeys[provider] = reenc
			}
		}
		if len(providerKeys) > 0 {
			workspaceCtx.HasProviderKey = true
			workspaceCtx.ProviderKeys = providerKeys
			if key, ok := providerKeys["openai"]; ok {
				workspaceCtx.ProviderKey = key
			}
			cw.HasProviderKey = true
			cw.EncryptedKeys = encryptedKeys
		}
	}

	// Read current monthly spend from Redis
	workspaceCtx.CurrentUsage = ks.readMonthlyCostCents(ctx, workspaceID)

	// Cache the safe struct (encrypted keys, no plaintext) for 5 minutes
	if data, marshalErr := json.Marshal(cw); marshalErr == nil {
		ks.redis.Set(ctx, cacheKey, string(data), 5*time.Minute)
	}

	go ks.updateLastUsedAt(apiKey)
	return &workspaceCtx, nil
}

// readMonthlyCostCents reads the accumulated monthly cost (in cents) from Redis.
// Returns 0 if the key doesn't exist yet (no spend this month).
func (ks *KeyStore) readMonthlyCostCents(ctx context.Context, workspaceID int64) int64 {
	key := logging.MonthlyCostKey(workspaceID)
	val, err := ks.redis.Get(ctx, key)
	if err != nil {
		return 0
	}
	cents, _ := strconv.ParseInt(val, 10, 64)
	return cents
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
