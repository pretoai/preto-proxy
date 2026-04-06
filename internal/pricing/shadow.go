package pricing

import (
	"math"

	"github.com/preto-ai/preto-proxy/internal/observability"
	"go.uber.org/zap"
)

// ShadowCalculator wraps both the legacy YAML-backed Table and the new
// HTTP-backed PricingTable.
//
// Phase C (shadow mode): legacy is non-nil and authoritative. The registry is
// computed in parallel and any discrepancy is emitted as a Prometheus metric.
//
// Phase D (cutover): pass nil as legacy. The registry becomes the sole source.
//
// Both Table and PricingTable satisfy CostCalculatorBackend, so callers in
// handler.go and cost.go need no changes between phases.
type ShadowCalculator struct {
	legacy   CostCalculatorBackend // nil after Phase D cutover
	registry CostCalculatorBackend
	metrics  *observability.Metrics
	logger   *zap.Logger
}

// NewShadowCalculator creates a ShadowCalculator.
// Pass nil for legacy to use the registry as the sole authoritative source (Phase D).
func NewShadowCalculator(
	legacy CostCalculatorBackend,
	registry CostCalculatorBackend,
	metrics *observability.Metrics,
	logger *zap.Logger,
) *ShadowCalculator {
	return &ShadowCalculator{
		legacy:   legacy,
		registry: registry,
		metrics:  metrics,
		logger:   logger,
	}
}

// CalculateCost implements CostCalculatorBackend.
//
// When both sources are available (Phase C shadow mode):
//   - Returns the legacy result (YAML is authoritative)
//   - Also computes the registry result and emits a discrepancy metric
//
// When only registry is available (Phase D cutover):
//   - Returns the registry result
func (sc *ShadowCalculator) CalculateCost(provider, model string, inputTokens, outputTokens int) float64 {
	if sc.legacy == nil {
		return sc.registry.CalculateCost(provider, model, inputTokens, outputTokens)
	}

	legacyCost := sc.legacy.CalculateCost(provider, model, inputTokens, outputTokens)
	registryCost := sc.registry.CalculateCost(provider, model, inputTokens, outputTokens)

	sc.recordDiscrepancy(provider, model, legacyCost, registryCost)
	return legacyCost
}

// CalculateCostWithTiering implements CostCalculatorBackend.
func (sc *ShadowCalculator) CalculateCostWithTiering(provider, model string, inputTokens, outputTokens int) (float64, bool) {
	if sc.legacy == nil {
		return sc.registry.CalculateCostWithTiering(provider, model, inputTokens, outputTokens)
	}
	// Phase C: legacy is authoritative
	return sc.legacy.CalculateCostWithTiering(provider, model, inputTokens, outputTokens)
}

// GetContextWindow implements CostCalculatorBackend.
func (sc *ShadowCalculator) GetContextWindow(provider, model string) int {
	if sc.legacy == nil {
		return sc.registry.GetContextWindow(provider, model)
	}
	return sc.legacy.GetContextWindow(provider, model)
}

// CalculateCharacterCost implements CostCalculatorBackend.
func (sc *ShadowCalculator) CalculateCharacterCost(provider, model string, characters int) float64 {
	if sc.legacy == nil {
		return sc.registry.CalculateCharacterCost(provider, model, characters)
	}
	return sc.legacy.CalculateCharacterCost(provider, model, characters)
}

// recordDiscrepancy emits a Prometheus observation when both sources produce
// non-zero costs so we can monitor shadow accuracy before Phase D cutover.
func (sc *ShadowCalculator) recordDiscrepancy(provider, model string, legacy, registry float64) {
	if sc.metrics == nil || sc.metrics.PricingShadowDiscrepancyRatio == nil {
		return
	}
	if legacy == 0 || registry == 0 {
		return
	}
	ratio := math.Abs(legacy-registry) / legacy
	sc.metrics.PricingShadowDiscrepancyRatio.
		WithLabelValues(provider, model).
		Observe(ratio)
}
