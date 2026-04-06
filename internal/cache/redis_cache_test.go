package cache

import (
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	goredis "github.com/redis/go-redis/v9"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"
)

func setupTestRedisCache(t *testing.T) (*RedisCache, *miniredis.Miniredis) {
	t.Helper()

	mr := miniredis.RunT(t)

	client := goredis.NewClient(&goredis.Options{
		Addr: mr.Addr(),
	})

	config := DefaultConfig()
	logger := zap.NewNop()

	cache := NewRedisCache(client, config, logger)
	return cache, mr
}

func TestExactMatch_CacheHit(t *testing.T) {
	cache, _ := setupTestRedisCache(t)

	key := "cache:testkey123"
	resp := &CachedResponse{
		StatusCode: 200,
		Headers:    map[string]string{"Content-Type": "application/json"},
		Body:       []byte(`{"choices":[{"message":{"content":"Hello world"}}]}`),
		Model:      "gpt-4o",
		CachedAt:   time.Now(),
	}

	// Set entry
	err := cache.Set(key, resp, 1*time.Hour)
	require.NoError(t, err)

	// Get with same key
	result, err := cache.Get(key)
	require.NoError(t, err)
	assert.True(t, result.Hit)
	assert.Equal(t, resp.StatusCode, result.Response.StatusCode)
	assert.Equal(t, resp.Model, result.Response.Model)
	assert.Equal(t, resp.Body, result.Response.Body)
	assert.Equal(t, resp.Headers, result.Response.Headers)
}

func TestExactMatch_CacheMiss(t *testing.T) {
	cache, _ := setupTestRedisCache(t)

	result, err := cache.Get("cache:nonexistent")
	require.NoError(t, err)
	assert.False(t, result.Hit)
	assert.Nil(t, result.Response)
}

func TestExactMatch_TTLExpiry(t *testing.T) {
	cache, mr := setupTestRedisCache(t)

	key := "cache:expiring"
	resp := &CachedResponse{
		StatusCode: 200,
		Headers:    map[string]string{},
		Body:       []byte(`{"result":"data"}`),
		Model:      "gpt-4o-mini",
		CachedAt:   time.Now(),
	}

	// Set with short TTL
	err := cache.Set(key, resp, 10*time.Second)
	require.NoError(t, err)

	// Verify it exists
	result, err := cache.Get(key)
	require.NoError(t, err)
	assert.True(t, result.Hit)

	// Fast-forward time in miniredis
	mr.FastForward(11 * time.Second)

	// Verify it expired
	result, err = cache.Get(key)
	require.NoError(t, err)
	assert.False(t, result.Hit)
}

func TestExactMatch_Delete(t *testing.T) {
	cache, _ := setupTestRedisCache(t)

	key := "cache:deleteme"
	resp := &CachedResponse{
		StatusCode: 200,
		Headers:    map[string]string{},
		Body:       []byte(`{"data":"value"}`),
		Model:      "gpt-4o",
		CachedAt:   time.Now(),
	}

	// Set and verify
	err := cache.Set(key, resp, 1*time.Hour)
	require.NoError(t, err)

	result, err := cache.Get(key)
	require.NoError(t, err)
	assert.True(t, result.Hit)

	// Delete and verify miss
	err = cache.Delete(key)
	require.NoError(t, err)

	result, err = cache.Get(key)
	require.NoError(t, err)
	assert.False(t, result.Hit)
}

func TestExactMatch_MaxEntrySize(t *testing.T) {
	cache, _ := setupTestRedisCache(t)
	cache.config.MaxEntrySize = 100 // 100 bytes max

	key := "cache:toobig"
	largeBody := make([]byte, 200)
	for i := range largeBody {
		largeBody[i] = 'x'
	}

	resp := &CachedResponse{
		StatusCode: 200,
		Headers:    map[string]string{},
		Body:       largeBody,
		Model:      "gpt-4o",
		CachedAt:   time.Now(),
	}

	// Set should silently skip (no error)
	err := cache.Set(key, resp, 1*time.Hour)
	require.NoError(t, err)

	// Should be a miss since it was too large to store
	result, err := cache.Get(key)
	require.NoError(t, err)
	assert.False(t, result.Hit)
}

func TestCacheKey_DeterministicHash(t *testing.T) {
	body := []byte(`{"model":"gpt-4o","messages":[{"role":"user","content":"hello"}],"temperature":0.7}`)

	key1 := GenerateKey(42, body)
	key2 := GenerateKey(42, body)

	assert.Equal(t, key1, key2)
	assert.Contains(t, key1, "cache:")
}

func TestCacheKey_DifferentWorkspace_DifferentKey(t *testing.T) {
	body := []byte(`{"model":"gpt-4o","messages":[{"role":"user","content":"hello"}],"temperature":0.7}`)

	key1 := GenerateKey(100, body)
	key2 := GenerateKey(200, body)

	// Same prompt, different workspaces must produce different keys (BR-NEW-62)
	assert.NotEqual(t, key1, key2)
	assert.Contains(t, key1, "100")
	assert.Contains(t, key2, "200")
}

func TestCacheKey_DifferentTemperature_DifferentKey(t *testing.T) {
	body1 := []byte(`{"model":"gpt-4o","messages":[{"role":"user","content":"hello"}],"temperature":0.7}`)
	body2 := []byte(`{"model":"gpt-4o","messages":[{"role":"user","content":"hello"}],"temperature":0.9}`)

	key1 := GenerateKey(42, body1)
	key2 := GenerateKey(42, body2)

	assert.NotEqual(t, key1, key2)
}

func TestCacheKey_DifferentModel_DifferentKey(t *testing.T) {
	body1 := []byte(`{"model":"gpt-4o","messages":[{"role":"user","content":"hello"}],"temperature":0.7}`)
	body2 := []byte(`{"model":"gpt-4o-mini","messages":[{"role":"user","content":"hello"}],"temperature":0.7}`)

	key1 := GenerateKey(42, body1)
	key2 := GenerateKey(42, body2)

	assert.NotEqual(t, key1, key2)
}

func TestCacheKey_InvalidJSON_FallbackToBodyHash(t *testing.T) {
	body := []byte(`not json at all`)

	key := GenerateKey(42, body)
	assert.Contains(t, key, "cache:")
	assert.Contains(t, key, "42")
}

func TestExcludedModels_SkipCache(t *testing.T) {
	config := DefaultConfig()
	config.ExcludedModels = []string{"gpt-4o", "claude-3-opus"}

	assert.True(t, config.IsModelExcluded("gpt-4o"))
	assert.True(t, config.IsModelExcluded("claude-3-opus"))
	assert.False(t, config.IsModelExcluded("gpt-4o-mini"))
	assert.False(t, config.IsModelExcluded("claude-3-sonnet"))
}

func TestDefaultConfig(t *testing.T) {
	config := DefaultConfig()

	assert.False(t, config.Enabled)
	assert.Equal(t, 1*time.Hour, config.TTL)
	assert.Equal(t, int64(1*1024*1024), config.MaxEntrySize)
	assert.Empty(t, config.ExcludedModels)
	assert.False(t, config.SemanticEnabled)
	assert.Equal(t, 0.95, config.SimilarityThreshold)
	assert.Equal(t, "text-embedding-3-small", config.EmbeddingModel)
}
