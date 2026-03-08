package routing

import (
	"encoding/json"
	"strings"
)

// ScorerResult is the output of the heuristic complexity scorer.
type ScorerResult struct {
	ComplexityScore float64  // 0.0 (simple) – 1.0 (complex)
	Confidence      float64  // 0.0 – 1.0; low = skip routing
	Signals         []string // Human-readable signal list
}

// Score analyzes the request body and returns complexity + confidence.
func Score(body []byte) ScorerResult {
	var req map[string]interface{}
	if err := json.Unmarshal(body, &req); err != nil {
		return ScorerResult{ComplexityScore: 0.5, Confidence: 0.3, Signals: []string{"parse_error"}}
	}

	var signals []string
	var complexityVotes []float64
	var confidenceVotes []float64

	// --- Signal 1: Total token count ---
	totalTokens := estimateTotalTokens(body)
	switch {
	case totalTokens < 100:
		complexityVotes = append(complexityVotes, 0.1)
		confidenceVotes = append(confidenceVotes, 0.9) // high confidence
		signals = append(signals, "low_tokens")
	case totalTokens > 2000:
		complexityVotes = append(complexityVotes, 0.85)
		confidenceVotes = append(confidenceVotes, 0.85)
		signals = append(signals, "high_tokens")
	default:
		// Medium range - lower confidence
		mid := float64(totalTokens-100) / float64(2000-100)
		complexityVotes = append(complexityVotes, 0.1+mid*0.75)
		confidenceVotes = append(confidenceVotes, 0.4) // low confidence in medium range
		signals = append(signals, "medium_tokens")
	}

	// --- Signal 2: Code block detection ---
	promptContent := extractPromptText(req)
	hasCodeBlock := strings.Contains(promptContent, "```") || strings.Contains(promptContent, "def ") ||
		strings.Contains(promptContent, "func ") || strings.Contains(promptContent, "class ") ||
		strings.Contains(promptContent, "import ") || strings.Contains(promptContent, "SELECT ")
	hasCodeHint := strings.Contains(promptContent, "code") || strings.Contains(promptContent, "function") ||
		strings.Contains(promptContent, "program")

	if hasCodeBlock {
		complexityVotes = append(complexityVotes, 0.8)
		confidenceVotes = append(confidenceVotes, 0.85) // definitive signal
		signals = append(signals, "code_blocks_detected")
	} else if hasCodeHint {
		complexityVotes = append(complexityVotes, 0.6)
		confidenceVotes = append(confidenceVotes, 0.4) // keyword-only = low confidence
		signals = append(signals, "code_keywords_only")
	}

	// --- Signal 3: Message count ---
	messageCount := countMessages(req)
	switch {
	case messageCount == 1:
		confidenceVotes = append(confidenceVotes, 0.8)
		signals = append(signals, "single_message")
	case messageCount >= 10:
		complexityVotes = append(complexityVotes, 0.7) // long conversation = complex
		confidenceVotes = append(confidenceVotes, 0.35) // hard to judge
		signals = append(signals, "long_conversation")
	}

	// --- Signal 4: Reasoning keywords ---
	reasoningKws := []string{"step by step", "reason", "analyze", "evaluate", "compare", "explain why"}
	simpleKws := []string{"translate", "summarize", "list", "what is", "define", "convert"}
	for _, kw := range reasoningKws {
		if strings.Contains(strings.ToLower(promptContent), kw) {
			complexityVotes = append(complexityVotes, 0.8)
			confidenceVotes = append(confidenceVotes, 0.75)
			signals = append(signals, "reasoning_keyword:"+kw)
			break
		}
	}
	for _, kw := range simpleKws {
		if strings.Contains(strings.ToLower(promptContent), kw) {
			complexityVotes = append(complexityVotes, 0.2)
			confidenceVotes = append(confidenceVotes, 0.7)
			signals = append(signals, "simple_keyword:"+kw)
			break
		}
	}

	// Aggregate: weighted average
	complexity := average(complexityVotes)
	confidence := average(confidenceVotes)

	// Default if no votes
	if len(complexityVotes) == 0 {
		complexity = 0.5
		confidence = 0.3
	}

	return ScorerResult{
		ComplexityScore: clamp(complexity),
		Confidence:      clamp(confidence),
		Signals:         signals,
	}
}

func estimateTotalTokens(body []byte) int {
	return len(body) / 4
}

func extractPromptText(req map[string]interface{}) string {
	var parts []string
	if msgs, ok := req["messages"].([]interface{}); ok {
		for _, m := range msgs {
			if msg, ok := m.(map[string]interface{}); ok {
				if content, ok := msg["content"].(string); ok {
					parts = append(parts, content)
				}
			}
		}
	}
	if sys, ok := req["system"].(string); ok {
		parts = append(parts, sys)
	}
	return strings.Join(parts, " ")
}

func countMessages(req map[string]interface{}) int {
	if msgs, ok := req["messages"].([]interface{}); ok {
		return len(msgs)
	}
	return 0
}

func average(vals []float64) float64 {
	if len(vals) == 0 {
		return 0
	}
	sum := 0.0
	for _, v := range vals {
		sum += v
	}
	return sum / float64(len(vals))
}

func clamp(v float64) float64 {
	if v < 0 {
		return 0
	}
	if v > 1 {
		return 1
	}
	return v
}
