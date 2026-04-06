package pricing

import (
	"fmt"
	"sync"

	"github.com/preto-ai/preto-proxy/internal/observability"
	"go.uber.org/zap"
)

// PricingTable is the HTTP-backed in-memory pricing table.
// It satisfies CostCalculatorBackend and exposes the same method surface as
// the legacy Table so callers can be switched by changing the field type.
//
// The fallback chain mirrors Table.CalculateCost:
//
//	exact key → normalized key → provider default → global default → 0
type PricingTable struct {
	mu              sync.RWMutex
	models          map[string]*RegistryEntry  // key: "provider:model_name"
	providerDefault map[string]*RegistryEntry  // key: provider
	globalDefault   *RegistryEntry
	etag            string
	logger          *zap.Logger
	metrics         *observability.Metrics
}

// NewPricingTable creates an empty PricingTable.
// Call Swap() to populate it from a RegistryResponse.
func NewPricingTable(logger *zap.Logger, metrics *observability.Metrics) *PricingTable {
	return &PricingTable{
		models:          make(map[string]*RegistryEntry),
		providerDefault: make(map[string]*RegistryEntry),
		logger:          logger,
		metrics:         metrics,
	}
}

// ETag returns the ETag of the currently loaded registry snapshot.
func (pt *PricingTable) ETag() string {
	pt.mu.RLock()
	defer pt.mu.RUnlock()
	return pt.etag
}

// Swap atomically replaces the entire in-memory pricing state from a new RegistryResponse.
// Called by RegistryLoader after a successful 200 fetch.
// All map construction happens outside the lock; the lock is held only for the pointer swaps.
func (pt *PricingTable) Swap(resp *RegistryResponse) {
	newModels := make(map[string]*RegistryEntry, len(resp.Entries))
	for _, e := range resp.Entries {
		entry := &RegistryEntry{
			Provider:        e.Provider,
			ModelName:       e.ModelName,
			InputPricePerM:  e.InputPricePerM,
			OutputPricePerM: e.OutputPricePerM,
			CharPricePerM:   e.CharPricePerM,
			ContextWindow:   e.ContextWindow,
			MaxOutputTokens: e.MaxOutputTokens,
			// Context-length tiered pricing (Gemini models)
			LongContextInputPricePerM:  e.LongContextInputPricePerM,
			LongContextOutputPricePerM: e.LongContextOutputPricePerM,
			LongContextThresholdTokens: e.LongContextThresholdTokens,
		}
		key := fmt.Sprintf("%s:%s", e.Provider, e.ModelName)
		newModels[key] = entry
	}

	// Build provider defaults map (Step 3 fallback) from the API response.
	newProviderDefault := make(map[string]*RegistryEntry, len(resp.ProviderDefaults))
	for provider, d := range resp.ProviderDefaults {
		newProviderDefault[provider] = &RegistryEntry{
			Provider:        provider,
			InputPricePerM:  d.InputPricePerM,
			OutputPricePerM: d.OutputPricePerM,
		}
	}

	// Build global default (Step 4 fallback).
	var newGlobalDefault *RegistryEntry
	if resp.GlobalDefault != nil {
		newGlobalDefault = &RegistryEntry{
			InputPricePerM:  resp.GlobalDefault.InputPricePerM,
			OutputPricePerM: resp.GlobalDefault.OutputPricePerM,
		}
	}

	pt.mu.Lock()
	pt.models = newModels
	pt.providerDefault = newProviderDefault
	pt.globalDefault = newGlobalDefault
	pt.etag = resp.ETag
	pt.mu.Unlock()

	// Emit Gap 3.2 metric: number of models loaded
	if pt.metrics != nil && pt.metrics.PricingModelsTotal != nil {
		pt.metrics.PricingModelsTotal.Set(float64(len(newModels)))
	}

	if pt.logger != nil {
		pt.logger.Info("pricing registry swapped",
			zap.Int("models", len(newModels)),
			zap.Int("provider_defaults", len(newProviderDefault)),
			zap.Bool("global_default", newGlobalDefault != nil),
			zap.String("etag", resp.ETag),
		)
	}
}

// CalculateCost implements CostCalculatorBackend.
func (pt *PricingTable) CalculateCost(provider, model string, inputTokens, outputTokens int) float64 {
	cost, _ := pt.CalculateCostWithTiering(provider, model, inputTokens, outputTokens)
	return cost
}

// CalculateCostWithTiering implements CostCalculatorBackend.
// Returns the cost and whether long-context tiered pricing was applied.
func (pt *PricingTable) CalculateCostWithTiering(provider, model string, inputTokens, outputTokens int) (float64, bool) {
	pt.mu.RLock()
	defer pt.mu.RUnlock()

	entry := pt.lookup(provider, model)
	if entry == nil {
		return 0, false
	}

	// Check context-length tiered pricing: threshold is exclusive (> not >=)
	if entry.LongContextThresholdTokens > 0 &&
		inputTokens > entry.LongContextThresholdTokens &&
		entry.LongContextInputPricePerM > 0 {
		cost := calculateCost(entry.LongContextInputPricePerM, entry.LongContextOutputPricePerM, inputTokens, outputTokens)
		return cost, true
	}

	return calculateCost(entry.InputPricePerM, entry.OutputPricePerM, inputTokens, outputTokens), false
}

// GetContextWindow implements CostCalculatorBackend.
func (pt *PricingTable) GetContextWindow(provider, model string) int {
	pt.mu.RLock()
	defer pt.mu.RUnlock()

	if entry := pt.lookup(provider, model); entry != nil {
		return entry.ContextWindow
	}
	return 0
}

// CalculateCharacterCost implements CostCalculatorBackend.
func (pt *PricingTable) CalculateCharacterCost(provider, model string, characters int) float64 {
	pt.mu.RLock()
	defer pt.mu.RUnlock()

	key := fmt.Sprintf("%s:%s", provider, model)
	if entry, ok := pt.models[key]; ok && entry.CharPricePerM > 0 {
		return (float64(characters) / 1_000_000.0) * entry.CharPricePerM
	}
	normalized := normalizeModelName(provider, model)
	if normalized != model {
		normKey := fmt.Sprintf("%s:%s", provider, normalized)
		if entry, ok := pt.models[normKey]; ok && entry.CharPricePerM > 0 {
			return (float64(characters) / 1_000_000.0) * entry.CharPricePerM
		}
	}
	return 0
}

// lookup performs the 4-step fallback chain (must be called with mu held).
func (pt *PricingTable) lookup(provider, model string) *RegistryEntry {
	// Step 1: exact key
	key := fmt.Sprintf("%s:%s", provider, model)
	if entry, ok := pt.models[key]; ok {
		return entry
	}

	// Step 2: normalized key
	normalized := normalizeModelName(provider, model)
	if normalized != model {
		normKey := fmt.Sprintf("%s:%s", provider, normalized)
		if entry, ok := pt.models[normKey]; ok {
			return entry
		}
	}

	// Step 3: provider default
	if entry, ok := pt.providerDefault[provider]; ok {
		if pt.metrics != nil {
			pt.metrics.PricingWarningsTotal.WithLabelValues(provider, model, "provider_default").Inc()
		}
		return entry
	}

	// Step 4: global default
	if pt.globalDefault != nil {
		if pt.metrics != nil {
			pt.metrics.PricingWarningsTotal.WithLabelValues(provider, model, "global_default").Inc()
		}
		return pt.globalDefault
	}

	return nil
}

// Len returns the number of models currently loaded (used by metrics/tests).
func (pt *PricingTable) Len() int {
	pt.mu.RLock()
	defer pt.mu.RUnlock()
	return len(pt.models)
}
