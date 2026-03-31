package observability

import (
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promauto"
)

// Metrics holds all Prometheus metrics
type Metrics struct {
	RequestsTotal          *prometheus.CounterVec
	RequestDuration        *prometheus.HistogramVec
	UpstreamDuration       *prometheus.HistogramVec
	ActiveConnections      prometheus.Gauge
	LoggingQueueDepth      prometheus.Gauge
	LogsWrittenTotal       *prometheus.CounterVec
	LogsDroppedTotal       prometheus.Counter
	AuthLookupsTotal       *prometheus.CounterVec
	RateLimitExceededTotal *prometheus.CounterVec
	CostUSDTotal           *prometheus.CounterVec
	PanicsTotal            prometheus.Counter

	// Gap 6: Streaming error metrics
	StreamErrorsTotal      *prometheus.CounterVec

	// Gap 9: Pricing warning metrics
	PricingWarningsTotal   *prometheus.CounterVec

	// Gap 10: Provider mismatch detection
	ProviderMismatchTotal  *prometheus.CounterVec

	// Pricing registry shadow-mode discrepancy tracking
	// Measures abs(legacy - registry) / legacy per provider+model.
	// Target: p99 < 0.01 before Phase D cutover.
	PricingShadowDiscrepancyRatio *prometheus.HistogramVec
}

// NewMetrics creates and registers all metrics
func NewMetrics() *Metrics {
	return &Metrics{
		RequestsTotal: promauto.NewCounterVec(
			prometheus.CounterOpts{
				Name: "proxy_requests_total",
				Help: "Total number of proxy requests",
			},
			[]string{"provider", "endpoint", "status", "method"},
		),

		RequestDuration: promauto.NewHistogramVec(
			prometheus.HistogramOpts{
				Name:    "proxy_request_duration_seconds",
				Help:    "Request duration in seconds",
				Buckets: prometheus.DefBuckets,
			},
			[]string{"provider", "endpoint", "status"},
		),

		UpstreamDuration: promauto.NewHistogramVec(
			prometheus.HistogramOpts{
				Name:    "proxy_upstream_duration_seconds",
				Help:    "Upstream request duration in seconds",
				Buckets: prometheus.DefBuckets,
			},
			[]string{"provider", "status"},
		),

		ActiveConnections: promauto.NewGauge(
			prometheus.GaugeOpts{
				Name: "proxy_active_connections",
				Help: "Number of active connections",
			},
		),

		LoggingQueueDepth: promauto.NewGauge(
			prometheus.GaugeOpts{
				Name: "proxy_logging_queue_depth",
				Help: "Current logging queue depth",
			},
		),

		LogsWrittenTotal: promauto.NewCounterVec(
			prometheus.CounterOpts{
				Name: "proxy_logs_written_total",
				Help: "Total number of logs written to ClickHouse",
			},
			[]string{"status"},
		),

		LogsDroppedTotal: promauto.NewCounter(
			prometheus.CounterOpts{
				Name: "proxy_logs_dropped_total",
				Help: "Total number of logs dropped due to queue overflow",
			},
		),

		AuthLookupsTotal: promauto.NewCounterVec(
			prometheus.CounterOpts{
				Name: "proxy_auth_lookups_total",
				Help: "Total number of authentication lookups",
			},
			[]string{"cache_hit"},
		),

		RateLimitExceededTotal: promauto.NewCounterVec(
			prometheus.CounterOpts{
				Name: "proxy_rate_limit_exceeded_total",
				Help: "Total number of rate limit exceeded errors",
			},
			[]string{"workspace_id"},
		),

		CostUSDTotal: promauto.NewCounterVec(
			prometheus.CounterOpts{
				Name: "proxy_cost_usd_total",
				Help: "Total cost in USD",
			},
			[]string{"workspace_id", "model"},
		),

		PanicsTotal: promauto.NewCounter(
			prometheus.CounterOpts{
				Name: "proxy_panics_total",
				Help: "Total number of panics recovered",
			},
		),

		// Gap 6: Streaming error metrics
		StreamErrorsTotal: promauto.NewCounterVec(
			prometheus.CounterOpts{
				Name: "proxy_stream_errors_total",
				Help: "Total number of streaming errors",
			},
			[]string{"provider", "error_type"},
		),

		// Gap 9: Pricing warning metrics
		PricingWarningsTotal: promauto.NewCounterVec(
			prometheus.CounterOpts{
				Name: "proxy_pricing_warnings_total",
				Help: "Total number of pricing fallback warnings",
			},
			[]string{"provider", "model", "fallback_type"},
		),

		// Gap 10: Provider mismatch detection
		ProviderMismatchTotal: promauto.NewCounterVec(
			prometheus.CounterOpts{
				Name: "proxy_provider_mismatch_total",
				Help: "Total number of provider mismatch detections (model requested vs provider used)",
			},
			[]string{"url_provider", "model_provider", "model"},
		),

		// Pricing registry shadow discrepancy ratio
		PricingShadowDiscrepancyRatio: promauto.NewHistogramVec(
			prometheus.HistogramOpts{
				Name:    "proxy_pricing_shadow_discrepancy_ratio",
				Help:    "Absolute ratio of cost discrepancy between legacy YAML and HTTP registry pricing (|legacy-registry|/legacy). Used to validate registry accuracy before Phase D cutover.",
				Buckets: []float64{0.001, 0.005, 0.01, 0.02, 0.05, 0.10, 0.25, 0.50, 1.0},
			},
			[]string{"provider", "model"},
		),
	}
}
