package cache

import "time"

// CacheResult represents a cache lookup result
type CacheResult struct {
	Hit      bool
	Response *CachedResponse
}

// CachedResponse is a serialized HTTP response stored in cache
type CachedResponse struct {
	StatusCode int               `json:"status_code"`
	Headers    map[string]string `json:"headers"`
	Body       []byte            `json:"body"`
	Model      string            `json:"model"`
	CachedAt   time.Time         `json:"cached_at"`
}

// Cache is the interface for all cache implementations
type Cache interface {
	Get(key string) (*CacheResult, error)
	Set(key string, response *CachedResponse, ttl time.Duration) error
	Delete(key string) error
}
