package pricing

import (
	"encoding/json"
)

// EstimateCost estimates the cost of a request before forwarding.
// Used for budget reservation to prevent race conditions.
// Returns estimated cost in USD (not cents).
// table accepts any CostCalculatorBackend: *Table, *PricingTable, or *ShadowCalculator.
func EstimateCost(provider, model string, bodyBytes []byte, table CostCalculatorBackend) float64 {
	// Estimate input tokens: ~4 bytes per token
	estimatedInputTokens := len(bodyBytes) / 4
	if estimatedInputTokens < 10 {
		estimatedInputTokens = 10
	}

	// Extract max_tokens from request body
	maxTokens := extractMaxTokens(bodyBytes)
	if maxTokens == 0 {
		maxTokens = 500 // conservative default
	}

	// Use the table's CalculateCost with estimated token counts.
	// CalculateCost handles provider/model lookup including fallbacks.
	cost := table.CalculateCost(provider, model, estimatedInputTokens, maxTokens)

	if cost == 0 {
		// Unknown model — use a conservative $0.01 per 1K tokens estimate
		inputCost := float64(estimatedInputTokens) / 1000.0 * 0.01
		outputCost := float64(maxTokens) / 1000.0 * 0.01
		cost = inputCost + outputCost
	}

	// 20% conservative buffer
	return cost * 1.2
}

// extractMaxTokens parses max_tokens from the request JSON body.
// Returns 0 if not found or not parseable.
func extractMaxTokens(body []byte) int {
	var req map[string]interface{}
	if err := json.Unmarshal(body, &req); err != nil {
		return 0
	}

	// OpenAI uses "max_tokens" or "max_completion_tokens"
	if v, ok := req["max_tokens"].(float64); ok {
		return int(v)
	}
	if v, ok := req["max_completion_tokens"].(float64); ok {
		return int(v)
	}

	return 0
}
