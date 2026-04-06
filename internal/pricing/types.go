package pricing

import "time"

// CostCalculatorBackend is the interface satisfied by both the legacy YAML-backed
// Table and the new HTTP-backed PricingTable (and ShadowCalculator which wraps both).
// Keeping handler.go and cost.go against this interface means Phase D cutover is a
// single nil-assignment with no call-site changes.
type CostCalculatorBackend interface {
	CalculateCost(provider, model string, inputTokens, outputTokens int) float64
	// CalculateCostWithTiering returns the cost and whether long-context tiered pricing
	// was applied (i.e. input exceeded the provider's long-context threshold).
	CalculateCostWithTiering(provider, model string, inputTokens, outputTokens int) (cost float64, longContextApplied bool)
	GetContextWindow(provider, model string) int
	CalculateCharacterCost(provider, model string, characters int) float64
}

// RegistryEntry is a single model entry received from /internal/pricing-registry.
// Prices are stored as USD per 1M tokens — the same convention used throughout
// preto-proxy, avoiding any per-token ↔ per-1M conversion in the hot path.
type RegistryEntry struct {
	Provider        string
	ModelName       string
	InputPricePerM  float64
	OutputPricePerM float64
	CharPricePerM   float64
	ContextWindow   int
	MaxOutputTokens int

	// Context-length tiered pricing (Gemini 2.5 Pro/Flash and future models).
	// When LongContextThresholdTokens > 0 and inputTokens > threshold,
	// LongContextInputPricePerM and LongContextOutputPricePerM are used instead.
	LongContextInputPricePerM  float64
	LongContextOutputPricePerM float64
	LongContextThresholdTokens int
}

// RegistryResponse is the wire format returned by GET /internal/pricing-registry.
// Field names match the PricingRegistryResponse Pydantic schema in preto-api.
type RegistryResponse struct {
	Entries          []RegistryEntryJSON            `json:"entries"`
	ETag             string                         `json:"etag"`
	GeneratedAt      time.Time                      `json:"generated_at"`
	TotalCount       int                            `json:"total_count"`
	// Provider-level fallback pricing (Step 3 in fallback chain).
	// Keyed by normalized provider name: "openai", "anthropic", "google", ...
	ProviderDefaults map[string]RegistryDefaultJSON `json:"provider_defaults"`
	// Global fallback pricing (Step 4 — last resort).
	GlobalDefault    *RegistryDefaultJSON           `json:"global_default"`
}

// RegistryEntryJSON is the JSON-decodable form of a single model entry from the API.
// Field names match the PricingRegistryEntryOut Pydantic schema in preto-api.
type RegistryEntryJSON struct {
	Provider        string  `json:"provider"`
	ModelName       string  `json:"model_name"`
	InputPricePerM  float64 `json:"input_price_per_m"`
	OutputPricePerM float64 `json:"output_price_per_m"`
	CharPricePerM   float64 `json:"char_price_per_m"`
	ContextWindow   int     `json:"context_window"`
	MaxOutputTokens int     `json:"max_output_tokens"`

	// Context-length tiered pricing (populated for Gemini models by pricing_sync.py).
	LongContextInputPricePerM  float64 `json:"long_context_input_cost_per_m"`
	LongContextOutputPricePerM float64 `json:"long_context_output_cost_per_m"`
	LongContextThresholdTokens int     `json:"long_context_threshold_tokens"`
}

// RegistryDefaultJSON is the wire format for provider and global default pricing.
// Field names match the ProviderDefault Pydantic schema in preto-api.
type RegistryDefaultJSON struct {
	InputPricePerM  float64 `json:"input_price_per_m"`
	OutputPricePerM float64 `json:"output_price_per_m"`
}
