package guardrails

import (
	"fmt"
	"sort"
	"strings"
)

// MaskMapping stores the mapping between placeholders and original values
type MaskMapping struct {
	Entries map[string]string // placeholder -> original value
}

// Masker handles PII masking and unmasking
type Masker struct {
	detector *PIIDetector
}

// NewMasker creates a new masker with the default PII detector
func NewMasker() *Masker {
	return &Masker{
		detector: NewPIIDetector(),
	}
}

// Mask replaces PII entities with numbered placeholders
// Returns the masked text and a mapping for restoration
func (m *Masker) Mask(text string) (string, *MaskMapping) {
	entities := m.detector.Detect(text)
	if len(entities) == 0 {
		return text, &MaskMapping{Entries: map[string]string{}}
	}

	// Sort entities by position (forward order for correct numbering)
	sort.Slice(entities, func(i, j int) bool {
		return entities[i].Start < entities[j].Start
	})

	mapping := &MaskMapping{Entries: make(map[string]string)}

	// Track counters per type for numbered placeholders
	typeAssigned := make(map[PIIType]int)

	// Assign placeholder numbers in forward order
	type entityWithPlaceholder struct {
		PIIEntity
		Placeholder string
	}
	var tagged []entityWithPlaceholder
	for _, e := range entities {
		typeAssigned[e.Type]++
		placeholder := fmt.Sprintf("[%s_%d]", e.Type, typeAssigned[e.Type])
		tagged = append(tagged, entityWithPlaceholder{e, placeholder})
		mapping.Entries[placeholder] = e.Value
	}

	// Replace in reverse order to maintain positions
	result := text
	for i := len(tagged) - 1; i >= 0; i-- {
		t := tagged[i]
		result = result[:t.Start] + t.Placeholder + result[t.End:]
	}

	return result, mapping
}

// Unmask restores original PII values from placeholders
func (m *Masker) Unmask(text string, mapping *MaskMapping) string {
	if mapping == nil || len(mapping.Entries) == 0 {
		return text
	}

	result := text
	for placeholder, original := range mapping.Entries {
		result = strings.ReplaceAll(result, placeholder, original)
	}
	return result
}
