package logging

import (
	"github.com/preto-ai/preto-proxy/internal/pricing"
	"go.uber.org/zap"
)

// CostCalculator calculates costs for LLM API requests
type CostCalculator struct {
	pricingTable *pricing.Table
	logger       *zap.Logger
}

// NewCostCalculator creates a new cost calculator
func NewCostCalculator(pricingTable *pricing.Table, logger *zap.Logger) *CostCalculator {
	return &CostCalculator{
		pricingTable: pricingTable,
		logger:       logger,
	}
}

// CalculateCost calculates the cost for a request
// Gap #10: Uses request body model for pricing lookup, stores response model in DB
func (cc *CostCalculator) CalculateCost(
	modelRequested string,  // From request body - used for pricing
	modelUsed string,       // From response - stored in DB
	promptTokens int,
	completionTokens int,
) float64 {
	// Gap #10: Use request model for pricing, not response model
	// This handles cases where response model is more specific
	// e.g., request: "gpt-4-turbo", response: "gpt-4-turbo-2024-04-09"

	cost, err := cc.pricingTable.CalculateCost(modelRequested, promptTokens, completionTokens)
	if err != nil {
		// Try with normalized model name
		normalizedModel := normalizeModelForPricing(modelRequested)
		cost, err = cc.pricingTable.CalculateCost(normalizedModel, promptTokens, completionTokens)

		if err != nil {
			// Fallback to default pricing
			cc.logger.Warn("using default pricing for unknown model",
				zap.String("model_requested", modelRequested),
				zap.String("model_used", modelUsed),
				zap.Error(err),
			)

			cost, _ = cc.pricingTable.CalculateCost("_default_", promptTokens, completionTokens)
		}
	}

	return cost
}

// Gap #10: Model name normalization for pricing
// Maps specific dated models to their base versions
func normalizeModelForPricing(model string) string {
	// This mapping ensures we use the correct pricing
	// even if the exact model version isn't in our pricing table

	normalizations := map[string]string{
		"gpt-4o-2024-11-20":      "gpt-4o",
		"gpt-4o-2024-08-06":      "gpt-4o",
		"gpt-4o-mini-2024-07-18": "gpt-4o-mini",
		"gpt-4-turbo-2024-04-09": "gpt-4-turbo",
		"gpt-4-turbo-preview":    "gpt-4-turbo",
		"gpt-4-0613":             "gpt-4",
		"gpt-4-0314":             "gpt-4",
		"gpt-3.5-turbo-0125":     "gpt-3.5-turbo",
		"gpt-3.5-turbo-1106":     "gpt-3.5-turbo",
		"gpt-3.5-turbo-0613":     "gpt-3.5-turbo",
		"o1-preview-2024-09-12":  "o1-preview",
		"o1-mini-2024-09-12":     "o1-mini",
	}

	if normalized, ok := normalizations[model]; ok {
		return normalized
	}

	return model
}
