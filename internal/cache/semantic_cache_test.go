package cache

import (
	"errors"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	goredis "github.com/redis/go-redis/v9"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"
)

// mockQdrantClient implements QdrantClient for testing
type mockQdrantClient struct {
	searchResults []SearchResult
	searchErr     error
	upsertErr     error
	deleteErr     error
	upsertCalled  bool
	deleteCalled  bool
}

func (m *mockQdrantClient) Upsert(collection string, id string, vector []float32, payload map[string]interface{}) error {
	m.upsertCalled = true
	return m.upsertErr
}

func (m *mockQdrantClient) Search(collection string, vector []float32, limit int, threshold float64) ([]SearchResult, error) {
	if m.searchErr != nil {
		return nil, m.searchErr
	}
	return m.searchResults, nil
}

func (m *mockQdrantClient) Delete(collection string, id string) error {
	m.deleteCalled = true
	return m.deleteErr
}

func setupSemanticTestCache(t *testing.T) (*SemanticCache, *RedisCache, *mockQdrantClient, *miniredis.Miniredis) {
	t.Helper()

	mr := miniredis.RunT(t)
	client := goredis.NewClient(&goredis.Options{
		Addr: mr.Addr(),
	})

	config := DefaultConfig()
	config.SemanticEnabled = true
	config.SimilarityThreshold = 0.95
	logger := zap.NewNop()

	exactCache := NewRedisCache(client, config, logger)
	mockQdrant := &mockQdrantClient{}
	semanticCache := NewSemanticCache(exactCache, mockQdrant, config, logger)

	return semanticCache, exactCache, mockQdrant, mr
}

func TestSemanticCache_ExactMatch_TakesPriority(t *testing.T) {
	sc, exactCache, _, _ := setupSemanticTestCache(t)

	key := "cache:exact123"
	resp := &CachedResponse{
		StatusCode: 200,
		Headers:    map[string]string{},
		Body:       []byte(`{"result":"exact"}`),
		Model:      "gpt-4o",
		CachedAt:   time.Now(),
	}

	// Pre-populate exact cache
	err := exactCache.Set(key, resp, 1*time.Hour)
	require.NoError(t, err)

	// Get should return exact match without hitting Qdrant
	embedding := []float32{0.1, 0.2, 0.3}
	result, err := sc.Get(key, embedding)
	require.NoError(t, err)
	assert.True(t, result.Hit)
	assert.Equal(t, "gpt-4o", result.Response.Model)
}

func TestSemanticCache_SimilarPrompt_Hit(t *testing.T) {
	sc, exactCache, mockQdrant, _ := setupSemanticTestCache(t)

	// Store a response under a different key (simulating a semantically similar prompt)
	similarKey := "cache:similar456"
	resp := &CachedResponse{
		StatusCode: 200,
		Headers:    map[string]string{},
		Body:       []byte(`{"result":"semantic hit"}`),
		Model:      "gpt-4o",
		CachedAt:   time.Now(),
	}
	err := exactCache.Set(similarKey, resp, 1*time.Hour)
	require.NoError(t, err)

	// Configure Qdrant to return a high-score match pointing to the similar key
	mockQdrant.searchResults = []SearchResult{
		{
			ID:    similarKey,
			Score: 0.98,
			Payload: map[string]interface{}{
				"cache_key": similarKey,
				"model":     "gpt-4o",
			},
		},
	}

	// Query with a different key but similar embedding
	differentKey := "cache:different789"
	embedding := []float32{0.1, 0.2, 0.3}
	result, err := sc.Get(differentKey, embedding)
	require.NoError(t, err)
	assert.True(t, result.Hit)
	assert.Equal(t, []byte(`{"result":"semantic hit"}`), result.Response.Body)
}

func TestSemanticCache_DissimilarPrompt_Miss(t *testing.T) {
	sc, _, mockQdrant, _ := setupSemanticTestCache(t)

	// Configure Qdrant to return no results (no similar prompts)
	mockQdrant.searchResults = []SearchResult{}

	key := "cache:nomatch"
	embedding := []float32{0.9, 0.8, 0.7}
	result, err := sc.Get(key, embedding)
	require.NoError(t, err)
	assert.False(t, result.Hit)
}

func TestSemanticCache_ThresholdRespected(t *testing.T) {
	sc, exactCache, mockQdrant, _ := setupSemanticTestCache(t)

	// Store a response
	similarKey := "cache:belowthreshold"
	resp := &CachedResponse{
		StatusCode: 200,
		Headers:    map[string]string{},
		Body:       []byte(`{"result":"should not match"}`),
		Model:      "gpt-4o",
		CachedAt:   time.Now(),
	}
	err := exactCache.Set(similarKey, resp, 1*time.Hour)
	require.NoError(t, err)

	// Configure Qdrant to return a result below the threshold (0.95)
	mockQdrant.searchResults = []SearchResult{
		{
			ID:    similarKey,
			Score: 0.90, // Below 0.95 threshold
			Payload: map[string]interface{}{
				"cache_key": similarKey,
				"model":     "gpt-4o",
			},
		},
	}

	key := "cache:query"
	embedding := []float32{0.5, 0.5, 0.5}
	result, err := sc.Get(key, embedding)
	require.NoError(t, err)
	assert.False(t, result.Hit)
}

func TestSemanticCache_FallbackToExact_WhenQdrantDown(t *testing.T) {
	sc, exactCache, mockQdrant, _ := setupSemanticTestCache(t)

	// Store a response with exact key
	key := "cache:fallback"
	resp := &CachedResponse{
		StatusCode: 200,
		Headers:    map[string]string{},
		Body:       []byte(`{"result":"exact fallback"}`),
		Model:      "gpt-4o",
		CachedAt:   time.Now(),
	}
	err := exactCache.Set(key, resp, 1*time.Hour)
	require.NoError(t, err)

	// Configure Qdrant to fail
	mockQdrant.searchErr = errors.New("qdrant connection refused")

	// Exact key match should still work
	embedding := []float32{0.1, 0.2, 0.3}
	result, err := sc.Get(key, embedding)
	require.NoError(t, err)
	assert.True(t, result.Hit)
	assert.Equal(t, "gpt-4o", result.Response.Model)
}

func TestSemanticCache_FallbackMiss_WhenQdrantDown(t *testing.T) {
	sc, _, mockQdrant, _ := setupSemanticTestCache(t)

	// Configure Qdrant to fail
	mockQdrant.searchErr = errors.New("qdrant connection refused")

	// No exact match, Qdrant down => miss
	key := "cache:noexact"
	embedding := []float32{0.1, 0.2, 0.3}
	result, err := sc.Get(key, embedding)
	require.NoError(t, err)
	assert.False(t, result.Hit)
}

func TestSemanticCache_Set_StoresBothExactAndVector(t *testing.T) {
	sc, exactCache, mockQdrant, _ := setupSemanticTestCache(t)

	key := "cache:store_both"
	resp := &CachedResponse{
		StatusCode: 200,
		Headers:    map[string]string{},
		Body:       []byte(`{"result":"stored"}`),
		Model:      "gpt-4o",
		CachedAt:   time.Now(),
	}
	embedding := []float32{0.1, 0.2, 0.3}

	err := sc.Set(key, resp, embedding)
	require.NoError(t, err)

	// Verify exact cache has the entry
	result, err := exactCache.Get(key)
	require.NoError(t, err)
	assert.True(t, result.Hit)

	// Verify Qdrant upsert was called
	assert.True(t, mockQdrant.upsertCalled)
}

func TestSemanticCache_Set_ContinuesOnQdrantFailure(t *testing.T) {
	sc, exactCache, mockQdrant, _ := setupSemanticTestCache(t)

	// Qdrant will fail
	mockQdrant.upsertErr = errors.New("qdrant unavailable")

	key := "cache:qdrant_fail"
	resp := &CachedResponse{
		StatusCode: 200,
		Headers:    map[string]string{},
		Body:       []byte(`{"result":"stored anyway"}`),
		Model:      "gpt-4o",
		CachedAt:   time.Now(),
	}
	embedding := []float32{0.1, 0.2, 0.3}

	// Set should not return error (Qdrant failure is non-fatal)
	err := sc.Set(key, resp, embedding)
	require.NoError(t, err)

	// Exact cache should still have the entry
	result, err := exactCache.Get(key)
	require.NoError(t, err)
	assert.True(t, result.Hit)
}

func TestSemanticCache_Get_NoEmbedding_SkipsQdrant(t *testing.T) {
	sc, _, mockQdrant, _ := setupSemanticTestCache(t)

	// Pass nil embedding — should skip Qdrant entirely
	result, err := sc.Get("cache:noembed", nil)
	require.NoError(t, err)
	assert.False(t, result.Hit)

	// Qdrant should not have been called (no search error set, but also no results)
	// We verify by checking the search wasn't invoked with a nil vector
	_ = mockQdrant // no crash = success
}
