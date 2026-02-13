# Preto Proxy — Technical Blueprint (Go)

**Product:** Preto.ai
**Repository:** `preto-proxy`
**Language:** Go 1.22+
**Last Updated:** February 13, 2026
**Companion Doc:** `preto-proxy-requirements.md`

---

## Table of Contents

1. [Why Go](#1-why-go)
2. [Project Structure](#2-project-structure)
3. [Dependency Stack](#3-dependency-stack)
4. [Package-by-Package Breakdown](#4-package-by-package-breakdown)
5. [Configuration Management](#5-configuration-management)
6. [Request Lifecycle](#6-request-lifecycle)
7. [Streaming (SSE) Architecture](#7-streaming-sse-architecture)
8. [Async Logging Pipeline](#8-async-logging-pipeline)
9. [Authentication Flow](#9-authentication-flow)
10. [Cost Calculation Engine](#10-cost-calculation-engine)
11. [Rate Limiting](#11-rate-limiting)
12. [Error Handling Strategy](#12-error-handling-strategy)
13. [Testing Strategy](#13-testing-strategy)
14. [Build & CI/CD](#14-build--cicd)
15. [Deployment](#15-deployment)
16. [Observability & Monitoring](#16-observability--monitoring)
17. [Performance Benchmarks](#17-performance-benchmarks)
18. [Development Workflow](#18-development-workflow)
19. [Migration Path — Adding Providers](#19-migration-path--adding-providers)

---

## 1. Why Go

| Factor | Go Advantage |
|---|---|
| **Domain precedent** | SigNoz, Traefik, Envoy proxy, Caddy — all Go. Proxy services are Go's sweet spot. |
| **Concurrency model** | Goroutines + channels are purpose-built for proxy workloads (thousands of concurrent connections with minimal overhead). |
| **Memory footprint** | ~10-20MB baseline vs ~50-100MB for Python/FastAPI. Critical for proxy that must be lightweight. |
| **Latency** | No GC pauses that matter at p99. Go's GC is sub-millisecond. You need <100ms p99 added latency — Go makes this trivial. |
| **Single binary** | Compiles to a single static binary. No runtime deps. Docker image can be ~10MB (scratch/distroless). |
| **Standard library** | `net/http`, `net/http/httputil` have production-grade reverse proxy built in. You're not building from scratch. |
| **Ecosystem** | ClickHouse Go driver, Redis Go client, crypto libraries — all mature and battle-tested. |
| **Hiring & community** | Large Go community in the observability/infrastructure space. Contributors will feel at home. |

**What Go is NOT great for (and why it doesn't matter here):**
- Complex business logic / ORM-heavy apps → That's `preto-api` (Python/FastAPI is right there).
- Rapid prototyping → The proxy is well-specified, not exploratory. Go's verbosity is fine.

---

## 2. Project Structure

```
preto-proxy/
├── cmd/
│   └── proxy/
│       └── main.go                    # Entry point — wires everything, starts server
│
├── internal/
│   ├── config/
│   │   ├── config.go                  # Config struct + loader
│   │   └── config_test.go
│   │
│   ├── server/
│   │   ├── server.go                  # HTTP server setup, graceful shutdown
│   │   ├── router.go                  # Route registration
│   │   └── server_test.go
│   │
│   ├── middleware/
│   │   ├── auth.go                    # X-Preto-Key validation, workspace resolution
│   │   ├── ratelimit.go               # Per-workspace rate limiting
│   │   ├── requestid.go               # Generate + inject X-Preto-Request-Id
│   │   ├── recover.go                 # Panic recovery middleware
│   │   ├── cors.go                    # CORS headers (minimal, mostly for health endpoint)
│   │   ├── logging.go                 # Structured access logging
│   │   └── middleware_test.go
│   │
│   ├── proxy/
│   │   ├── handler.go                 # Core proxy handler (non-streaming)
│   │   ├── stream.go                  # SSE streaming handler
│   │   ├── transport.go               # Custom http.Transport with connection pooling
│   │   ├── rewriter.go                # URL rewriting (preto path → OpenAI path)
│   │   ├── headers.go                 # Header sanitization (strip X-Preto-Key, inject auth)
│   │   └── proxy_test.go
│   │
│   ├── auth/
│   │   ├── keystore.go                # Preto API key lookup + caching
│   │   ├── provider_keys.go           # Stored OpenAI key decryption + injection
│   │   ├── crypto.go                  # AES-256 encrypt/decrypt helpers
│   │   └── auth_test.go
│   │
│   ├── logging/
│   │   ├── pipeline.go                # Async logging pipeline (channel-based)
│   │   ├── batcher.go                 # Batch writer — collects logs, flushes in batches
│   │   ├── extractor.go               # Extract metadata from request/response
│   │   ├── hasher.go                  # SHA-256 prompt hashing + normalization
│   │   ├── cost.go                    # Cost calculation engine
│   │   └── logging_test.go
│   │
│   ├── pricing/
│   │   ├── table.go                   # In-memory pricing table with hot-reload
│   │   ├── loader.go                  # Load pricing from config/DB
│   │   └── pricing_test.go
│   │
│   ├── planlimits/
│   │   ├── checker.go                 # Check workspace request count vs plan limits
│   │   ├── counter.go                 # Redis-backed atomic counter
│   │   └── planlimits_test.go
│   │
│   ├── health/
│   │   ├── handler.go                 # /health and /ready endpoints
│   │   └── health_test.go
│   │
│   └── models/
│       ├── request_log.go             # RequestLog struct (maps to ClickHouse row)
│       ├── workspace.go               # Workspace context (resolved from key)
│       └── errors.go                  # Typed error definitions
│
├── pkg/
│   ├── clickhouse/
│   │   ├── client.go                  # ClickHouse connection pool + write methods
│   │   └── client_test.go
│   │
│   ├── redis/
│   │   ├── client.go                  # Redis connection + helpers
│   │   └── client_test.go
│   │
│   ├── postgres/
│   │   ├── client.go                  # PostgreSQL connection (read-only, for key lookups)
│   │   └── client_test.go
│   │
│   └── httputil/
│       ├── response.go                # JSON error response helpers
│       └── response_test.go
│
├── migrations/
│   ├── clickhouse/
│   │   ├── 001_create_llm_requests.sql
│   │   └── 002_create_metrics_hourly.sql
│   └── postgres/
│       ├── 001_create_preto_api_keys.sql
│       └── 002_create_stored_provider_keys.sql
│
├── configs/
│   ├── config.yaml                    # Default config
│   ├── config.dev.yaml                # Dev overrides
│   ├── config.staging.yaml
│   ├── config.prod.yaml
│   └── pricing.yaml                   # Model pricing table
│
├── deployments/
│   ├── docker/
│   │   ├── Dockerfile                 # Multi-stage build
│   │   └── Dockerfile.dev             # Dev image with hot-reload
│   ├── docker-compose.yaml            # Full local stack (proxy + CH + PG + Redis)
│   ├── docker-compose.dev.yaml        # Dev overrides (volumes, ports)
│   └── kubernetes/
│       ├── deployment.yaml
│       ├── service.yaml
│       ├── hpa.yaml                   # Horizontal Pod Autoscaler
│       ├── configmap.yaml
│       ├── secret.yaml
│       └── ingress.yaml
│
├── scripts/
│   ├── setup.sh                       # First-time dev setup
│   ├── migrate.sh                     # Run DB migrations
│   ├── seed.sh                        # Seed test data
│   ├── bench.sh                       # Run benchmarks
│   └── release.sh                     # Build + tag release
│
├── tests/
│   ├── integration/
│   │   ├── proxy_test.go              # Full proxy integration tests (real HTTP)
│   │   ├── streaming_test.go          # SSE streaming tests
│   │   ├── auth_test.go               # Auth flow integration
│   │   └── logging_test.go            # End-to-end logging pipeline
│   └── load/
│       ├── k6/
│       │   ├── proxy_load.js          # k6 load test script
│       │   └── streaming_load.js
│       └── results/
│           └── .gitkeep
│
├── .github/
│   └── workflows/
│       ├── ci.yaml                    # Lint + test + build on every PR
│       ├── release.yaml               # Build + push Docker image on tag
│       └── benchmark.yaml             # Nightly perf benchmarks
│
├── go.mod
├── go.sum
├── Makefile                           # Build, test, lint, run commands
├── .golangci.yml                      # Linter configuration
├── .env.example                       # Environment variable template
├── README.md
├── CONTRIBUTING.md
├── LICENSE                            # Apache 2.0
└── CHANGELOG.md
```

### 2.1 Structure Rationale

| Directory | Convention | Why |
|---|---|---|
| `cmd/proxy/` | Go standard — one binary per `cmd/` subdir | Allows adding `cmd/migrate/` or `cmd/seed/` later |
| `internal/` | Go's built-in encapsulation — cannot be imported by external packages | Proxy internals should never be imported by `preto-api` |
| `pkg/` | Shared, importable packages (database clients) | `preto-api` could import `pkg/clickhouse` if both are in a monorepo later |
| `migrations/` | SQL files, not Go-embedded | Allows running via CLI tool (`goose`, `migrate`) independently |
| `configs/` | YAML per environment | Twelve-Factor app: config varies by deploy target |
| `deployments/` | Docker + K8s manifests co-located | Everything to deploy lives together |
| `tests/integration/` | Separate from unit tests | Integration tests need Docker (ClickHouse, Redis, etc.) — different CI stage |

---

## 3. Dependency Stack

### 3.1 Core Dependencies

| Dependency | Purpose | Why This One |
|---|---|---|
| **Go standard library** (`net/http`, `net/http/httputil`) | HTTP server + reverse proxy foundation | Built-in, zero dependencies. `httputil.ReverseProxy` is production-grade. |
| **chi** (`github.com/go-chi/chi/v5`) | HTTP router + middleware chaining | Lightweight, idiomatic Go, stdlib-compatible. Not gin — chi is cleaner for proxy use. |
| **clickhouse-go** (`github.com/ClickHouse/clickhouse-go/v2`) | ClickHouse native protocol client | Official driver. Native protocol is 2-3x faster than HTTP interface. |
| **pgx** (`github.com/jackc/pgx/v5`) | PostgreSQL driver | Fastest Go PG driver. Pure Go, no CGO. Connection pooling built in. |
| **go-redis** (`github.com/redis/go-redis/v9`) | Redis client | De facto standard. Supports pipelines, Lua scripting, connection pooling. |
| **viper** (`github.com/spf13/viper`) | Configuration management | YAML + env vars + defaults. Hot-reload support. |
| **zap** (`go.uber.org/zap`) | Structured logging | Fastest structured logger in Go. Zero-allocation in hot paths. |
| **uuid** (`github.com/google/uuid`) | UUID v4 generation | Google's implementation. Fast, correct. |

### 3.2 Observability Dependencies

| Dependency | Purpose |
|---|---|
| **OpenTelemetry Go SDK** (`go.opentelemetry.io/otel`) | Metrics + tracing for self-monitoring |
| **Prometheus client** (`github.com/prometheus/client_golang`) | Expose `/metrics` endpoint for Prometheus scraping |

### 3.3 Testing Dependencies

| Dependency | Purpose |
|---|---|
| **testify** (`github.com/stretchr/testify`) | Assertions + mocking |
| **testcontainers-go** (`github.com/testcontainers/testcontainers-go`) | Spin up ClickHouse, Redis, PostgreSQL in Docker for integration tests |
| **httptest** (stdlib) | Mock HTTP servers for upstream (OpenAI) simulation |
| **golangci-lint** | Linter aggregator (run via Makefile / CI) |

### 3.4 What We Do NOT Use (and Why)

| Not Using | Why |
|---|---|
| **Gin** | Heavier than chi, unnecessary for a proxy. chi is closer to stdlib. |
| **GORM** | We only read 2 PostgreSQL tables. Raw pgx queries are simpler. |
| **gRPC** | Proxy speaks HTTP to both customer and OpenAI. No gRPC needed. |
| **Kafka/NATS** | Async logging uses in-process channels + batch ClickHouse writes. External queue is overengineering for Phase 1. |
| **Envoy/Nginx** | We ARE the proxy. Don't put a proxy in front of a proxy. TLS termination at the load balancer level. |

---

## 4. Package-by-Package Breakdown

### 4.1 `cmd/proxy/main.go`

**Responsibility:** Wire all dependencies, start the server.

**Initialization order:**
1. Load config (viper — reads YAML + env vars)
2. Initialize logger (zap)
3. Connect to PostgreSQL (pgx pool)
4. Connect to ClickHouse (clickhouse-go pool)
5. Connect to Redis (go-redis)
6. Load pricing table (from config or DB)
7. Initialize auth keystore (with Redis cache)
8. Initialize logging pipeline (start goroutine workers)
9. Build middleware chain
10. Register routes (chi router)
11. Start HTTP server with graceful shutdown handler

**Graceful shutdown:**
- Listen for SIGTERM / SIGINT
- Stop accepting new connections
- Wait for in-flight requests to complete (30-second grace period)
- Flush logging pipeline (drain channel, write remaining batch)
- Close database connections
- Exit

### 4.2 `internal/proxy/handler.go`

**Responsibility:** Core proxy handler for non-streaming requests.

**Flow:**
1. Receive incoming request (already authenticated by middleware)
2. Read full request body into memory (needed for metadata extraction)
3. Rewrite URL (preto path → OpenAI path)
4. Sanitize headers (strip `X-Preto-Key`, inject `Authorization` if stored key)
5. Forward to OpenAI using connection-pooled `http.Client`
6. Read full response body
7. Extract metadata (model, tokens, cost, latency)
8. Write response to caller (byte-for-byte + `X-Preto-Request-Id` header)
9. Send log entry to async logging pipeline (non-blocking channel send)

**Key design note:** We read the full request and response bodies for metadata extraction. This adds memory pressure proportional to request/response size. For typical LLM requests (a few KB to ~100KB), this is fine. For very large requests (images, audio), we extract what we can from headers and skip body parsing.

### 4.3 `internal/proxy/stream.go`

**Responsibility:** SSE streaming handler for `"stream": true` requests.

**Flow:**
1. Detect streaming request (check `"stream": true` in request body)
2. Forward request to OpenAI
3. Set response headers for SSE (`Content-Type: text/event-stream`, etc.)
4. Flush headers to caller immediately
5. Read SSE chunks from OpenAI one-by-one
6. For each chunk: immediately write to caller + flush
7. Accumulate token usage data from chunks
8. On stream completion (final `[DONE]` event or `usage` object): calculate final metadata
9. Send complete log entry to async pipeline

**Critical:** Use `http.Flusher` interface to flush each chunk immediately. No buffering. The caller must receive each chunk with the same latency as a direct OpenAI connection.

### 4.4 `internal/logging/pipeline.go`

**Responsibility:** Async, non-blocking logging pipeline.

**Architecture:**
```
proxy handler → [channel buffer: 10,000] → batcher goroutine → ClickHouse batch insert
                                              ↓ (if batch full or timer ticks)
                                         ClickHouse bulk write
```

**Design:**
- Buffered Go channel (capacity: 10,000 log entries)
- N batcher goroutines (default: 2) read from the channel
- Each batcher collects entries until either: batch size reached (default: 500), or flush interval elapsed (default: 5 seconds)
- On trigger: batch insert into ClickHouse
- If channel is full (backpressure): drop the log entry, increment a `logs_dropped` metric counter
- If ClickHouse write fails: retry 3x with exponential backoff (1s, 2s, 4s), then drop with error log

**Why channels, not Kafka:**
- Sub-100ms latency requirement means any external queue adds unacceptable overhead
- In-process channels are zero-allocation in the hot path
- If the proxy crashes, we lose at most the in-memory buffer (acceptable for Phase 1 — proxy requests themselves were already forwarded)
- Kafka can be added in Phase 2 if durability of logs becomes critical

### 4.5 `internal/logging/hasher.go`

**Responsibility:** Prompt hashing for duplicate detection.

**Normalization steps (before SHA-256):**
1. Extract `messages` array from request body
2. For each message: take `role` + `content` fields only (ignore `name`, `function_call`, etc.)
3. Lowercase all content
4. Trim whitespace
5. Sort messages by role (system → user → assistant) for consistency
6. Concatenate into single string: `"system:{content}|user:{content}|..."`
7. SHA-256 hash the concatenated string
8. Return hex-encoded hash

### 4.6 `internal/auth/keystore.go`

**Responsibility:** Validate `X-Preto-Key` and resolve workspace context.

**Lookup strategy:**
1. Check Redis cache first (`key:{key_hash}:valid` → cached workspace_id)
2. If cache miss: query PostgreSQL `preto_api_keys` table
3. Verify key status is `active`
4. Resolve `workspace_id` and `preto_key_id`
5. Cache result in Redis (5-minute TTL)
6. Update `last_used_at` asynchronously (don't block request)

**Why cache:** At 1,000 req/s per workspace, we cannot hit PostgreSQL on every request. Redis lookup is <1ms. PostgreSQL is 5-10ms. Cache reduces PG load by ~99%.

### 4.7 `internal/planlimits/checker.go`

**Responsibility:** Check if workspace has exceeded its monthly request limit.

**Flow:**
1. Read workspace plan from cached workspace context
2. Atomically increment Redis counter: `ws:{workspace_id}:monthly_requests:{YYYY-MM}`
3. If counter > plan limit: return `exceeded = true`
4. Proxy still forwards the request but skips logging

**Counter reset:** Redis keys have TTL of 35 days. They naturally expire. No explicit reset needed.

---

## 5. Configuration Management

### 5.1 Config File Structure (`configs/config.yaml`)

```
server:
  host: "0.0.0.0"
  port: 8080
  read_timeout: "30s"
  write_timeout: "300s"        # Long for streaming
  idle_timeout: "120s"
  shutdown_grace: "30s"

proxy:
  upstream_base_url: "https://api.openai.com"
  connect_timeout: "10s"
  read_timeout: "120s"
  stream_read_timeout: "300s"
  max_idle_conns: 200
  max_idle_conns_per_host: 100
  idle_conn_timeout: "90s"

logging:
  channel_buffer_size: 10000
  batch_size: 500
  flush_interval: "5s"
  max_retries: 3
  num_workers: 2

rate_limit:
  requests_per_second: 1000     # Per workspace
  burst: 1200

auth:
  key_cache_ttl: "5m"

clickhouse:
  host: "localhost"
  port: 9000
  database: "preto"
  username: "default"
  password: ""
  max_open_conns: 10
  max_idle_conns: 5

postgres:
  dsn: "postgres://preto:password@localhost:5432/preto?sslmode=disable"
  max_open_conns: 10
  max_idle_conns: 5

redis:
  addr: "localhost:6379"
  password: ""
  db: 0
  pool_size: 20

observability:
  metrics_enabled: true
  metrics_port: 9090
  tracing_enabled: false
  tracing_endpoint: ""
  log_level: "info"             # debug, info, warn, error
  log_format: "json"            # json, console
```

### 5.2 Environment Variable Overrides

Every config key is overridable via environment variables using the prefix `PRETO_` and underscore-separated path:

| Config Key | Environment Variable |
|---|---|
| `server.port` | `PRETO_SERVER_PORT` |
| `clickhouse.host` | `PRETO_CLICKHOUSE_HOST` |
| `postgres.dsn` | `PRETO_POSTGRES_DSN` |
| `redis.addr` | `PRETO_REDIS_ADDR` |

**Priority order:** Env vars > config file > defaults.

### 5.3 Pricing Table (`configs/pricing.yaml`)

```
providers:
  openai:
    models:
      gpt-4:
        input_per_1k: 0.03
        output_per_1k: 0.06
      gpt-4-turbo:
        input_per_1k: 0.01
        output_per_1k: 0.03
      gpt-4o:
        input_per_1k: 0.005
        output_per_1k: 0.015
      gpt-4o-mini:
        input_per_1k: 0.00015
        output_per_1k: 0.0006
      gpt-3.5-turbo:
        input_per_1k: 0.0005
        output_per_1k: 0.0015
      text-embedding-3-small:
        input_per_1k: 0.00002
        output_per_1k: 0
      text-embedding-3-large:
        input_per_1k: 0.00013
        output_per_1k: 0
    default_input_per_1k: 0.01    # Fallback for unknown models
    default_output_per_1k: 0.03
```

**Hot-reload:** Pricing table watched via `viper.WatchConfig()`. Changes detected → atomic swap of in-memory table. No restart needed.

---

## 6. Request Lifecycle

Complete lifecycle of a proxied request, step by step:

```
INCOMING REQUEST
    │
    ▼
[1] requestid middleware
    → Generate UUID v4
    → Store in request context
    → Add X-Preto-Request-Id to response headers
    │
    ▼
[2] recover middleware
    → Wrap handler in defer/recover
    → On panic: log stack trace, return 500
    │
    ▼
[3] logging middleware (access log)
    → Record start time
    → Defer: log method, path, status, duration
    │
    ▼
[4] ratelimit middleware
    → Extract workspace_id from context (set by auth)
    → Check Redis sliding window counter
    → If exceeded: return 429, stop here
    │
    ▼
[5] auth middleware
    → Extract X-Preto-Key from header
    → Validate format (pk_live_* or pk_test_*)
    → Lookup in Redis cache → fallback to PostgreSQL
    → If invalid/revoked: return 401, stop here
    → Store workspace context in request context
    │
    ▼
[6] proxy handler (handler.go or stream.go)
    │
    ├─ [6a] Read request body
    │   → Parse JSON to check for "stream" field
    │   → Extract "model" from body
    │
    ├─ [6b] Resolve OpenAI key
    │   → If Authorization header present: pass-through
    │   → Else: lookup stored key for workspace → decrypt → inject
    │   → If neither: return 401
    │
    ├─ [6c] Rewrite URL
    │   → /v1/openai/chat/completions → /v1/chat/completions
    │
    ├─ [6d] Sanitize headers
    │   → Strip: X-Preto-Key, X-Preto-Feature, X-Preto-User-Id, X-Preto-Environment
    │   → Keep: Authorization, Content-Type, all others
    │
    ├─ [6e] Forward to OpenAI
    │   → Use pooled http.Client
    │   → Record start time for latency
    │
    ├─ [6f] Receive response
    │   → NON-STREAMING: Read full body, extract usage.prompt_tokens, usage.completion_tokens
    │   → STREAMING: Relay chunks in real-time, accumulate token counts from final chunk
    │   → Record end time for latency
    │
    ├─ [6g] Write response to caller
    │   → Copy status code, headers, body (byte-for-byte)
    │   → Add X-Preto-Request-Id header
    │
    └─ [6h] Async log (non-blocking)
        → Build RequestLog struct with all metadata
        → Check plan limits (Redis counter)
        │   → If over limit: increment untracked counter, skip logging
        │   → If within limit: increment counter, proceed
        → Calculate cost_usd (pricing table lookup)
        → Calculate prompt_hash (SHA-256)
        → If prompt_logging_enabled: include prompt/completion content
        → Send to logging channel (non-blocking: if full, drop + metric)
        │
        ▼
[7] Logging pipeline (background goroutines)
    → Batcher collects from channel
    → On batch full or timer: ClickHouse bulk insert
    → On failure: retry 3x, then drop
```

---

## 7. Streaming (SSE) Architecture

Streaming requires special handling because we can't read the full response before forwarding.

### 7.1 Detection

Check request body for `"stream": true` (or `"stream":true` — handle both). If present, route to stream handler.

### 7.2 Chunk Relay Approach

```
OpenAI SSE stream → proxy reads chunk → immediately writes chunk to caller → flushes
```

**Important implementation details:**
- Use `http.Flusher` interface — call `Flush()` after every chunk write
- Do NOT use `httputil.ReverseProxy` for streaming — it buffers. Use raw `http.Client.Do()` with streaming response
- Set `Transfer-Encoding: chunked` on response to caller
- Read from OpenAI response body using `bufio.Scanner` with `\n\n` delimiter (SSE format)
- Each SSE chunk starts with `data: ` — forward exactly as-is

### 7.3 Token Extraction from Streams

OpenAI returns token usage in one of two ways for streaming:
1. **`stream_options.include_usage: true`** → Final chunk contains `usage` object
2. **Without usage** → Count tokens from accumulated chunks (less accurate)

**Strategy:** Always include `stream_options: {"include_usage": true}` in the forwarded request body if not already present. This is the ONE exception to "never modify the request body" — it's additive and doesn't change behavior.

### 7.4 Error During Stream

If OpenAI returns an error mid-stream:
- Forward the error chunk to the caller as-is
- Mark the log entry with `status: "error"`
- Log whatever token count was accumulated before the error

---

## 8. Async Logging Pipeline

### 8.1 Architecture Diagram

```
                     ┌─────────────────────────────┐
                     │   Proxy Handler Goroutines   │
                     │  (one per active request)     │
                     └──────────┬──────────────────┘
                                │
                         non-blocking send
                                │
                     ┌──────────▼──────────────────┐
                     │    Buffered Channel          │
                     │    (capacity: 10,000)         │
                     └──────────┬──────────────────┘
                                │
                    ┌───────────┼───────────┐
                    │           │           │
              ┌─────▼─────┐ ┌──▼──────┐ (N workers)
              │  Batcher   │ │ Batcher  │
              │  Worker 1  │ │ Worker 2 │
              └─────┬─────┘ └──┬──────┘
                    │           │
                    ▼           ▼
              ┌─────────────────────────┐
              │   ClickHouse Batch      │
              │   INSERT (500 rows)     │
              └─────────────────────────┘
```

### 8.2 Backpressure Handling

| Scenario | Behavior |
|---|---|
| Channel has space | Log entry added immediately (non-blocking) |
| Channel full (10K pending) | Log entry dropped, `logs_dropped_total` metric incremented |
| ClickHouse slow | Batcher retries, channel fills up, starts dropping |
| ClickHouse down | Circuit breaker activates after 30s, stops attempting writes, logs dropped with metric |
| ClickHouse recovers | Circuit breaker resets after successful ping, normal operation resumes |

### 8.3 Flush on Shutdown

During graceful shutdown:
1. Stop accepting new log entries (close channel)
2. Drain remaining entries from channel
3. Flush final batch to ClickHouse (with 10-second timeout)
4. If flush fails: log error (entries lost, but proxy was shutting down anyway)

---

## 9. Authentication Flow

### 9.1 Key Validation Sequence

```
Request arrives with X-Preto-Key: pk_live_abc123...
    │
    ▼
[1] Format check (regex: ^pk_(live|test)_[a-zA-Z0-9]{32}$)
    → Fail: 401 immediately (no DB lookup — prevents injection)
    │
    ▼
[2] Hash the key (SHA-256 — NOT bcrypt for lookup speed)
    → We store SHA-256 hash in Redis, bcrypt hash in PostgreSQL
    │
    ▼
[3] Redis cache lookup: GET key:{sha256_hash}:workspace
    → Hit: Deserialize workspace context, proceed
    → Miss: Continue to PostgreSQL
    │
    ▼
[4] PostgreSQL lookup: SELECT * FROM preto_api_keys WHERE key_hash = $1
    → NOT FOUND: 401
    → FOUND but status = 'revoked': 401
    → FOUND and active: proceed
    │
    ▼
[5] Cache in Redis: SET key:{sha256_hash}:workspace {json} EX 300
    │
    ▼
[6] Async: UPDATE preto_api_keys SET last_used_at = NOW() WHERE id = $1
    → Fire-and-forget (don't block request)
    │
    ▼
[7] Store workspace context in request context (Go context.WithValue)
    → workspace_id, preto_key_id, plan, prompt_logging_enabled, etc.
```

### 9.2 Key Hashing Strategy

- **Redis cache key:** SHA-256 hash of the full API key (fast, deterministic)
- **PostgreSQL storage:** bcrypt hash of the full API key (slow but secure for at-rest storage)
- **Lookup:** For PostgreSQL lookup, compute bcrypt verification against stored hash. For Redis, use SHA-256 as the cache key.

**Alternative (simpler, recommended for Phase 1):** Store a SHA-256 hash in PostgreSQL too (not bcrypt). Since API keys are 32 random characters (not user-chosen passwords), SHA-256 is sufficient. This makes lookups fast and avoids the bcrypt cost on cache misses.

---

## 10. Cost Calculation Engine

### 10.1 Lookup Logic

```
Given: provider = "openai", model = "gpt-4", input_tokens = 1045, output_tokens = 287

[1] Exact match: pricing_table["openai"]["gpt-4"]
    → Found: input_per_1k = 0.03, output_per_1k = 0.06

[2] If not found: prefix match (e.g., "gpt-4-0125-preview" → try "gpt-4")
    → Strip version suffix, retry

[3] If still not found: use provider default
    → pricing_table["openai"]["default"]

[4] If no default: use global fallback (input: 0.01, output: 0.03)
    → Log a warning: "Unknown model pricing: {model}"

[5] Calculate:
    cost = (1045 / 1000 × 0.03) + (287 / 1000 × 0.06)
    cost = 0.03135 + 0.01722
    cost = 0.04857
```

### 10.2 Model Name Normalization

OpenAI returns different model strings than what users send:
- Sent: `gpt-4` → Returned: `gpt-4-0613`
- Sent: `gpt-4-turbo` → Returned: `gpt-4-turbo-2024-04-09`

**Strategy:** Use the model from the **request body** for pricing lookup (what the user intended), but store the model from the **response body** for accuracy. If the request body model doesn't match any pricing entry, fall back to prefix matching.

---

## 11. Rate Limiting

### 11.1 Algorithm

**Sliding window counter** using Redis:

- Key: `ratelimit:{workspace_id}:{window_timestamp}`
- Window: 1-second granularity
- Limit: 1,000 requests per second per workspace (BR-16)
- Burst: Allow 1,200 in a single second (20% burst tolerance)

### 11.2 Redis Commands (per request)

```
MULTI
  INCR ratelimit:{workspace_id}:{current_second}
  EXPIRE ratelimit:{workspace_id}:{current_second} 5
EXEC
```

If counter > 1200 (burst limit): return `429 Too Many Requests`.

### 11.3 Latency Impact

Redis INCR + EXPIRE in a pipeline: ~0.5ms. Acceptable within the <100ms latency budget.

---

## 12. Error Handling Strategy

### 12.1 Error Types

Define typed errors in `internal/models/errors.go`:

| Error Type | HTTP Status | When |
|---|---|---|
| `ErrMissingKey` | 401 | No `X-Preto-Key` header |
| `ErrInvalidKeyFormat` | 401 | Key doesn't match expected pattern |
| `ErrKeyNotFound` | 401 | Key not in database |
| `ErrKeyRevoked` | 401 | Key exists but revoked |
| `ErrNoProviderKey` | 401 | No OpenAI key (pass-through or stored) |
| `ErrRateLimited` | 429 | Workspace rate limit exceeded |
| `ErrUpstreamTimeout` | 504 | OpenAI didn't respond in time |
| `ErrUpstreamUnreachable` | 502 | Couldn't connect to OpenAI |
| `ErrInternal` | 500 | Unexpected internal error |

### 12.2 Error Response Format

All proxy-originated errors use consistent JSON:

```
{
  "error": "Human-readable message",
  "code": "machine_readable_code",
  "request_id": "uuid-from-X-Preto-Request-Id"
}
```

### 12.3 Panic Recovery

The `recover` middleware catches any panics in handlers:
- Log full stack trace at ERROR level
- Return `500 Internal Server Error` to caller
- Increment `proxy_panics_total` metric
- Do NOT crash the entire process

---

## 13. Testing Strategy

### 13.1 Test Pyramid

```
         ╱ Load Tests ╲           → k6 scripts, nightly CI run
        ╱───────────────╲
       ╱ Integration Tests╲       → testcontainers, real DB, real Redis
      ╱─────────────────────╲
     ╱    Unit Tests          ╲   → Every package, mocked deps, fast
    ╱───────────────────────────╲
```

### 13.2 Unit Tests

**Location:** `*_test.go` files alongside source code.

**What to unit test (with mocked dependencies):**

| Package | What to Test |
|---|---|
| `config` | Config loading, env var override, defaults, validation |
| `middleware/auth` | Key format validation, context propagation, error responses |
| `middleware/ratelimit` | Rate limit logic with mocked Redis |
| `middleware/requestid` | UUID generation, header injection |
| `proxy/rewriter` | URL rewriting for all endpoint patterns |
| `proxy/headers` | Header sanitization (strip internal, keep external) |
| `logging/extractor` | Metadata extraction from OpenAI response bodies |
| `logging/hasher` | Prompt normalization + SHA-256 (test with known inputs/outputs) |
| `logging/cost` | Cost calculation across all models, edge cases (unknown model, zero tokens) |
| `pricing/table` | Lookup, prefix matching, fallback logic |
| `planlimits/checker` | Plan limit comparison, counter logic |
| `auth/crypto` | AES-256 encrypt/decrypt round-trip |
| `health/handler` | Health check response format |

**Mocking approach:** Define interfaces for all external dependencies (Redis, PostgreSQL, ClickHouse, HTTP client). Use `testify/mock` or hand-written mocks.

**Coverage target:** 80%+ line coverage on `internal/` packages.

### 13.3 Integration Tests

**Location:** `tests/integration/`

**Setup:** `testcontainers-go` spins up real containers:
- ClickHouse (for logging pipeline verification)
- PostgreSQL (for key lookup)
- Redis (for rate limiting, caching)
- Mock OpenAI server (`httptest.Server` returning canned responses)

**Test Cases:**

| Test | What It Verifies |
|---|---|
| `TestProxyForwardsRequest` | Full roundtrip: request in → OpenAI mock → response back. Verify byte-for-byte forwarding. |
| `TestProxyAddsRequestId` | Response contains `X-Preto-Request-Id` header with valid UUID. |
| `TestProxyStripsInternalHeaders` | `X-Preto-Key` is NOT forwarded to OpenAI mock. |
| `TestAuthValidKey` | Valid `pk_live_*` key → request forwarded. |
| `TestAuthMissingKey` | No header → 401 response. |
| `TestAuthRevokedKey` | Revoked key → 401 response. |
| `TestAuthStoredKeyInjection` | No `Authorization` header + stored key → OpenAI receives `Authorization: Bearer sk-*`. |
| `TestAuthNoKeyAvailable` | No `Authorization` header + no stored key → 401. |
| `TestStreamingForwards` | SSE chunks forwarded in real-time. Mock OpenAI returns 5 chunks — verify all 5 received by test client in order. |
| `TestStreamingTokenExtraction` | After stream completes, verify log entry has correct token counts. |
| `TestLoggingWritesToClickHouse` | After request, query ClickHouse → verify row exists with correct metadata. |
| `TestLoggingIsAsync` | Response returned to caller BEFORE ClickHouse write completes (measure timing). |
| `TestLoggingRetryOnFailure` | Kill ClickHouse mid-test → verify retry attempts → restart ClickHouse → verify data eventually written. |
| `TestLoggingDropsOnChannelFull` | Flood the proxy with requests → verify channel overflow metrics increment. |
| `TestCostCalculation` | Verify `cost_usd` in ClickHouse row matches expected calculation for known models. |
| `TestCostUnknownModel` | Unknown model → fallback pricing used → warning logged. |
| `TestPromptHashing` | Same prompt → same hash. Different prompts → different hashes. Normalization works (whitespace, case). |
| `TestPromptLoggingOn` | Workspace with logging ON → `prompt_content` stored in ClickHouse. |
| `TestPromptLoggingOff` | Workspace with logging OFF → `prompt_content` is NULL in ClickHouse. Hash still stored. |
| `TestRateLimitEnforced` | Send 1,201 requests in 1 second → first 1,200 succeed, rest get 429. |
| `TestPlanLimitEnforced` | Exceed workspace request limit → subsequent requests forwarded but not logged. |
| `TestOpenAIErrorPassthrough` | OpenAI returns 429 → proxy returns 429 with same body → log entry has `status: "error"`. |
| `TestOpenAITimeout` | OpenAI hangs → proxy returns 504 after timeout. |
| `TestGracefulShutdown` | Send SIGTERM during active requests → in-flight requests complete, logs flushed. |
| `TestHealthEndpoint` | `/health` returns 200 with correct structure when all deps are healthy. |
| `TestReadyEndpoint` | `/ready` returns 503 during startup, 200 once initialized. |

### 13.4 Load Tests

**Tool:** k6 (JavaScript-based, runs Go under the hood)

**Location:** `tests/load/k6/`

**Scenarios:**

| Scenario | Config | Success Criteria |
|---|---|---|
| **Steady state** | 500 req/s for 10 minutes | p99 latency < 100ms, 0 errors |
| **Ramp up** | 0 → 1,000 req/s over 5 minutes | p99 stays < 100ms until limit |
| **Burst** | 2,000 req/s for 30 seconds | Graceful degradation, 429s for overflow |
| **Streaming** | 100 concurrent streaming requests | All chunks forwarded, no corruption |
| **Mixed** | 80% non-streaming, 20% streaming at 500 req/s | p99 < 100ms for non-streaming |
| **Endurance** | 200 req/s for 1 hour | Memory stable, no leaks, no degradation |

**How to run:**
```
make load-test SCENARIO=steady_state
make load-test SCENARIO=burst
```

**CI:** Nightly benchmark job runs steady-state and compares against baseline. Alerts on regression (>10% p99 increase).

### 13.5 Test Data & Fixtures

**Location:** `tests/testdata/`

Pre-built JSON fixtures:
- `valid_chat_request.json` — Standard chat completion request
- `streaming_chat_request.json` — Chat completion with `stream: true`
- `embedding_request.json` — Embedding request
- `openai_chat_response.json` — Standard OpenAI response with usage
- `openai_stream_chunks.txt` — Sequence of SSE chunks from OpenAI
- `openai_error_429.json` — Rate limit error response
- `openai_error_500.json` — Server error response

---

## 14. Build & CI/CD

### 14.1 Makefile

```
make build           # Compile binary to ./bin/preto-proxy
make run             # Build + run locally
make dev             # Run with hot-reload (air)
make test            # Run unit tests
make test-integration # Run integration tests (requires Docker)
make test-all        # Unit + integration
make lint            # Run golangci-lint
make fmt             # Format code (gofmt + goimports)
make bench           # Run Go benchmarks
make load-test       # Run k6 load tests
make docker-build    # Build Docker image
make docker-push     # Push to container registry
make migrate-up      # Run database migrations
make migrate-down    # Rollback migrations
make seed            # Seed test data
make clean           # Remove build artifacts
make coverage        # Generate coverage report (HTML)
```

### 14.2 CI Pipeline (GitHub Actions)

**On every PR (`ci.yaml`):**

```
1. Checkout code
2. Setup Go 1.22
3. Cache Go modules
4. Run linter (golangci-lint)
5. Run unit tests with coverage
6. Upload coverage to Codecov
7. Build binary (verify compilation)
8. Build Docker image (verify Dockerfile)
9. Run integration tests (start testcontainers)
10. Comment coverage % on PR
```

**On tag push (`release.yaml`):**

```
1. Build binary for linux/amd64, linux/arm64, darwin/amd64, darwin/arm64
2. Build Docker image (multi-arch)
3. Push to GitHub Container Registry (ghcr.io)
4. Push to Docker Hub (preto/preto-proxy:{tag})
5. Create GitHub Release with binaries + changelog
```

**Nightly (`benchmark.yaml`):**

```
1. Run load tests (steady state, 5 min)
2. Compare p99 latency against stored baseline
3. If regression > 10%: create GitHub issue
4. Store results as benchmark artifact
```

### 14.3 Docker Build

**Multi-stage Dockerfile:**

Stage 1 — Builder:
- Base: `golang:1.22-alpine`
- Copy `go.mod`, `go.sum` → download deps (cached layer)
- Copy source → build with `CGO_ENABLED=0` (static binary)
- Flags: `-ldflags "-s -w"` (strip debug info, reduce size)

Stage 2 — Runtime:
- Base: `gcr.io/distroless/static-debian12` (or `scratch`)
- Copy binary from builder
- Copy config files
- Expose port 8080
- Entrypoint: `/preto-proxy`

**Final image size:** ~10-15MB (vs ~100MB+ for Python/FastAPI images).

### 14.4 Docker Compose (Local Development)

**Services:**
- `proxy` — preto-proxy binary with config.dev.yaml
- `clickhouse` — ClickHouse single-node (port 8123/9000)
- `postgres` — PostgreSQL 15 (port 5432)
- `redis` — Redis 7 (port 6379)
- `mock-openai` — Simple Go server that mimics OpenAI responses (for local testing without real API calls)

**Volumes:** ClickHouse data + PostgreSQL data persisted in named volumes.

**Auto-migration:** `proxy` service depends on `clickhouse` and `postgres`. On startup, runs migrations before starting the server.

---

## 15. Deployment

### 15.1 Deployment Targets

| Target | When | How |
|---|---|---|
| **Local dev** | Development | `docker-compose up` or `make dev` |
| **Staging** | Pre-production | Kubernetes (same cluster as staging API) |
| **Production (Cloud SaaS)** | Launch | Kubernetes on AWS EKS or GCP GKE |
| **Self-hosted** | Phase 2 | Docker Compose + Helm chart published |

### 15.2 Kubernetes Manifests

**Deployment:**
- Replicas: 3 (minimum for HA)
- Resource requests: 128Mi memory, 100m CPU
- Resource limits: 512Mi memory, 500m CPU
- Liveness probe: `GET /health` every 10s
- Readiness probe: `GET /ready` every 5s
- Strategy: RollingUpdate (maxSurge: 1, maxUnavailable: 0)

**Horizontal Pod Autoscaler (HPA):**
- Min replicas: 3
- Max replicas: 20
- Scale on: CPU > 70% OR custom metric `proxy_active_connections` > 500

**Service:**
- Type: ClusterIP (internal)
- Port: 8080

**Ingress:**
- Host: `proxy.preto.ai`
- TLS: Cert-manager with Let's Encrypt
- Annotations for: connection timeout (300s for streaming), proxy buffer off

### 15.3 Environment-Specific Config

| Setting | Dev | Staging | Production |
|---|---|---|---|
| Log level | `debug` | `info` | `info` |
| Metrics | enabled | enabled | enabled |
| Tracing | disabled | enabled | enabled |
| ClickHouse | local container | staging cluster | prod cluster (replicated) |
| Redis | local container | ElastiCache | ElastiCache (cluster mode) |
| PostgreSQL | local container | RDS (staging) | RDS (multi-AZ) |
| Replicas | 1 | 2 | 3-20 (HPA) |
| Rate limit | 100 req/s | 1,000 req/s | 1,000 req/s |

### 15.4 Secrets Management

- **Development:** `.env` file (gitignored)
- **Staging/Production:** Kubernetes Secrets (or AWS Secrets Manager / HashiCorp Vault)
- **Secrets needed:** PostgreSQL DSN, Redis password, ClickHouse password, AES-256 encryption key for stored provider keys

---

## 16. Observability & Monitoring

### 16.1 Metrics (Prometheus)

**Exposed at:** `GET /metrics` (port 9090, separate from main server)

| Metric | Type | Labels | Description |
|---|---|---|---|
| `proxy_requests_total` | Counter | `workspace_id`, `provider`, `model`, `status`, `streaming` | Total requests processed |
| `proxy_request_duration_seconds` | Histogram | `provider`, `model`, `streaming` | Request latency distribution |
| `proxy_upstream_duration_seconds` | Histogram | `provider`, `model` | Time spent waiting for OpenAI |
| `proxy_active_connections` | Gauge | — | Currently active connections |
| `proxy_logging_queue_depth` | Gauge | — | Items in logging channel |
| `proxy_logs_written_total` | Counter | `status` (success/dropped/failed) | ClickHouse write outcomes |
| `proxy_logs_dropped_total` | Counter | `reason` (channel_full/write_failed) | Dropped log entries |
| `proxy_auth_lookups_total` | Counter | `source` (cache/db), `result` (hit/miss/invalid) | Key validation lookups |
| `proxy_rate_limit_exceeded_total` | Counter | `workspace_id` | Rate limit rejections |
| `proxy_cost_usd_total` | Counter | `workspace_id`, `provider`, `model` | Total cost tracked |
| `proxy_panics_total` | Counter | — | Recovered panics |

### 16.2 Structured Logging (zap)

Every log line is JSON with these base fields:

```
{
  "level": "info",
  "ts": "2026-02-13T10:30:00.123Z",
  "msg": "request completed",
  "request_id": "uuid",
  "workspace_id": "uuid",
  "method": "POST",
  "path": "/v1/openai/chat/completions",
  "status": 200,
  "duration_ms": 1240,
  "model": "gpt-4",
  "streaming": false,
  "tokens": 35,
  "cost_usd": 0.0487
}
```

**Log levels used:**
- `DEBUG`: Request/response body snippets (dev only, never in prod)
- `INFO`: Every request completion, startup/shutdown events
- `WARN`: Unknown model pricing, ClickHouse retry, approaching rate limits
- `ERROR`: ClickHouse write failure, upstream timeout, authentication failure, panic recovery

### 16.3 Alerting Rules (Prometheus/Grafana)

| Alert | Condition | Severity |
|---|---|---|
| **High error rate** | `rate(proxy_requests_total{status="error"}[5m]) / rate(proxy_requests_total[5m]) > 0.05` | Critical |
| **High latency** | `histogram_quantile(0.99, proxy_request_duration_seconds) > 0.1` | Warning |
| **Logging queue full** | `proxy_logging_queue_depth > 8000` | Warning |
| **Logs dropping** | `rate(proxy_logs_dropped_total[5m]) > 0` | Critical |
| **Proxy panics** | `increase(proxy_panics_total[5m]) > 0` | Critical |
| **High memory** | Container memory > 400Mi | Warning |
| **ClickHouse disconnected** | Health check shows `database_reachable: false` | Critical |

---

## 17. Performance Benchmarks

### 17.1 Target Benchmarks

| Metric | Target | Methodology |
|---|---|---|
| **Added latency p50** | < 10ms | k6 load test, 500 req/s, measure proxy overhead vs direct OpenAI |
| **Added latency p95** | < 50ms | Same |
| **Added latency p99** | < 100ms | Same (BR-10) |
| **Max throughput** | > 5,000 req/s (single instance) | k6 ramp test, find saturation point |
| **Memory (idle)** | < 30MB | `go tool pprof` at startup |
| **Memory (1,000 req/s)** | < 200MB | `go tool pprof` under load |
| **Memory (sustained)** | Stable (no growth) | 1-hour endurance test |
| **Startup time** | < 3 seconds | Time from `docker run` to `/ready` returning 200 |
| **Shutdown time** | < 5 seconds | Time from SIGTERM to process exit (with in-flight draining) |
| **Docker image size** | < 20MB | `docker images` |

### 17.2 Go Benchmarks

Write Go benchmark tests (`_test.go` with `Benchmark*` functions) for hot-path operations:

| Benchmark | What It Measures |
|---|---|
| `BenchmarkPromptHash` | SHA-256 hashing throughput for typical prompt sizes |
| `BenchmarkCostCalculation` | Pricing table lookup + cost math |
| `BenchmarkHeaderSanitization` | Header strip/inject operations |
| `BenchmarkURLRewrite` | Path rewriting |
| `BenchmarkLogEntryCreation` | Building the full RequestLog struct |
| `BenchmarkChannelSend` | Non-blocking send to logging channel |

**Run:** `make bench` → outputs `ns/op`, `B/op`, `allocs/op` for each benchmark.

---

## 18. Development Workflow

### 18.1 First-Time Setup

```
1. Clone the repo
2. Run `make setup` (installs Go tools: golangci-lint, air, goose)
3. Copy `.env.example` → `.env` (fill in local config)
4. Run `docker-compose up -d` (starts ClickHouse, PostgreSQL, Redis, mock-openai)
5. Run `make migrate-up` (creates tables)
6. Run `make seed` (inserts test workspace, API key, pricing data)
7. Run `make dev` (starts proxy with hot-reload via air)
8. Test: `curl -H "X-Preto-Key: pk_live_testkey123..." http://localhost:8080/v1/openai/chat/completions`
```

### 18.2 Daily Development

```
1. `docker-compose up -d` (if containers aren't running)
2. `make dev` (starts proxy with hot-reload)
3. Write code → save → auto-recompile + restart (via air)
4. Write tests alongside code
5. `make test` (run unit tests, fast feedback)
6. `make lint` (catch issues before PR)
7. `make test-integration` (before PR, verify full flow)
```

### 18.3 PR Checklist

- [ ] Unit tests pass (`make test`)
- [ ] Integration tests pass (`make test-integration`)
- [ ] Linter passes (`make lint`)
- [ ] Code formatted (`make fmt`)
- [ ] Coverage didn't decrease
- [ ] No new `TODO` without a linked issue
- [ ] CHANGELOG.md updated for user-facing changes

### 18.4 Hot-Reload

Use **air** (`github.com/cosmtrek/air`) for development hot-reload:
- Watches `.go` files for changes
- Recompiles and restarts the binary
- Config: `.air.toml` in project root

---

## 19. Migration Path — Adding Providers

When adding Anthropic (Phase 1B) or other providers, the architecture supports it cleanly:

### 19.1 What Changes

| Component | Change Required |
|---|---|
| **Router** | Add route: `/v1/anthropic/*` → `https://api.anthropic.com/v1/*` |
| **URL rewriter** | Add Anthropic path mapping |
| **Header handler** | Handle Anthropic's `x-api-key` header (instead of `Authorization: Bearer`) |
| **Metadata extractor** | Parse Anthropic response format for token usage |
| **Pricing table** | Add Anthropic models to `pricing.yaml` |
| **Stored keys** | Support `provider: "anthropic"` in `stored_provider_keys` table |

### 19.2 What Stays the Same

Everything else: auth middleware, rate limiting, logging pipeline, ClickHouse schema (already has `provider` column), cost calculation engine, health checks, deployment manifests.

### 19.3 Extensibility Pattern

The codebase should use a **provider interface**:

```
Provider Interface:
  - Name() string                      → "openai", "anthropic"
  - BaseURL() string                   → "https://api.openai.com"
  - RewritePath(path string) string    → strip /v1/openai/ prefix
  - AuthHeader(key string) http.Header → Authorization: Bearer {key}
  - ExtractUsage(resp) TokenUsage      → Parse provider-specific response
  - IsStreaming(body) bool             → Check for streaming flag
```

Each provider implements this interface. The proxy handler is generic — it calls `provider.ExtractUsage()` without knowing whether it's OpenAI or Anthropic.

---

*End of preto-proxy technical blueprint.*
