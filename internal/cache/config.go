package cache

import "time"

// Config holds cache configuration
type Config struct {
	Enabled        bool          `mapstructure:"enabled"`
	TTL            time.Duration `mapstructure:"ttl"`
	MaxEntrySize   int64         `mapstructure:"max_entry_size_bytes"`
	ExcludedModels []string      `mapstructure:"excluded_models"`
	// Semantic cache settings
	SemanticEnabled     bool    `mapstructure:"semantic_enabled"`
	SimilarityThreshold float64 `mapstructure:"similarity_threshold"`
	EmbeddingModel      string  `mapstructure:"embedding_model"`
}

// DefaultConfig returns the default cache configuration
func DefaultConfig() *Config {
	return &Config{
		Enabled:             false,
		TTL:                 1 * time.Hour,
		MaxEntrySize:        1 * 1024 * 1024, // 1MB
		ExcludedModels:      []string{},
		SemanticEnabled:     false,
		SimilarityThreshold: 0.95,
		EmbeddingModel:      "text-embedding-3-small",
	}
}

// IsModelExcluded checks if a model should bypass caching
func (c *Config) IsModelExcluded(model string) bool {
	for _, m := range c.ExcludedModels {
		if m == model {
			return true
		}
	}
	return false
}
