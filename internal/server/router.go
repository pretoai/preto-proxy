package server

import (
	"net/http"

	sentryhttp "github.com/getsentry/sentry-go/http"
	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
	"github.com/preto-ai/preto-proxy/internal/health"
	chimiddleware "github.com/preto-ai/preto-proxy/internal/middleware"
	"github.com/preto-ai/preto-proxy/internal/proxy"
	"go.uber.org/zap"
)

// RouterDeps holds all dependencies for router creation
type RouterDeps struct {
	HealthHandler    *health.Handler
	ProxyHandler     *proxy.Handler
	AuthMiddleware   *chimiddleware.Authenticator
	RateLimiter      *chimiddleware.RateLimiter
	Logger           *zap.Logger
}

// NewRouter creates a new Chi router with middleware
func NewRouter(deps *RouterDeps) http.Handler {
	r := chi.NewRouter()

	// Global middleware
	r.Use(middleware.RequestID)
	r.Use(sentryhttp.New(sentryhttp.Options{Repanic: true}).Handle)
	r.Use(chimiddleware.Logger(deps.Logger))
	r.Use(chimiddleware.Recoverer(deps.Logger))
	r.Use(middleware.RealIP)

	// Health endpoints (no auth required)
	r.Get("/health", deps.HealthHandler.Health)
	r.Get("/ready", deps.HealthHandler.Ready)
	r.Get("/live", deps.HealthHandler.Live)

	// Proxy routes with authentication and rate limiting
	r.Route("/v1/openai", func(r chi.Router) {
		// Phase 2: Authentication middleware
		r.Use(deps.AuthMiddleware.Middleware)

		// Phase 2: Rate limiting middleware
		r.Use(deps.RateLimiter.Middleware)

		// Mount proxy handler for all OpenAI endpoints
		r.HandleFunc("/*", deps.ProxyHandler.ServeHTTP)
	})

	// Anthropic proxy routes (same middleware stack)
	r.Route("/v1/anthropic", func(r chi.Router) {
		r.Use(deps.AuthMiddleware.Middleware)
		r.Use(deps.RateLimiter.Middleware)

		// Mount proxy handler for all Anthropic endpoints
		r.HandleFunc("/*", deps.ProxyHandler.ServeHTTP)
	})

	// NVIDIA NIM proxy routes (OpenAI-compatible, same middleware stack)
	r.Route("/v1/nvidia", func(r chi.Router) {
		r.Use(deps.AuthMiddleware.Middleware)
		r.Use(deps.RateLimiter.Middleware)

		r.HandleFunc("/*", deps.ProxyHandler.ServeHTTP)
	})

	// Gemini native API routes (generativelanguage.googleapis.com/v1beta/*)
	r.Route("/v1/gemini", func(r chi.Router) {
		r.Use(deps.AuthMiddleware.Middleware)
		r.Use(deps.RateLimiter.Middleware)

		r.HandleFunc("/*", deps.ProxyHandler.ServeHTTP)
	})

	// Gemini OpenAI-compatible routes (generativelanguage.googleapis.com/v1beta/openai/*)
	r.Route("/v1/gemini-openai", func(r chi.Router) {
		r.Use(deps.AuthMiddleware.Middleware)
		r.Use(deps.RateLimiter.Middleware)

		r.HandleFunc("/*", deps.ProxyHandler.ServeHTTP)
	})

	return r
}

// RouterConfig holds dependencies for router creation
type RouterConfig struct {
	HealthHandler *health.Handler
	ProxyHandler  *proxy.Handler
	Logger        *zap.Logger
}
