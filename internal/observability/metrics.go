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
	}
}
