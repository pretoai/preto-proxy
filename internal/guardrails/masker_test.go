package guardrails

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestMask_ReplacesWithPlaceholders verifies PII is replaced with typed placeholders
func TestMask_ReplacesWithPlaceholders(t *testing.T) {
	m := NewMasker()
	masked, mapping := m.Mask("Email john@example.com")

	assert.Contains(t, masked, "[EMAIL_1]")
	assert.NotContains(t, masked, "john@example.com")
	require.NotEmpty(t, mapping.Entries)
	assert.Equal(t, "john@example.com", mapping.Entries["[EMAIL_1]"])
}

// TestUnmask_RestoresOriginal verifies placeholders are replaced back with originals
func TestUnmask_RestoresOriginal(t *testing.T) {
	m := NewMasker()
	mapping := &MaskMapping{
		Entries: map[string]string{
			"[EMAIL_1]": "john@example.com",
		},
	}

	result := m.Unmask("Email [EMAIL_1]", mapping)
	assert.Equal(t, "Email john@example.com", result)
}

// TestMask_Unmask_Roundtrip verifies mask then unmask produces the original text
func TestMask_Unmask_Roundtrip(t *testing.T) {
	m := NewMasker()
	original := "Contact john@example.com or call 555-123-4567"

	masked, mapping := m.Mask(original)
	restored := m.Unmask(masked, mapping)

	assert.Equal(t, original, restored, "roundtrip must restore original text")
}

// TestMask_MultipleOfSameType verifies multiple entities of the same type get sequential numbers
func TestMask_MultipleOfSameType(t *testing.T) {
	m := NewMasker()
	text := "Email alice@test.com and bob@test.com"

	masked, mapping := m.Mask(text)

	assert.Contains(t, masked, "[EMAIL_1]")
	assert.Contains(t, masked, "[EMAIL_2]")
	assert.Len(t, mapping.Entries, 2)
}
