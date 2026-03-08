package routing

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/preto-ai/preto-proxy/pkg/redis"
	"go.uber.org/zap"
)

const (
	customRulesCacheTTL = 5 * time.Minute
	customRulesCacheKey = "routing:custom_rules:%s" // workspace_id
)

// CustomRuleLoader loads custom routing rules from Redis cache.
type CustomRuleLoader struct {
	redis  *redis.Client
	logger *zap.Logger
}

// NewCustomRuleLoader creates a new loader.
func NewCustomRuleLoader(redis *redis.Client, logger *zap.Logger) *CustomRuleLoader {
	return &CustomRuleLoader{redis: redis, logger: logger}
}

// LoadRules returns custom rules for a workspace from Redis cache.
// Returns empty slice if not found (not an error).
func (l *CustomRuleLoader) LoadRules(ctx context.Context, workspaceID string) []Rule {
	key := fmt.Sprintf(customRulesCacheKey, workspaceID)
	data, err := l.redis.Client().Get(ctx, key).Bytes()
	if err != nil {
		return nil // cache miss = no custom rules
	}

	var rules []Rule
	if err := json.Unmarshal(data, &rules); err != nil {
		l.logger.Warn("failed to parse cached routing rules",
			zap.String("workspace_id", workspaceID),
			zap.Error(err),
		)
		return nil
	}

	return rules
}

// CacheRules stores rules for a workspace in Redis.
func (l *CustomRuleLoader) CacheRules(ctx context.Context, workspaceID string, rules []Rule) error {
	key := fmt.Sprintf(customRulesCacheKey, workspaceID)
	data, err := json.Marshal(rules)
	if err != nil {
		return err
	}
	return l.redis.Client().Set(ctx, key, data, customRulesCacheTTL).Err()
}
