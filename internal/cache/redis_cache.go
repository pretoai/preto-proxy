package cache

import (
	"context"
	"encoding/json"
	"time"

	goredis "github.com/redis/go-redis/v9"
	"go.uber.org/zap"
)

// RedisCache implements exact-match caching using Redis
type RedisCache struct {
	client *goredis.Client
	logger *zap.Logger
	config *Config
}

// NewRedisCache creates a new Redis-backed cache
func NewRedisCache(client *goredis.Client, config *Config, logger *zap.Logger) *RedisCache {
	return &RedisCache{
		client: client,
		logger: logger,
		config: config,
	}
}

// Get looks up a cached response by key
func (c *RedisCache) Get(key string) (*CacheResult, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()

	data, err := c.client.Get(ctx, key).Bytes()
	if err != nil {
		if err == goredis.Nil {
			return &CacheResult{Hit: false}, nil
		}
		c.logger.Error("redis cache get failed", zap.Error(err), zap.String("key", key))
		return &CacheResult{Hit: false}, err
	}

	var resp CachedResponse
	if err := json.Unmarshal(data, &resp); err != nil {
		c.logger.Error("redis cache unmarshal failed", zap.Error(err))
		return &CacheResult{Hit: false}, err
	}

	return &CacheResult{Hit: true, Response: &resp}, nil
}

// Set stores a response in cache
func (c *RedisCache) Set(key string, response *CachedResponse, ttl time.Duration) error {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()

	data, err := json.Marshal(response)
	if err != nil {
		return err
	}

	// Skip if entry exceeds max size
	if c.config.MaxEntrySize > 0 && int64(len(data)) > c.config.MaxEntrySize {
		c.logger.Debug("cache entry exceeds max size, skipping", zap.Int("size", len(data)))
		return nil
	}

	return c.client.Set(ctx, key, data, ttl).Err()
}

// Delete removes a cached response
func (c *RedisCache) Delete(key string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()

	return c.client.Del(ctx, key).Err()
}
