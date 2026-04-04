package guardrails

import (
	"github.com/preto-ai/preto-proxy/internal/observability"
)

// MetricsAdapter wraps observability.Metrics to satisfy cbMetricsReporter.
type MetricsAdapter struct {
	m *observability.Metrics
}

// NewMetricsAdapter creates a cbMetricsReporter backed by the shared Metrics instance.
func NewMetricsAdapter(m *observability.Metrics) cbMetricsReporter {
	if m == nil {
		return nil
	}
	return &MetricsAdapter{m: m}
}

func (a *MetricsAdapter) SetCBState(endpoint string, state int32) {
	a.m.PIICircuitBreakerState.WithLabelValues(endpoint).Set(float64(state))
}

func (a *MetricsAdapter) ObserveMaskingDuration(template string, seconds float64) {
	a.m.PIIMaskingDuration.WithLabelValues(template).Observe(seconds)
}

func (a *MetricsAdapter) ObserveOCRDuration(result string, seconds float64) {
	a.m.PIIOCRDuration.WithLabelValues(result).Observe(seconds)
}

func (a *MetricsAdapter) IncrementEntitiesDetected(workspaceID, entityType, maskingAction string) {
	a.m.PIIEntitiesDetectedTotal.WithLabelValues(workspaceID, entityType, maskingAction).Inc()
}

// ensure interface satisfaction at compile time
var _ cbMetricsReporter = (*MetricsAdapter)(nil)
