package logging

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"strings"
)

// HashPrompt generates a SHA-256 hash of a normalized prompt
// Used for cache hit detection and duplicate request tracking
func HashPrompt(messages interface{}) string {
	// Normalize the messages to a consistent JSON representation
	normalized, err := normalizeMessages(messages)
	if err != nil {
		return ""
	}

	// Hash the normalized JSON
	hash := sha256.Sum256([]byte(normalized))
	return fmt.Sprintf("%x", hash)
}

// normalizeMessages converts messages to a consistent JSON representation
func normalizeMessages(messages interface{}) (string, error) {
	// Convert to JSON and back to ensure consistent formatting
	data, err := json.Marshal(messages)
	if err != nil {
		return "", err
	}

	// Parse back to map/slice to normalize
	var normalized interface{}
	if err := json.Unmarshal(data, &normalized); err != nil {
		return "", err
	}

	// Re-serialize with sorted keys
	result, err := json.Marshal(normalized)
	if err != nil {
		return "", err
	}

	// Trim whitespace for consistency
	return strings.TrimSpace(string(result)), nil
}

// HashString is a utility for hashing arbitrary strings
func HashString(s string) string {
	hash := sha256.Sum256([]byte(s))
	return fmt.Sprintf("%x", hash)
}
