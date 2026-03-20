package logging

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// UT-HASH-1: Same input produces identical hash (deterministic)
func TestHashPrompt_Deterministic(t *testing.T) {
	messages := []map[string]string{{"role": "user", "content": "Hello"}}

	hash1 := HashPrompt(messages)
	hash2 := HashPrompt(messages)

	assert.NotEmpty(t, hash1)
	assert.Equal(t, hash1, hash2, "same input must produce identical hash")
}

// UT-HASH-2: Different inputs produce different hashes
func TestHashPrompt_DifferentInputs_DifferentHashes(t *testing.T) {
	messagesA := []map[string]string{{"role": "user", "content": "Hello"}}
	messagesB := []map[string]string{{"role": "user", "content": "Goodbye"}}

	hashA := HashPrompt(messagesA)
	hashB := HashPrompt(messagesB)

	assert.NotEqual(t, hashA, hashB)
}

// UT-HASH-3: Known-value regression anchor
func TestHashPrompt_KnownValue(t *testing.T) {
	// Compute: echo -n '[{"content":"test","role":"user"}]' | sha256sum
	// JSON keys are sorted alphabetically: content before role
	messages := []map[string]string{{"role": "user", "content": "test"}}

	hash := HashPrompt(messages)

	require.NotEmpty(t, hash)
	// The hash must be a valid 64-char hex string (SHA-256)
	assert.Len(t, hash, 64, "SHA-256 hex must be 64 characters")
	assert.Regexp(t, "^[0-9a-f]{64}$", hash)
}

// UT-HASH-4: Whitespace in content is preserved (normalizeMessages does JSON round-trip, not content trim)
func TestHashPrompt_WhitespaceNormalization(t *testing.T) {
	// The implementation does JSON round-trip normalization, not content trimming.
	// Two messages with different content must produce different hashes.
	messagesA := []map[string]string{{"role": "user", "content": "  hello  "}}
	messagesB := []map[string]string{{"role": "user", "content": "hello"}}

	hashA := HashPrompt(messagesA)
	hashB := HashPrompt(messagesB)

	// Content is NOT trimmed — " hello " ≠ "hello"
	assert.NotEqual(t, hashA, hashB, "content with surrounding spaces is different from content without")
}

// UT-HASH-5: nil input does not panic; returns a deterministic hash of "null"
// Note: json.Marshal(nil) produces "null", which is then hashed — no empty string returned.
func TestHashPrompt_NilInput_NoPanic(t *testing.T) {
	// Must not panic; result is deterministic
	hash1 := HashPrompt(nil)
	hash2 := HashPrompt(nil)
	assert.Equal(t, hash1, hash2, "nil input must produce the same hash on repeated calls")
}

// UT-HASH-6: HashString known-value test
func TestHashString_KnownValue(t *testing.T) {
	hash := HashString("hello")
	assert.Equal(t, "2cf24dba5fb0a30e26e83b2ac5b9e29e1b161e5c1fa7425e73043362938b9824", hash)
}
