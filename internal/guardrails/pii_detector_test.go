package guardrails

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestDetectEmail verifies email addresses are detected
func TestDetectEmail(t *testing.T) {
	d := NewPIIDetector()
	entities := d.Detect("Contact john@example.com for details")

	require.Len(t, entities, 1)
	assert.Equal(t, PIITypeEmail, entities[0].Type)
	assert.Equal(t, "john@example.com", entities[0].Value)
}

// TestDetectPhone verifies US phone numbers are detected
func TestDetectPhone(t *testing.T) {
	d := NewPIIDetector()
	entities := d.Detect("Call me at +1-555-123-4567")

	require.Len(t, entities, 1)
	assert.Equal(t, PIITypePhone, entities[0].Type)
	assert.Equal(t, "+1-555-123-4567", entities[0].Value)
}

// TestDetectSSN verifies SSN patterns are detected
func TestDetectSSN(t *testing.T) {
	d := NewPIIDetector()
	entities := d.Detect("SSN: 123-45-6789")

	require.Len(t, entities, 1)
	assert.Equal(t, PIITypeSSN, entities[0].Type)
	assert.Equal(t, "123-45-6789", entities[0].Value)
}

// TestDetectCreditCard verifies valid credit card numbers are detected (Luhn check)
func TestDetectCreditCard(t *testing.T) {
	d := NewPIIDetector()
	entities := d.Detect("Card: 4111 1111 1111 1111")

	// 4111 1111 1111 1111 is a well-known Luhn-valid test card number
	found := false
	for _, e := range entities {
		if e.Type == PIITypeCreditCard {
			assert.Equal(t, "4111 1111 1111 1111", e.Value)
			found = true
		}
	}
	assert.True(t, found, "expected to find a credit card entity")
}

// TestDetectMultiplePII verifies multiple PII types in one text
func TestDetectMultiplePII(t *testing.T) {
	d := NewPIIDetector()
	text := "Email: user@test.com, Phone: 555-123-4567, SSN: 234-56-7890"
	entities := d.Detect(text)

	typeSet := make(map[PIIType]bool)
	for _, e := range entities {
		typeSet[e.Type] = true
	}

	assert.True(t, typeSet[PIITypeEmail], "should detect email")
	assert.True(t, typeSet[PIITypePhone], "should detect phone")
	assert.True(t, typeSet[PIITypeSSN], "should detect SSN")
}

// TestNoPII_CleanText verifies no false positives on clean text
func TestNoPII_CleanText(t *testing.T) {
	d := NewPIIDetector()
	entities := d.Detect("The weather is nice today")

	assert.Empty(t, entities, "clean text should produce zero entities")
}
