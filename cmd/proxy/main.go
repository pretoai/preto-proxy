package main

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/getsentry/sentry-go"
	"github.com/joho/godotenv"
	"github.com/preto-ai/preto-proxy/internal/auth"
	"github.com/preto-ai/preto-proxy/internal/cache"
	"github.com/preto-ai/preto-proxy/internal/config"
	"github.com/preto-ai/preto-proxy/internal/guardrails"
	"github.com/preto-ai/preto-proxy/internal/health"
	"github.com/preto-ai/preto-proxy/internal/logging"
	"github.com/preto-ai/preto-proxy/internal/middleware"
	"github.com/preto-ai/preto-proxy/internal/observability"
	"github.com/preto-ai/preto-proxy/internal/planlimits"
	"github.com/preto-ai/preto-proxy/internal/pricing"
	"github.com/preto-ai/preto-proxy/internal/proxy"
	"github.com/preto-ai/preto-proxy/internal/routing"
	"github.com/preto-ai/preto-proxy/internal/server"
	"github.com/preto-ai/preto-proxy/pkg/clickhouse"
	"github.com/preto-ai/preto-proxy/pkg/postgres"
	pkgredis "github.com/preto-ai/preto-proxy/pkg/redis"
	"go.uber.org/zap"
	"go.uber.org/zap/zapcore"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintf(os.Stderr, "error: %v\n", err)
		os.Exit(1)
	}
}

func run() error {
	// Load .env file if it exists (ignore error if not found)
	_ = godotenv.Load()

	// Load configuration
	cfg, err := config.Load("")
	if err != nil {
		return fmt.Errorf("failed to load config: %w", err)
	}

	// Initialize logger
	logger, err := initLogger(cfg.Server.LogLevel)
	if err != nil {
		return fmt.Errorf("failed to initialize logger: %w", err)
	}
	defer logger.Sync()

	// Initialize Sentry
	{
		dsn := cfg.Server.SentryDSN
		if dsn == "" {
			dsn = "https://d414696d1c65daf8d30793976a2eeaef@o4511081174466560.ingest.us.sentry.io/4511084359843840"
		}
		err := sentry.Init(sentry.ClientOptions{
			Dsn:              dsn,
			Environment:      cfg.Server.Env,
			Release:          "preto-proxy@0.1.0",
			TracesSampleRate: 0.1,
			EnableTracing:    true,
		})
		if err != nil {
			logger.Error("sentry initialization failed", zap.Error(err))
		} else {
			logger.Info("sentry initialized")
			defer sentry.Flush(2 * time.Second)
		}
	}

	logger.Info("starting preto-proxy",
		zap.String("env", cfg.Server.Env),
		zap.Int("port", cfg.Server.Port),
	)

	ctx := context.Background()

	// Initialize metrics (available for middleware integration)
	metrics := observability.NewMetrics()
	logger.Info("metrics initialized")

	// Initialize database clients
	pgClient, err := postgres.New(ctx, cfg.Postgres)
	if err != nil {
		return fmt.Errorf("failed to connect to postgres: %w", err)
	}
	defer pgClient.Close()
	logger.Info("connected to postgres")

	chClient, err := clickhouse.New(ctx, cfg.ClickHouse)
	if err != nil {
		return fmt.Errorf("failed to connect to clickhouse: %w", err)
	}
	defer chClient.Close()
	logger.Info("connected to clickhouse")

	redisClient, err := pkgredis.New(ctx, cfg.Redis)
	if err != nil {
		return fmt.Errorf("failed to connect to redis: %w", err)
	}
	defer redisClient.Close()
	logger.Info("connected to redis")

	// Initialize handlers
	healthHandler := health.NewHandler(pgClient, chClient, redisClient)

	// Initialize crypto for stored provider keys
	crypto, err := auth.NewCrypto(cfg.Encryption.Key)
	if err != nil {
		return fmt.Errorf("failed to initialize crypto: %w", err)
	}

	// Initialize key store
	keyStore := auth.NewKeyStore(pgClient.Pool(), redisClient, crypto, logger)

	// Initialize authentication middleware
	authMiddleware := middleware.NewAuthenticator(keyStore, logger)

	// Initialize rate limiter
	rateLimiter := middleware.NewRateLimiter(redisClient, cfg.RateLimit, logger)

	// Initialize plan limits checker
	planLimitsChecker := planlimits.NewChecker(redisClient, logger)

	// Phase D: HTTP registry is the authoritative pricing source.
	// Pricing data is synced from LiteLLM into PostgreSQL by preto-api and served
	// at /internal/pricing-registry. The proxy loads it at startup and refreshes
	// every 5 minutes in the background.
	registryTable := pricing.NewPricingTable(logger, metrics)
	registryLoader := pricing.NewRegistryLoader(
		pricing.RegistryLoaderConfig{
			Endpoint:        cfg.Pricing.RegistryEndpoint,
			RefreshInterval: cfg.Pricing.RefreshInterval,
			HTTPTimeout:     cfg.Pricing.HTTPTimeout,
		},
		registryTable,
		logger,
	)

	if err := registryLoader.Start(ctx); err != nil {
		// Non-fatal: registry may be unavailable right after a cold deploy.
		// The proxy starts with an empty table and retries in the background.
		logger.Warn("pricing registry unavailable at startup — costs will be $0 until first successful refresh",
			zap.String("endpoint", cfg.Pricing.RegistryEndpoint),
			zap.Error(err),
		)
	} else {
		logger.Info("pricing registry loaded from HTTP endpoint",
			zap.String("endpoint", cfg.Pricing.RegistryEndpoint),
		)
	}

	activePricingTable := pricing.CostCalculatorBackend(registryTable)
	logger.Info("pricing: registry mode active (HTTP registry authoritative)")

	// Initialize async logging pipeline
	loggingPipeline := logging.NewPipeline(
		cfg.Logging,
		cfg.CircuitBreaker,
		chClient,
		redisClient,
		activePricingTable,
		logger,
	)
	loggingPipeline.Start()
	logger.Info("logging pipeline started")

	// Initialize provider registry
	registry := proxy.NewRegistry()

	// Register OpenAI provider
	openaiProvider, err := proxy.NewOpenAIProvider(cfg.Proxy.OpenAI.BaseURL, cfg.Proxy.OpenAI)
	if err != nil {
		return fmt.Errorf("failed to create openai provider: %w", err)
	}
	registry.Register(openaiProvider)
	logger.Info("registered provider", zap.String("provider", "openai"))

	// Register Anthropic provider
	anthropicProvider, err := proxy.NewAnthropicProvider(cfg.Proxy.Anthropic.BaseURL, cfg.Proxy.Anthropic)
	if err != nil {
		return fmt.Errorf("failed to create anthropic provider: %w", err)
	}
	registry.Register(anthropicProvider)
	logger.Info("registered provider",
		zap.String("provider", "anthropic"),
		zap.String("api_version", cfg.Proxy.Anthropic.DefaultAPIVersion),
	)

	// Register NVIDIA NIM provider (OpenAI-compatible)
	nvidiaProvider, err := proxy.NewNvidiaProvider(cfg.Proxy.Nvidia.BaseURL, cfg.Proxy.Nvidia)
	if err != nil {
		return fmt.Errorf("failed to create nvidia provider: %w", err)
	}
	registry.Register(nvidiaProvider)
	logger.Info("registered provider", zap.String("provider", "nvidia"))

	// Register Gemini native API provider
	geminiProvider, err := proxy.NewGeminiProvider(cfg.Proxy.Gemini.BaseURL, cfg.Proxy.Gemini)
	if err != nil {
		return fmt.Errorf("failed to create gemini provider: %w", err)
	}
	registry.Register(geminiProvider)
	logger.Info("registered provider", zap.String("provider", "gemini"))

	// Register Gemini OpenAI-compatible provider
	geminiOpenAIProvider, err := proxy.NewGeminiOpenAIProvider(cfg.Proxy.GeminiOpenAI.BaseURL, cfg.Proxy.GeminiOpenAI)
	if err != nil {
		return fmt.Errorf("failed to create gemini-openai provider: %w", err)
	}
	registry.Register(geminiOpenAIProvider)
	logger.Info("registered provider", zap.String("provider", "gemini-openai"))

	// Register ElevenLabs TTS provider
	elevenlabsProvider, err := proxy.NewElevenLabsProvider(cfg.Proxy.ElevenLabs.BaseURL, cfg.Proxy.ElevenLabs)
	if err != nil {
		return fmt.Errorf("failed to create elevenlabs provider: %w", err)
	}
	registry.Register(elevenlabsProvider)
	logger.Info("registered provider", zap.String("provider", "elevenlabs"))

	// Register Deepgram TTS provider
	deepgramProvider, err := proxy.NewDeepgramProvider(cfg.Proxy.Deepgram.BaseURL, cfg.Proxy.Deepgram)
	if err != nil {
		return fmt.Errorf("failed to create deepgram provider: %w", err)
	}
	registry.Register(deepgramProvider)
	logger.Info("registered provider", zap.String("provider", "deepgram"))

	// Initialize routing engine
	customRuleLoader := routing.NewCustomRuleLoader(redisClient, logger)
	routingEngine := routing.NewEngine(customRuleLoader, logger)
	logger.Info("routing engine initialized")

	// Initialize fallback chain (Gap 4)
	// Uses model equivalences loaded from defaultEquivalences() + Redis cooldown tracking.
	// When a primary provider returns a retriable error, the chain selects the next
	// available equivalent model from another provider, skipping those in cooldown.
	fallbackChain := routing.NewFallbackChain(redisClient.Client(), logger)
	logger.Info("fallback chain initialized")

	// Initialize proxy handler with registry
	proxyHandler := proxy.NewHandler(registry, loggingPipeline, planLimitsChecker, metrics, activePricingTable, routingEngine, logger)
	// Attach crypto for encrypting original prompts in the request trace pipeline
	proxyHandler.SetCrypto(crypto)
	// Attach fallback chain for cross-provider failover (Gap 4)
	proxyHandler.SetFallbackChain(fallbackChain)

	// Initialize response cache (Gap 3: wire dead code path)
	// Cache is opt-in: only active when PRETO_CACHE_ENABLED=true and the workspace
	// has enabled it via Settings → Response Cache. Proxy continues normally if Redis
	// is unavailable.
	if cfg.Cache.Enabled {
		cacheTTL := 1 * time.Hour
		if cfg.Cache.DefaultTTL != "" {
			if d, err := time.ParseDuration(cfg.Cache.DefaultTTL); err == nil {
				cacheTTL = d
			}
		}
		maxEntry := cfg.Cache.MaxEntryBytes
		if maxEntry <= 0 {
			maxEntry = 1 * 1024 * 1024 // 1 MB default
		}
		responseCache := cache.NewRedisCache(
			redisClient.Client(),
			&cache.Config{
				Enabled:      true,
				TTL:          cacheTTL,
				MaxEntrySize: maxEntry,
			},
			logger,
		)
		proxyHandler.SetCache(responseCache)
		logger.Info("response cache enabled",
			zap.Duration("default_ttl", cacheTTL),
			zap.Int64("max_entry_bytes", maxEntry),
		)
	} else {
		logger.Info("response cache disabled (set PRETO_CACHE_ENABLED=true to enable)")
	}

	// Initialize PII client (Phase 3.1) — only if endpoints are configured
	if cfg.PII.ScanEndpoint != "" {
		piiMetrics := guardrails.NewMetricsAdapter(metrics)
		piiClient := guardrails.NewPIIClient(
			cfg.PII.ScanEndpoint,
			cfg.PII.DocumentEndpoint,
			cfg.PII.Timeout,
			cfg.PII.FailureThreshold,
			cfg.PII.WindowDuration,
			cfg.PII.OpenDuration,
			logger,
			piiMetrics,
		)
		proxyHandler.SetPIIClient(piiClient)
		logger.Info("PII client initialized",
			zap.String("scan_url", cfg.PII.ScanEndpoint),
			zap.String("document_url", cfg.PII.DocumentEndpoint),
		)
	} else {
		logger.Info("PII client not configured (PII_SCAN_ENDPOINT not set)")
	}

	// Initialize content safety client (Gap 5) — only if endpoint is configured
	if cfg.ContentSafety.ScanEndpoint != "" {
		timeout := cfg.ContentSafety.Timeout
		if timeout == 0 {
			timeout = 3 * time.Second
		}
		threshold := cfg.ContentSafety.FailureThreshold
		if threshold == 0 {
			threshold = 10
		}
		window := cfg.ContentSafety.WindowDuration
		if window == 0 {
			window = 60 * time.Second
		}
		openDur := cfg.ContentSafety.OpenDuration
		if openDur == 0 {
			openDur = 5 * time.Minute
		}
		contentClient := guardrails.NewContentClient(
			cfg.ContentSafety.ScanEndpoint,
			timeout,
			threshold,
			window,
			openDur,
			logger,
		)
		proxyHandler.SetContentClient(contentClient)
		logger.Info("content safety client initialized",
			zap.String("scan_url", cfg.ContentSafety.ScanEndpoint),
		)
	} else {
		logger.Info("content safety client not configured (CONTENT_SAFETY_SCAN_ENDPOINT not set)")
	}

	// Create router with all dependencies
	router := server.NewRouter(&server.RouterDeps{
		HealthHandler:  healthHandler,
		ProxyHandler:   proxyHandler,
		AuthMiddleware: authMiddleware,
		RateLimiter:    rateLimiter,
		Logger:         logger,
	})

	// Create main server
	srv := server.New(fmt.Sprintf(":%d", cfg.Server.Port), router, logger)

	// Create metrics server (Gap #12: dedicated port 9090)
	metricsSrv := server.NewMetricsServer(cfg.Server.MetricsPort, logger)

	// Start servers in goroutines
	errChan := make(chan error, 2)

	go func() {
		if err := srv.Start(); err != nil {
			errChan <- fmt.Errorf("main server: %w", err)
		}
	}()

	go func() {
		if err := metricsSrv.Start(); err != nil {
			errChan <- fmt.Errorf("metrics server: %w", err)
		}
	}()

	// Wait for interrupt signal
	sigChan := make(chan os.Signal, 1)
	signal.Notify(sigChan, os.Interrupt, syscall.SIGTERM)

	select {
	case err := <-errChan:
		return err
	case sig := <-sigChan:
		logger.Info("received signal", zap.String("signal", sig.String()))
	}

	// Graceful shutdown (Gap #13: 30s timeout)
	shutdownCtx, cancel := context.WithTimeout(context.Background(), cfg.Server.ShutdownTimeout)
	defer cancel()

	logger.Info("starting graceful shutdown", zap.Duration("timeout", cfg.Server.ShutdownTimeout))

	// Stop accepting new requests
	if err := srv.Shutdown(shutdownCtx); err != nil {
		logger.Error("main server shutdown failed", zap.Error(err))
	}

	// Stop metrics server
	if err := metricsSrv.Shutdown(shutdownCtx); err != nil {
		logger.Error("metrics server shutdown failed", zap.Error(err))
	}

	// Drain logging pipeline and flush to ClickHouse (Gap #13)
	if err := loggingPipeline.Stop(shutdownCtx); err != nil {
		logger.Error("pipeline shutdown failed", zap.Error(err))
	}

	// Stop pricing registry background refresh
	registryLoader.Stop()

	logger.Info("shutdown complete")
	return nil
}

func initLogger(level string) (*zap.Logger, error) {
	var zapLevel zapcore.Level
	if err := zapLevel.UnmarshalText([]byte(level)); err != nil {
		return nil, err
	}

	config := zap.NewProductionConfig()
	config.Level = zap.NewAtomicLevelAt(zapLevel)
	config.EncoderConfig.TimeKey = "timestamp"
	config.EncoderConfig.EncodeTime = zapcore.ISO8601TimeEncoder

	return config.Build()
}
