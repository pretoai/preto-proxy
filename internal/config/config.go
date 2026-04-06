package config

import (
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/spf13/viper"
)

// Config holds all application configuration
type Config struct {
	Server         ServerConfig         `mapstructure:"server"`
	Postgres       PostgresConfig       `mapstructure:"postgres"`
	ClickHouse     ClickHouseConfig     `mapstructure:"clickhouse"`
	Redis          RedisConfig          `mapstructure:"redis"`
	Proxy          ProxyConfig          `mapstructure:"proxy"`
	RateLimit      RateLimitConfig      `mapstructure:"rate_limit"`
	Logging        LoggingConfig        `mapstructure:"logging"`
	CircuitBreaker CircuitBreakerConfig `mapstructure:"circuit_breaker"`
	Encryption     EncryptionConfig     `mapstructure:"encryption"`
	Pricing        PricingConfig        `mapstructure:"pricing"`
	PII            PIIConfig            `mapstructure:"pii"`
	Cache          CacheConfig          `mapstructure:"cache"`
	ContentSafety  ContentSafetyConfig  `mapstructure:"content_safety"`
}

// CacheConfig controls the optional response cache backed by Redis.
// The cache is disabled by default; individual workspaces can opt-in via
// Settings → Response Cache once PRETO_CACHE_ENABLED=true is set on the proxy.
type CacheConfig struct {
	// Enabled controls whether the response cache is active at the proxy level.
	Enabled bool `mapstructure:"enabled"`

	// DefaultTTL is the default time-to-live for cached entries.
	// Uses Go duration format: "1h", "30m", etc. Default: "1h".
	DefaultTTL string `mapstructure:"default_ttl"`

	// MaxEntryBytes is the maximum serialised response size stored in Redis.
	// Responses larger than this are forwarded normally without caching.
	// Default: 1048576 (1 MB).
	MaxEntryBytes int64 `mapstructure:"max_entry_bytes"`
}

// ContentSafetyConfig controls how the proxy calls the internal guardrails scan endpoint.
type ContentSafetyConfig struct {
	// ScanEndpoint is the URL for the content safety scan.
	// Example: "http://preto-api-internal/internal/guardrails/scan"
	ScanEndpoint string `mapstructure:"scan_endpoint"`

	// Timeout is the per-request timeout (default: 3s — faster than PII since it's synchronous)
	Timeout time.Duration `mapstructure:"timeout"`

	// Circuit breaker settings (same defaults as PIIConfig)
	FailureThreshold int           `mapstructure:"failure_threshold"` // Default: 10
	WindowDuration   time.Duration `mapstructure:"window_duration"`   // Default: 60s
	OpenDuration     time.Duration `mapstructure:"open_duration"`     // Default: 5m
}

// PIIConfig controls how the proxy calls preto-api PII masking endpoints.
type PIIConfig struct {
	// ScanEndpoint is the URL for text PII scan-and-mask.
	// Example: "http://preto-api-internal/internal/pii/scan-and-mask"
	ScanEndpoint string `mapstructure:"scan_endpoint"`

	// DocumentEndpoint is the URL for document image extract-and-mask.
	DocumentEndpoint string `mapstructure:"document_endpoint"`

	// HealthEndpoint is the URL for PII service health check.
	HealthEndpoint string `mapstructure:"health_endpoint"`

	// Timeout is the per-request timeout when calling PII endpoints (BR-PII-18).
	// Default: 5s
	Timeout time.Duration `mapstructure:"timeout"`

	// Circuit breaker: trip after FailureThreshold failures within WindowDuration.
	// Once open, stay open for OpenDuration before allowing a probe.
	FailureThreshold int           `mapstructure:"failure_threshold"`  // Default: 10
	WindowDuration   time.Duration `mapstructure:"window_duration"`    // Default: 60s
	OpenDuration     time.Duration `mapstructure:"open_duration"`      // Default: 5m
}

// PricingConfig controls how the proxy fetches the dynamic pricing registry.
type PricingConfig struct {
	// RegistryEndpoint is the URL of the internal pricing registry served by preto-api.
	// Example: "http://preto-api-internal/internal/pricing-registry"
	RegistryEndpoint string `mapstructure:"registry_endpoint"`

	// RefreshInterval controls how often the background goroutine re-fetches.
	// Default: 5m
	RefreshInterval time.Duration `mapstructure:"refresh_interval"`

	// HTTPTimeout is the per-request HTTP timeout for registry fetches.
	// Default: 10s
	HTTPTimeout time.Duration `mapstructure:"http_timeout"`

	// FallbackToYAML keeps the legacy YAML table loaded alongside the registry.
	// Set to true during Phase C (shadow mode). Set to false for Phase D cutover.
	FallbackToYAML bool `mapstructure:"fallback_to_yaml"`
}

type ServerConfig struct {
	Port            int           `mapstructure:"port"`
	MetricsPort     int           `mapstructure:"metrics_port"`
	Env             string        `mapstructure:"env"`
	LogLevel        string        `mapstructure:"log_level"`
	ShutdownTimeout time.Duration `mapstructure:"shutdown_timeout"`
	SentryDSN       string        `mapstructure:"sentry_dsn"`
}

type PostgresConfig struct {
	URL         string        `mapstructure:"url"`
	Host        string        `mapstructure:"host"`
	Port        int           `mapstructure:"port"`
	User        string        `mapstructure:"user"`
	Password    string        `mapstructure:"password"`
	Database    string        `mapstructure:"database"`
	SSLMode     string        `mapstructure:"ssl_mode"`
	MaxConns    int32         `mapstructure:"max_conns"`
	MinConns    int32         `mapstructure:"min_conns"`
	ConnTimeout time.Duration `mapstructure:"conn_timeout"`
}

type ClickHouseConfig struct {
	Host         string        `mapstructure:"host"`
	Port         int           `mapstructure:"port"`
	User         string        `mapstructure:"user"`
	Password     string        `mapstructure:"password"`
	Database     string        `mapstructure:"database"`
	MaxConns     int           `mapstructure:"max_conns"`
	MaxIdleConns int           `mapstructure:"max_idle_conns"`
	DialTimeout  time.Duration `mapstructure:"dial_timeout"`
	ReadTimeout  time.Duration `mapstructure:"read_timeout"`
}

type RedisConfig struct {
	URL          string        `mapstructure:"url"`
	Host         string        `mapstructure:"host"`
	Port         int           `mapstructure:"port"`
	Password     string        `mapstructure:"password"`
	DB           int           `mapstructure:"db"`
	MaxRetries   int           `mapstructure:"max_retries"`
	PoolSize     int           `mapstructure:"pool_size"`
	MinIdleConns int           `mapstructure:"min_idle_conns"`
	PoolTimeout  time.Duration `mapstructure:"pool_timeout"`
}

type ProxyConfig struct {
	OpenAI       OpenAIConfig     `mapstructure:"openai"`
	Anthropic    AnthropicConfig  `mapstructure:"anthropic"`
	Nvidia       NvidiaConfig     `mapstructure:"nvidia"`
	ElevenLabs   ElevenLabsConfig `mapstructure:"elevenlabs"`
	Deepgram     DeepgramConfig   `mapstructure:"deepgram"`
	Gemini       GeminiConfig     `mapstructure:"gemini"`
	GeminiOpenAI GeminiConfig     `mapstructure:"gemini_openai"`
}

// GeminiConfig holds configuration for Google Gemini providers.
// Used for both the native API (/v1/gemini/*) and the OpenAI-compatible
// endpoint (/v1/gemini-openai/*).
type GeminiConfig struct {
	BaseURL         string        `mapstructure:"base_url"`
	Timeout         TimeoutConfig `mapstructure:"timeout"`
	MaxIdleConns    int           `mapstructure:"max_idle_conns"`
	MaxConnsPerHost int           `mapstructure:"max_conns_per_host"`
	IdleConnTimeout time.Duration `mapstructure:"idle_conn_timeout"`
}

// NvidiaConfig holds configuration for the NVIDIA NIM provider.
// NVIDIA uses the same OpenAI-compatible HTTP semantics, so the fields mirror OpenAIConfig.
type NvidiaConfig struct {
	BaseURL         string        `mapstructure:"base_url"`
	Timeout         TimeoutConfig `mapstructure:"timeout"`
	MaxIdleConns    int           `mapstructure:"max_idle_conns"`
	MaxConnsPerHost int           `mapstructure:"max_conns_per_host"`
	IdleConnTimeout time.Duration `mapstructure:"idle_conn_timeout"`
}

type OpenAIConfig struct {
	BaseURL         string        `mapstructure:"base_url"`
	Timeout         TimeoutConfig `mapstructure:"timeout"`
	MaxIdleConns    int           `mapstructure:"max_idle_conns"`
	MaxConnsPerHost int           `mapstructure:"max_conns_per_host"`
	IdleConnTimeout time.Duration `mapstructure:"idle_conn_timeout"`
}

type AnthropicConfig struct {
	BaseURL           string        `mapstructure:"base_url"`
	DefaultAPIVersion string        `mapstructure:"default_api_version"`
	Timeout           TimeoutConfig `mapstructure:"timeout"`
	MaxIdleConns      int           `mapstructure:"max_idle_conns"`
	MaxConnsPerHost   int           `mapstructure:"max_conns_per_host"`
	IdleConnTimeout   time.Duration `mapstructure:"idle_conn_timeout"`
}

// ElevenLabsConfig holds configuration for the ElevenLabs TTS provider
type ElevenLabsConfig struct {
	BaseURL         string        `mapstructure:"base_url"`
	Timeout         TimeoutConfig `mapstructure:"timeout"`
	MaxIdleConns    int           `mapstructure:"max_idle_conns"`
	MaxConnsPerHost int           `mapstructure:"max_conns_per_host"`
	IdleConnTimeout time.Duration `mapstructure:"idle_conn_timeout"`
}

// DeepgramConfig holds configuration for the Deepgram TTS provider
type DeepgramConfig struct {
	BaseURL         string        `mapstructure:"base_url"`
	Timeout         TimeoutConfig `mapstructure:"timeout"`
	MaxIdleConns    int           `mapstructure:"max_idle_conns"`
	MaxConnsPerHost int           `mapstructure:"max_conns_per_host"`
	IdleConnTimeout time.Duration `mapstructure:"idle_conn_timeout"`
}

type TimeoutConfig struct {
	Connect time.Duration `mapstructure:"connect"`
	Read    time.Duration `mapstructure:"read"`
	Stream  time.Duration `mapstructure:"stream"`
	Body    time.Duration `mapstructure:"body"`
}

type RateLimitConfig struct {
	RequestsPerSecond int `mapstructure:"requests_per_second"`
	RequestsPerMinute int `mapstructure:"requests_per_minute"`
	Burst             int `mapstructure:"burst"`
}

type LoggingConfig struct {
	ChannelSize  int           `mapstructure:"channel_size"`
	BatchSize    int           `mapstructure:"batch_size"`
	BatchTimeout time.Duration `mapstructure:"batch_timeout"`
	WorkerCount  int           `mapstructure:"worker_count"`
}

type CircuitBreakerConfig struct {
	Timeout          time.Duration `mapstructure:"timeout"`
	MaxRequests      uint32        `mapstructure:"max_requests"`
	Interval         time.Duration `mapstructure:"interval"`
	FailureThreshold uint32        `mapstructure:"failure_threshold"`
}

type EncryptionConfig struct {
	Key string `mapstructure:"key"`
}

// Load reads configuration from YAML file and environment variables
func Load(configPath string) (*Config, error) {
	v := viper.New()

	// Set config file
	if configPath != "" {
		v.SetConfigFile(configPath)
	} else {
		v.SetConfigName("config")
		v.SetConfigType("yaml")
		v.AddConfigPath("./configs")
		v.AddConfigPath("../configs")
		v.AddConfigPath(".")
	}

	// Read config file
	if err := v.ReadInConfig(); err != nil {
		return nil, fmt.Errorf("failed to read config file: %w", err)
	}

	// PII config defaults
	v.SetDefault("pii.timeout", 5*time.Second)
	v.SetDefault("pii.failure_threshold", 10)
	v.SetDefault("pii.window_duration", 60*time.Second)
	v.SetDefault("pii.open_duration", 5*time.Minute)

	// Environment variable overrides
	v.AutomaticEnv()
	v.SetEnvPrefix("PRETO")

	// Map environment variables to config keys
	bindEnvVars(v)

	var config Config
	if err := v.Unmarshal(&config); err != nil {
		return nil, fmt.Errorf("failed to unmarshal config: %w", err)
	}

	// Parse DATABASE_URL if individual host not set
	if config.Postgres.URL != "" && config.Postgres.Host == "localhost" {
		if err := parsePostgresURL(config.Postgres.URL, &config.Postgres); err != nil {
			return nil, fmt.Errorf("failed to parse DATABASE_URL: %w", err)
		}
	}

	// Parse REDIS_URL if individual host not set
	if config.Redis.URL != "" && config.Redis.Host == "localhost" {
		if err := parseRedisURL(config.Redis.URL, &config.Redis); err != nil {
			return nil, fmt.Errorf("failed to parse REDIS_URL: %w", err)
		}
	}

	// Validate config
	if err := validate(&config); err != nil {
		return nil, fmt.Errorf("config validation failed: %w", err)
	}

	return &config, nil
}

func bindEnvVars(v *viper.Viper) {
	// Server
	v.BindEnv("server.port", "PORT")
	v.BindEnv("server.metrics_port", "METRICS_PORT")
	v.BindEnv("server.env", "ENV")
	v.BindEnv("server.log_level", "LOG_LEVEL")
	v.BindEnv("server.shutdown_timeout", "SHUTDOWN_TIMEOUT")
	v.BindEnv("server.sentry_dsn", "SENTRY_DSN")

	// Postgres
	v.BindEnv("postgres.host", "POSTGRES_HOST")
	v.BindEnv("postgres.port", "POSTGRES_PORT")
	v.BindEnv("postgres.user", "POSTGRES_USER")
	v.BindEnv("postgres.password", "POSTGRES_PASSWORD")
	v.BindEnv("postgres.database", "POSTGRES_DB")
	v.BindEnv("postgres.ssl_mode", "POSTGRES_SSL_MODE")
	v.BindEnv("postgres.max_conns", "POSTGRES_MAX_CONNS")
	v.BindEnv("postgres.min_conns", "POSTGRES_MIN_CONNS")

	// ClickHouse
	v.BindEnv("clickhouse.host", "CLICKHOUSE_HOST")
	v.BindEnv("clickhouse.port", "CLICKHOUSE_PORT")
	v.BindEnv("clickhouse.user", "CLICKHOUSE_USER")
	v.BindEnv("clickhouse.password", "CLICKHOUSE_PASSWORD")
	v.BindEnv("clickhouse.database", "CLICKHOUSE_DB")
	v.BindEnv("clickhouse.max_conns", "CLICKHOUSE_MAX_CONNS")
	v.BindEnv("clickhouse.max_idle_conns", "CLICKHOUSE_MAX_IDLE_CONNS")

	// Redis
	v.BindEnv("redis.host", "REDIS_HOST")
	v.BindEnv("redis.port", "REDIS_PORT")
	v.BindEnv("redis.password", "REDIS_PASSWORD")
	v.BindEnv("redis.db", "REDIS_DB")
	v.BindEnv("redis.max_retries", "REDIS_MAX_RETRIES")
	v.BindEnv("redis.pool_size", "REDIS_POOL_SIZE")

	// Proxy - OpenAI
	v.BindEnv("proxy.openai.base_url", "OPENAI_BASE_URL")
	v.BindEnv("proxy.openai.timeout.connect", "OPENAI_TIMEOUT_CONNECT")
	v.BindEnv("proxy.openai.timeout.read", "OPENAI_TIMEOUT_READ")
	v.BindEnv("proxy.openai.timeout.stream", "OPENAI_TIMEOUT_STREAM")
	v.BindEnv("proxy.openai.timeout.body", "OPENAI_TIMEOUT_BODY")
	v.BindEnv("proxy.openai.max_idle_conns", "OPENAI_MAX_IDLE_CONNS")
	v.BindEnv("proxy.openai.max_conns_per_host", "OPENAI_MAX_CONNS_PER_HOST")

	// Proxy - NVIDIA NIM
	v.BindEnv("proxy.nvidia.base_url", "NVIDIA_BASE_URL")
	v.BindEnv("proxy.nvidia.timeout.connect", "NVIDIA_TIMEOUT_CONNECT")
	v.BindEnv("proxy.nvidia.timeout.read", "NVIDIA_TIMEOUT_READ")
	v.BindEnv("proxy.nvidia.timeout.stream", "NVIDIA_TIMEOUT_STREAM")
	v.BindEnv("proxy.nvidia.timeout.body", "NVIDIA_TIMEOUT_BODY")
	v.BindEnv("proxy.nvidia.max_idle_conns", "NVIDIA_MAX_IDLE_CONNS")
	v.BindEnv("proxy.nvidia.max_conns_per_host", "NVIDIA_MAX_CONNS_PER_HOST")

	// Proxy - Anthropic
	v.BindEnv("proxy.anthropic.base_url", "ANTHROPIC_BASE_URL")
	v.BindEnv("proxy.anthropic.default_api_version", "ANTHROPIC_DEFAULT_API_VERSION")
	v.BindEnv("proxy.anthropic.timeout.connect", "ANTHROPIC_TIMEOUT_CONNECT")
	v.BindEnv("proxy.anthropic.timeout.read", "ANTHROPIC_TIMEOUT_READ")
	v.BindEnv("proxy.anthropic.timeout.stream", "ANTHROPIC_TIMEOUT_STREAM")
	v.BindEnv("proxy.anthropic.timeout.body", "ANTHROPIC_TIMEOUT_BODY")
	v.BindEnv("proxy.anthropic.max_idle_conns", "ANTHROPIC_MAX_IDLE_CONNS")
	v.BindEnv("proxy.anthropic.max_conns_per_host", "ANTHROPIC_MAX_CONNS_PER_HOST")

	// Proxy - ElevenLabs
	v.BindEnv("proxy.elevenlabs.base_url", "ELEVENLABS_BASE_URL")
	v.BindEnv("proxy.elevenlabs.timeout.read", "ELEVENLABS_TIMEOUT_READ")
	v.BindEnv("proxy.elevenlabs.max_idle_conns", "ELEVENLABS_MAX_IDLE_CONNS")
	v.BindEnv("proxy.elevenlabs.max_conns_per_host", "ELEVENLABS_MAX_CONNS_PER_HOST")

	// Proxy - Deepgram
	v.BindEnv("proxy.deepgram.base_url", "DEEPGRAM_BASE_URL")
	v.BindEnv("proxy.deepgram.timeout.read", "DEEPGRAM_TIMEOUT_READ")
	v.BindEnv("proxy.deepgram.max_idle_conns", "DEEPGRAM_MAX_IDLE_CONNS")
	v.BindEnv("proxy.deepgram.max_conns_per_host", "DEEPGRAM_MAX_CONNS_PER_HOST")

	// Rate Limit
	v.BindEnv("rate_limit.requests_per_second", "RATE_LIMIT_REQUESTS_PER_SECOND")
	v.BindEnv("rate_limit.requests_per_minute", "RATE_LIMIT_REQUESTS_PER_MINUTE")
	v.BindEnv("rate_limit.burst", "RATE_LIMIT_BURST")

	// Logging
	v.BindEnv("logging.channel_size", "LOG_CHANNEL_SIZE")
	v.BindEnv("logging.batch_size", "LOG_BATCH_SIZE")
	v.BindEnv("logging.batch_timeout", "LOG_BATCH_TIMEOUT")
	v.BindEnv("logging.worker_count", "LOG_WORKER_COUNT")

	// Circuit Breaker
	v.BindEnv("circuit_breaker.timeout", "CIRCUIT_BREAKER_TIMEOUT")
	v.BindEnv("circuit_breaker.max_requests", "CIRCUIT_BREAKER_MAX_REQUESTS")
	v.BindEnv("circuit_breaker.interval", "CIRCUIT_BREAKER_INTERVAL")

	// PII masking endpoints
	v.BindEnv("pii.scan_endpoint", "PII_SCAN_ENDPOINT")
	v.BindEnv("pii.document_endpoint", "PII_DOCUMENT_ENDPOINT")
	v.BindEnv("pii.health_endpoint", "PII_HEALTH_ENDPOINT")
	v.BindEnv("pii.timeout", "PII_TIMEOUT")
	v.BindEnv("pii.failure_threshold", "PII_FAILURE_THRESHOLD")
	v.BindEnv("pii.window_duration", "PII_WINDOW_DURATION")
	v.BindEnv("pii.open_duration", "PII_OPEN_DURATION")

	// Pricing registry
	v.BindEnv("pricing.registry_endpoint", "PRICING_REGISTRY_ENDPOINT")
	v.BindEnv("pricing.refresh_interval", "PRICING_REFRESH_INTERVAL")
	v.BindEnv("pricing.http_timeout", "PRICING_HTTP_TIMEOUT")
	v.BindEnv("pricing.fallback_to_yaml", "PRICING_FALLBACK_TO_YAML")

	// Full connection URLs (shared with Python API)
	v.BindEnv("postgres.url", "DATABASE_URL")
	v.BindEnv("redis.url", "REDIS_URL")

	// Encryption
	v.BindEnv("encryption.key", "AES_ENCRYPTION_KEY")
}

// parsePostgresURL parses a full DATABASE_URL (including Python's postgresql+asyncpg:// format)
// into individual PostgresConfig fields.
func parsePostgresURL(dbURL string, cfg *PostgresConfig) error {
	// Normalise driver prefixes to standard postgres://
	dbURL = strings.NewReplacer(
		"postgresql+asyncpg://", "postgres://",
		"postgresql://", "postgres://",
	).Replace(dbURL)

	u, err := url.Parse(dbURL)
	if err != nil {
		return fmt.Errorf("invalid DATABASE_URL: %w", err)
	}

	cfg.Host = u.Hostname()
	if port := u.Port(); port != "" {
		p, err := strconv.Atoi(port)
		if err != nil {
			return fmt.Errorf("invalid port in DATABASE_URL: %w", err)
		}
		cfg.Port = p
	}
	if u.User != nil {
		cfg.User = u.User.Username()
		cfg.Password, _ = u.User.Password()
	}
	cfg.Database = strings.TrimPrefix(u.Path, "/")
	return nil
}

// parseRedisURL parses a REDIS_URL (e.g. redis://:password@host:6379/0) into RedisConfig fields.
func parseRedisURL(redisURL string, cfg *RedisConfig) error {
	u, err := url.Parse(redisURL)
	if err != nil {
		return fmt.Errorf("invalid REDIS_URL: %w", err)
	}

	cfg.Host = u.Hostname()
	if port := u.Port(); port != "" {
		p, err := strconv.Atoi(port)
		if err != nil {
			return fmt.Errorf("invalid port in REDIS_URL: %w", err)
		}
		cfg.Port = p
	}
	if u.User != nil {
		cfg.Password, _ = u.User.Password()
	}
	if db := strings.TrimPrefix(u.Path, "/"); db != "" {
		d, err := strconv.Atoi(db)
		if err == nil {
			cfg.DB = d
		}
	}
	return nil
}

func validate(cfg *Config) error {
	if cfg.Server.Port <= 0 || cfg.Server.Port > 65535 {
		return fmt.Errorf("invalid server port: %d", cfg.Server.Port)
	}

	if cfg.Server.MetricsPort <= 0 || cfg.Server.MetricsPort > 65535 {
		return fmt.Errorf("invalid metrics port: %d", cfg.Server.MetricsPort)
	}

	if cfg.Postgres.Host == "" {
		return fmt.Errorf("postgres host is required")
	}

	if cfg.ClickHouse.Host == "" {
		return fmt.Errorf("clickhouse host is required")
	}

	if cfg.Redis.Host == "" {
		return fmt.Errorf("redis host is required")
	}

	if len(cfg.Encryption.Key) != 32 {
		return fmt.Errorf("encryption key must be exactly 32 characters")
	}

	// Validate Anthropic API version is set
	if cfg.Proxy.Anthropic.DefaultAPIVersion == "" {
		return fmt.Errorf("anthropic default_api_version is required")
	}

	return nil
}
