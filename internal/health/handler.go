package health

import (
	"context"
	"net/http"
	"time"

	"github.com/preto-ai/preto-proxy/pkg/clickhouse"
	"github.com/preto-ai/preto-proxy/pkg/httputil"
	"github.com/preto-ai/preto-proxy/pkg/postgres"
	"github.com/preto-ai/preto-proxy/pkg/redis"
)

// Handler handles health check endpoints
type Handler struct {
	pg *postgres.Client
	ch *clickhouse.Client
	rd *redis.Client
}

// NewHandler creates a new health handler
func NewHandler(pg *postgres.Client, ch *clickhouse.Client, rd *redis.Client) *Handler {
	return &Handler{
		pg: pg,
		ch: ch,
		rd: rd,
	}
}

// HealthResponse represents the health check response
type HealthResponse struct {
	Status   string            `json:"status"`
	Services map[string]string `json:"services"`
}

// Health returns the health status of the service
func (h *Handler) Health(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
	defer cancel()

	resp := HealthResponse{
		Status:   "healthy",
		Services: make(map[string]string),
	}

	// Check PostgreSQL
	if err := h.pg.Ping(ctx); err != nil {
		resp.Status = "degraded"
		resp.Services["postgres"] = "unhealthy"
	} else {
		resp.Services["postgres"] = "healthy"
	}

	// Check ClickHouse
	if err := h.ch.Ping(ctx); err != nil {
		resp.Status = "degraded"
		resp.Services["clickhouse"] = "unhealthy"
	} else {
		resp.Services["clickhouse"] = "healthy"
	}

	// Check Redis
	if err := h.rd.Ping(ctx); err != nil {
		resp.Status = "degraded"
		resp.Services["redis"] = "unhealthy"
	} else {
		resp.Services["redis"] = "healthy"
	}

	statusCode := http.StatusOK
	if resp.Status == "degraded" {
		statusCode = http.StatusServiceUnavailable
	}

	httputil.JSONResponse(w, statusCode, resp)
}

// Ready returns readiness status
func (h *Handler) Ready(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
	defer cancel()

	// Check if all services are accessible
	if err := h.pg.Ping(ctx); err != nil {
		http.Error(w, "not ready", http.StatusServiceUnavailable)
		return
	}

	if err := h.ch.Ping(ctx); err != nil {
		http.Error(w, "not ready", http.StatusServiceUnavailable)
		return
	}

	if err := h.rd.Ping(ctx); err != nil {
		http.Error(w, "not ready", http.StatusServiceUnavailable)
		return
	}

	httputil.JSONResponse(w, http.StatusOK, map[string]string{"status": "ready"})
}

// Live returns liveness status (always returns 200 if the process is running)
func (h *Handler) Live(w http.ResponseWriter, r *http.Request) {
	httputil.JSONResponse(w, http.StatusOK, map[string]string{"status": "alive"})
}
