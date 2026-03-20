package guardrails

import (
	"regexp"
)

// PIIType represents a type of PII
type PIIType string

const (
	PIITypeEmail      PIIType = "EMAIL"
	PIITypePhone      PIIType = "PHONE"
	PIITypeSSN        PIIType = "SSN"
	PIITypeCreditCard PIIType = "CREDIT_CARD"
	PIITypeIPAddress  PIIType = "IP_ADDRESS"
)

// PIIEntity represents a detected PII entity in text
type PIIEntity struct {
	Type  PIIType
	Value string
	Start int
	End   int
}

// PIIDetector detects PII in text using regex patterns
type PIIDetector struct {
	patterns map[PIIType]*regexp.Regexp
}

// NewPIIDetector creates a new PII detector
func NewPIIDetector() *PIIDetector {
	return &PIIDetector{
		patterns: map[PIIType]*regexp.Regexp{
			PIITypeEmail:      regexp.MustCompile(`[a-zA-Z0-9._%+\-]+@[a-zA-Z0-9.\-]+\.[a-zA-Z]{2,}`),
			PIITypePhone:      regexp.MustCompile(`(?:\+?1[-.\s]?)?\(?\d{3}\)?[-.\s]?\d{3}[-.\s]?\d{4}`),
			PIITypeSSN:        regexp.MustCompile(`\b\d{3}-\d{2}-\d{4}\b`),
			PIITypeCreditCard: regexp.MustCompile(`\b(?:\d{4}[-\s]?){3}\d{4}\b`),
			PIITypeIPAddress:  regexp.MustCompile(`\b(?:\d{1,3}\.){3}\d{1,3}\b`),
		},
	}
}

// Detect finds all PII entities in the given text
func (d *PIIDetector) Detect(text string) []PIIEntity {
	var entities []PIIEntity

	for piiType, pattern := range d.patterns {
		matches := pattern.FindAllStringIndex(text, -1)
		for _, match := range matches {
			value := text[match[0]:match[1]]

			// Validate credit cards with Luhn algorithm
			if piiType == PIITypeCreditCard && !luhnValid(value) {
				continue
			}

			entities = append(entities, PIIEntity{
				Type:  piiType,
				Value: value,
				Start: match[0],
				End:   match[1],
			})
		}
	}

	return entities
}

// luhnValid validates a credit card number using the Luhn algorithm
func luhnValid(number string) bool {
	// Remove spaces and dashes
	var digits []int
	for _, r := range number {
		if r >= '0' && r <= '9' {
			digits = append(digits, int(r-'0'))
		}
	}
	if len(digits) < 13 || len(digits) > 19 {
		return false
	}

	sum := 0
	odd := len(digits) % 2
	for i, d := range digits {
		if i%2 == odd {
			d *= 2
			if d > 9 {
				d -= 9
			}
		}
		sum += d
	}
	return sum%10 == 0
}
