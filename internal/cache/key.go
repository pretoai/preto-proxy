package cache

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"sort"
	"strconv"
)

// cacheKeyInput is the canonical structure used for hashing
type cacheKeyInput struct {
	Model       string      `json:"model"`
	Messages    interface{} `json:"messages"`
	Temperature float64     `json:"temperature"`
	MaxTokens   int         `json:"max_tokens,omitempty"`
}

// GenerateKey creates a deterministic SHA-256 cache key from request parameters.
// Key = cache:{workspaceID}:SHA-256(canonical_json(model, messages, temperature, max_tokens))
// Including workspaceID prevents cross-tenant cache hits (BR-NEW-62) and enables
// per-workspace cache flush via SCAN cache:{workspaceID}:*.
func GenerateKey(workspaceID int64, body []byte) string {
	wsIDStr := strconv.FormatInt(workspaceID, 10)

	var parsed map[string]interface{}
	if err := json.Unmarshal(body, &parsed); err != nil {
		// Fallback to raw body hash
		hash := sha256.Sum256(body)
		return fmt.Sprintf("cache:%s:%x", wsIDStr, hash)
	}

	input := cacheKeyInput{
		Model:       getStringField(parsed, "model"),
		Messages:    parsed["messages"],
		Temperature: getFloatField(parsed, "temperature"),
		MaxTokens:   getIntField(parsed, "max_tokens"),
	}

	canonical, err := marshalCanonical(input)
	if err != nil {
		hash := sha256.Sum256(body)
		return fmt.Sprintf("cache:%s:%x", wsIDStr, hash)
	}

	hash := sha256.Sum256(canonical)
	return fmt.Sprintf("cache:%s:%x", wsIDStr, hash)
}

func marshalCanonical(v interface{}) ([]byte, error) {
	// Marshal with sorted keys for deterministic output
	data, err := json.Marshal(v)
	if err != nil {
		return nil, err
	}
	// Re-parse and re-marshal to ensure consistent key ordering
	var m map[string]interface{}
	if err := json.Unmarshal(data, &m); err != nil {
		return data, nil
	}
	return marshalSorted(m)
}

func marshalSorted(m map[string]interface{}) ([]byte, error) {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)

	result := make(map[string]interface{}, len(m))
	for _, k := range keys {
		result[k] = m[k]
	}
	return json.Marshal(result)
}

func getStringField(m map[string]interface{}, key string) string {
	if v, ok := m[key]; ok {
		if s, ok := v.(string); ok {
			return s
		}
	}
	return ""
}

func getFloatField(m map[string]interface{}, key string) float64 {
	if v, ok := m[key]; ok {
		if f, ok := v.(float64); ok {
			return f
		}
	}
	return 0
}

func getIntField(m map[string]interface{}, key string) int {
	if v, ok := m[key]; ok {
		if f, ok := v.(float64); ok {
			return int(f)
		}
	}
	return 0
}
