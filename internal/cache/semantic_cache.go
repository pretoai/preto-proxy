package cache

import (
	"go.uber.org/zap"
)

// SemanticCache wraps an exact-match cache with vector similarity lookup.
// Falls back to exact match if Qdrant is unavailable.
type SemanticCache struct {
	exactCache *RedisCache
	qdrant     QdrantClient
	config     *Config
	logger     *zap.Logger
}

// QdrantClient interface for vector operations
type QdrantClient interface {
	Upsert(collection string, id string, vector []float32, payload map[string]interface{}) error
	Search(collection string, vector []float32, limit int, threshold float64) ([]SearchResult, error)
	Delete(collection string, id string) error
}

// SearchResult from Qdrant
type SearchResult struct {
	ID      string
	Score   float64
	Payload map[string]interface{}
}

// NewSemanticCache creates a semantic cache with Qdrant backend
func NewSemanticCache(exactCache *RedisCache, qdrant QdrantClient, config *Config, logger *zap.Logger) *SemanticCache {
	return &SemanticCache{
		exactCache: exactCache,
		qdrant:     qdrant,
		config:     config,
		logger:     logger,
	}
}

// Get attempts semantic similarity lookup, falls back to exact match
func (sc *SemanticCache) Get(key string, promptEmbedding []float32) (*CacheResult, error) {
	// Try exact match first (fast path)
	result, err := sc.exactCache.Get(key)
	if err == nil && result.Hit {
		return result, nil
	}

	// Try semantic similarity if Qdrant is available and embedding provided
	if sc.qdrant != nil && len(promptEmbedding) > 0 {
		results, err := sc.qdrant.Search(
			"preto_cache",
			promptEmbedding,
			1,
			sc.config.SimilarityThreshold,
		)
		if err != nil {
			sc.logger.Warn("qdrant search failed, falling back to exact match", zap.Error(err))
			return &CacheResult{Hit: false}, nil
		}

		if len(results) > 0 && results[0].Score >= sc.config.SimilarityThreshold {
			// Found a similar cached response — look up from Redis by the matched key
			matchedKey, ok := results[0].Payload["cache_key"].(string)
			if ok {
				return sc.exactCache.Get(matchedKey)
			}
		}
	}

	return &CacheResult{Hit: false}, nil
}

// Set stores response in both exact cache and vector index
func (sc *SemanticCache) Set(key string, response *CachedResponse, promptEmbedding []float32) error {
	// Store in exact-match cache
	ttl := sc.config.TTL
	if err := sc.exactCache.Set(key, response, ttl); err != nil {
		return err
	}

	// Store embedding in Qdrant for semantic lookup
	if sc.qdrant != nil && len(promptEmbedding) > 0 {
		payload := map[string]interface{}{
			"cache_key": key,
			"model":     response.Model,
		}
		if err := sc.qdrant.Upsert("preto_cache", key, promptEmbedding, payload); err != nil {
			sc.logger.Warn("qdrant upsert failed", zap.Error(err))
			// Non-fatal — exact cache still works
		}
	}

	return nil
}
