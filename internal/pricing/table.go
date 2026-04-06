package pricing

import (
	"fmt"
	"regexp"
	"sync"

	"github.com/preto-ai/preto-proxy/internal/observability"
	"go.uber.org/zap"
)

// ModelPricing holds pricing information for a specific model
type ModelPricing struct {
	Name            string  `yaml:"name"`
	NormalizedName  string  `yaml:"normalized_name"`
	Provider        string  `yaml:"provider"`
	InputPricePerM  float64 `yaml:"input_price_per_1m"`
	OutputPricePerM float64 `yaml:"output_price_per_1m"`
	ContextWindow   int     `yaml:"context_window"`
	CharPricePerM   float64 `yaml:"char_price_per_1m"`

	// Context-length tiered pricing (currently used by Gemini 2.5 Pro and Flash).
	// When InputPricePerM > LongContextThresholdTokens, LongContextInputPricePerM
	// and LongContextOutputPricePerM are used instead.
	// Zero values disable tiered pricing for this model.
	LongContextThresholdTokens int     `yaml:"long_context_threshold_tokens"`
	LongContextInputPricePerM  float64 `yaml:"long_context_input_per_1m"`
	LongContextOutputPricePerM float64 `yaml:"long_context_output_per_1m"`

	// Batch API pricing (currently used by Gemini Batch API — 50% discount).
	// When non-zero, these override the standard prices for batch requests.
	// Batch detection is done by the caller (path contains /batches).
	BatchInputPricePerM  float64 `yaml:"batch_input_per_1m"`
	BatchOutputPricePerM float64 `yaml:"batch_output_per_1m"`
}

// ProviderDefault holds default pricing for a provider
type ProviderDefault struct {
	InputPricePerM  float64
	OutputPricePerM float64
}

// Table holds an in-memory pricing table
type Table struct {
	models           map[string]*ModelPricing // key: "provider:model"
	providerDefaults map[string]*ProviderDefault
	globalDefault    *ProviderDefault
	mu               sync.RWMutex
	logger           *zap.Logger
	metrics          *observability.Metrics
}

// NewTable creates a new pricing table
func NewTable() *Table {
	// Create a no-op logger for now (will be set by caller if needed)
	logger, _ := zap.NewProduction()

	return &Table{
		models:          make(map[string]*ModelPricing),
		providerDefaults: make(map[string]*ProviderDefault),
		logger:          logger,
	}
}

// SetLogger sets the logger for the pricing table
func (t *Table) SetLogger(logger *zap.Logger) {
	t.logger = logger
}

// SetMetrics sets the metrics collector for the pricing table
func (t *Table) SetMetrics(metrics *observability.Metrics) {
	t.metrics = metrics
}

// AddModel adds a model to the pricing table
func (t *Table) AddModel(model *ModelPricing) {
	t.mu.Lock()
	defer t.mu.Unlock()

	// Index by provider:model
	key := fmt.Sprintf("%s:%s", model.Provider, model.Name)
	t.models[key] = model

	// Also index by provider:normalized_name
	if model.NormalizedName != model.Name {
		normalizedKey := fmt.Sprintf("%s:%s", model.Provider, model.NormalizedName)
		t.models[normalizedKey] = model
	}
}

// AddProviderDefault adds a default pricing for a provider
func (t *Table) AddProviderDefault(provider string, inputPricePerM, outputPricePerM float64) {
	t.mu.Lock()
	defer t.mu.Unlock()

	t.providerDefaults[provider] = &ProviderDefault{
		InputPricePerM:  inputPricePerM,
		OutputPricePerM: outputPricePerM,
	}
}

// SetGlobalDefault sets the global fallback pricing
func (t *Table) SetGlobalDefault(inputPricePerM, outputPricePerM float64) {
	t.mu.Lock()
	defer t.mu.Unlock()

	t.globalDefault = &ProviderDefault{
		InputPricePerM:  inputPricePerM,
		OutputPricePerM: outputPricePerM,
	}
}

// GetPricing retrieves pricing for a model
// This is kept for backward compatibility
func (t *Table) GetPricing(modelName string) (*ModelPricing, error) {
	t.mu.RLock()
	defer t.mu.RUnlock()

	// Try to find with "openai:" prefix for backward compatibility
	key := fmt.Sprintf("openai:%s", modelName)
	if pricing, ok := t.models[key]; ok {
		return pricing, nil
	}

	return nil, fmt.Errorf("pricing not found for model: %s", modelName)
}

// CalculateCost calculates the cost in USD for a given token usage
// Now requires provider parameter for correct default fallback
func (t *Table) CalculateCost(provider, modelName string, inputTokens, outputTokens int) float64 {
	t.mu.RLock()
	defer t.mu.RUnlock()

	// Step 1: Try exact match
	key := fmt.Sprintf("%s:%s", provider, modelName)
	if pricing, ok := t.models[key]; ok {
		return calculateCostTiered(pricing, inputTokens, outputTokens)
	}

	// Step 2: Try normalized match
	normalized := normalizeModelName(provider, modelName)
	if normalized != modelName {
		normalizedKey := fmt.Sprintf("%s:%s", provider, normalized)
		if pricing, ok := t.models[normalizedKey]; ok {
			return calculateCostTiered(pricing, inputTokens, outputTokens)
		}
	}

	// Step 3: Fall back to provider default
	if providerDefault, ok := t.providerDefaults[provider]; ok {
		if t.logger != nil {
			t.logger.Warn("using provider default pricing",
				zap.String("provider", provider),
				zap.String("model", modelName),
			)
		}
		// Gap 9: Emit pricing warning metric
		if t.metrics != nil {
			t.metrics.PricingWarningsTotal.WithLabelValues(provider, modelName, "provider_default").Inc()
		}
		return calculateCost(providerDefault.InputPricePerM, providerDefault.OutputPricePerM, inputTokens, outputTokens)
	}

	// Step 4: Fall back to global default
	if t.globalDefault != nil {
		if t.logger != nil {
			t.logger.Warn("using global default pricing",
				zap.String("provider", provider),
				zap.String("model", modelName),
			)
		}
		// Gap 9: Emit pricing warning metric
		if t.metrics != nil {
			t.metrics.PricingWarningsTotal.WithLabelValues(provider, modelName, "global_default").Inc()
		}
		return calculateCost(t.globalDefault.InputPricePerM, t.globalDefault.OutputPricePerM, inputTokens, outputTokens)
	}

	// No pricing found at all - return 0 and log error
	if t.logger != nil {
		t.logger.Error("no pricing found for model",
			zap.String("provider", provider),
			zap.String("model", modelName),
		)
	}
	return 0
}

// CalculateCostWithTiering implements CostCalculatorBackend.
// Returns the cost and whether long-context tiered pricing was applied.
func (t *Table) CalculateCostWithTiering(provider, modelName string, inputTokens, outputTokens int) (float64, bool) {
	t.mu.RLock()
	defer t.mu.RUnlock()

	// Step 1: exact match
	key := fmt.Sprintf("%s:%s", provider, modelName)
	if pricing, ok := t.models[key]; ok {
		if pricing.LongContextThresholdTokens > 0 &&
			inputTokens > pricing.LongContextThresholdTokens &&
			pricing.LongContextInputPricePerM > 0 {
			return calculateCost(pricing.LongContextInputPricePerM, pricing.LongContextOutputPricePerM, inputTokens, outputTokens), true
		}
		return calculateCostTiered(pricing, inputTokens, outputTokens), false
	}

	// Step 2: normalized match
	normalized := normalizeModelName(provider, modelName)
	if normalized != modelName {
		normalizedKey := fmt.Sprintf("%s:%s", provider, normalized)
		if pricing, ok := t.models[normalizedKey]; ok {
			if pricing.LongContextThresholdTokens > 0 &&
				inputTokens > pricing.LongContextThresholdTokens &&
				pricing.LongContextInputPricePerM > 0 {
				return calculateCost(pricing.LongContextInputPricePerM, pricing.LongContextOutputPricePerM, inputTokens, outputTokens), true
			}
			return calculateCostTiered(pricing, inputTokens, outputTokens), false
		}
	}

	// Fallback steps: no tiering possible
	cost := t.CalculateCost(provider, modelName, inputTokens, outputTokens)
	return cost, false
}

// calculateCost is a helper to calculate cost from pricing and tokens
func calculateCost(inputPricePerM, outputPricePerM float64, inputTokens, outputTokens int) float64 {
	inputCost := (float64(inputTokens) / 1_000_000.0) * inputPricePerM
	outputCost := (float64(outputTokens) / 1_000_000.0) * outputPricePerM
	return inputCost + outputCost
}

// calculateCostTiered applies context-length tiered pricing if the model has
// a long-context threshold and the input exceeds it.
// Currently used for Gemini 2.5 Pro and Flash (2x rate above 200K tokens).
func calculateCostTiered(pricing *ModelPricing, inputTokens, outputTokens int) float64 {
	inputPricePerM := pricing.InputPricePerM
	outputPricePerM := pricing.OutputPricePerM

	if pricing.LongContextThresholdTokens > 0 &&
		inputTokens > pricing.LongContextThresholdTokens &&
		pricing.LongContextInputPricePerM > 0 {
		inputPricePerM = pricing.LongContextInputPricePerM
		outputPricePerM = pricing.LongContextOutputPricePerM
	}

	return calculateCost(inputPricePerM, outputPricePerM, inputTokens, outputTokens)
}

// GetContextWindow returns the context window size for a model.
// Uses the same fallback chain as CalculateCost: exact → normalized → 0.
func (t *Table) GetContextWindow(provider, modelName string) int {
	t.mu.RLock()
	defer t.mu.RUnlock()

	// Step 1: Exact match
	key := fmt.Sprintf("%s:%s", provider, modelName)
	if pricing, ok := t.models[key]; ok && pricing.ContextWindow > 0 {
		return pricing.ContextWindow
	}

	// Step 2: Normalized match
	normalized := normalizeModelName(provider, modelName)
	if normalized != modelName {
		normalizedKey := fmt.Sprintf("%s:%s", provider, normalized)
		if pricing, ok := t.models[normalizedKey]; ok && pricing.ContextWindow > 0 {
			return pricing.ContextWindow
		}
	}

	return 0
}

// CalculateCharacterCost calculates cost in USD for character-based billing (TTS)
func (t *Table) CalculateCharacterCost(provider, modelName string, characters int) float64 {
	t.mu.RLock()
	defer t.mu.RUnlock()

	// Step 1: Exact match
	key := fmt.Sprintf("%s:%s", provider, modelName)
	if pricing, ok := t.models[key]; ok && pricing.CharPricePerM > 0 {
		return (float64(characters) / 1_000_000.0) * pricing.CharPricePerM
	}

	// Step 2: Normalized match
	normalized := normalizeModelName(provider, modelName)
	if normalized != modelName {
		normalizedKey := fmt.Sprintf("%s:%s", provider, normalized)
		if pricing, ok := t.models[normalizedKey]; ok && pricing.CharPricePerM > 0 {
			return (float64(characters) / 1_000_000.0) * pricing.CharPricePerM
		}
	}

	if t.logger != nil {
		t.logger.Warn("no character pricing found for model",
			zap.String("provider", provider),
			zap.String("model", modelName),
		)
	}
	return 0
}

// normalizeModelName applies provider-specific normalization
func normalizeModelName(provider, model string) string {
	switch provider {
	case "gemini":
		// Gemini API returns versioned names like gemini-2.5-flash-001.
		// Strip -NNN (3-digit version) suffix to get canonical name.
		re := regexp.MustCompile(`-\d{3}$`)
		if normalized := re.ReplaceAllString(model, ""); normalized != model {
			return normalized
		}
		// Also handle dated preview suffixes like -exp-03-25, -preview-0325
		reDate := regexp.MustCompile(`-(exp|preview)-\d{4,6}$`)
		return reDate.ReplaceAllString(model, "")

	case "anthropic":
		// Strip -YYYYMMDD suffix
		re := regexp.MustCompile(`-\d{8}$`)
		return re.ReplaceAllString(model, "")

	case "openai":
		// Known OpenAI normalizations
		normalizations := map[string]string{
			"gpt-4o-2024-11-20":      "gpt-4o",
			"gpt-4o-mini-2024-07-18": "gpt-4o-mini",
			"gpt-4-turbo-2024-04-09": "gpt-4-turbo",
			"gpt-4-turbo-preview":    "gpt-4-turbo",
			"gpt-4-0613":             "gpt-4",
			"gpt-3.5-turbo-0125":     "gpt-3.5-turbo",
			"gpt-3.5-turbo-1106":     "gpt-3.5-turbo",
			"o1-preview":             "o1",
		}
		if normalized, ok := normalizations[model]; ok {
			return normalized
		}
	}

	return model
}
