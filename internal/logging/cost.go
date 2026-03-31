package logging

import (
	"github.com/preto-ai/preto-proxy/internal/pricing"
	"go.uber.org/zap"
)

// CostCalculator calculates costs for LLM API requests
type CostCalculator struct {
	pricingTable pricing.CostCalculatorBackend
	logger       *zap.Logger
}

// NewCostCalculator creates a new cost calculator.
// pricingTable may be a *pricing.Table (YAML legacy), *pricing.PricingTable (HTTP registry),
// or *pricing.ShadowCalculator (Phase C shadow mode).
func NewCostCalculator(pricingTable pricing.CostCalculatorBackend, logger *zap.Logger) *CostCalculator {
	return &CostCalculator{
		pricingTable: pricingTable,
		logger:       logger,
	}
}

// CalculateCost calculates the cost for a request with provider support
func (cc *CostCalculator) CalculateCost(
	provider string,      // Provider name (openai, anthropic, etc.)
	modelRequested string, // From request body - used for pricing
	modelUsed string,      // From response - stored in DB
	promptTokens int,
	completionTokens int,
) float64 {
	// Use the new CalculateCost that accepts provider
	// This handles exact match, normalized match, provider default, and global default
	cost := cc.pricingTable.CalculateCost(provider, modelRequested, promptTokens, completionTokens)

	// The pricing table now logs warnings internally for fallback scenarios
	return cost
}

// CalculateCharacterCost calculates cost for character-based billing (TTS)
func (cc *CostCalculator) CalculateCharacterCost(
	provider string,
	model string,
	characters int,
) float64 {
	return cc.pricingTable.CalculateCharacterCost(provider, model, characters)
}
