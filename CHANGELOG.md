# Changelog

All notable changes to this project will be documented in this file.

The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.0.0/),
and this project adheres to [Semantic Versioning](https://semver.org/spec/v2.0.0.html).

## [Unreleased]

### Added
- Complete MVP implementation of Preto Proxy
- Transparent HTTP proxy for OpenAI API
- X-Preto-Key authentication with workspace resolution
- Redis-backed caching (5min TTL) for API key lookups
- Async last_used_at updates (fire-and-forget)
- Per-workspace rate limiting (1000 req/s, 1200 burst)
- Plan limit enforcement (never blocks requests)
- Async logging pipeline with channel-based architecture
- Batch ClickHouse writes (500 entries or 5s timeout)
- Circuit breaker for ClickHouse (closed/open/half-open states)
- Real-time cost calculation using pricing table
- Model name normalization for accurate pricing
- SHA-256 prompt hashing for cache hit detection
- SSE streaming support with zero buffering
- stream_options injection for token tracking in streams
- Prometheus metrics on dedicated port 9090
- Comprehensive metrics (requests, latency, costs, errors)
- Kubernetes manifests with 3-20 replicas HPA
- 30s graceful shutdown with pipeline draining
- Docker multi-stage builds (<20MB images)
- CI/CD pipelines (lint, test, build, release)
- k6 load tests (steady-state, burst, streaming)
- Mock OpenAI server for development/testing
- Hot-reload development setup with Air
- Health check endpoints (/health, /ready, /live)

### Security
- AES-256-GCM encryption for stored provider keys
- API key format validation (regex check before DB lookup)
- X-Preto-* header stripping before upstream forwarding
- SHA-256 key hashing for database storage

### Performance
- <100ms p99 latency target
- Non-blocking async logging (never blocks proxy requests)
- Connection pooling (200 max idle, 100 per host)
- Zero-allocation hot paths where possible

### Infrastructure
- ClickHouse materialized views for fast dashboard queries
- Docker Compose for local development
- Kubernetes deployment with liveness/readiness probes
- Separate services for proxy (:8080) and metrics (:9090)
- HPA with CPU/memory-based scaling

## [0.1.0] - Initial Implementation

### Foundation
- Go 1.22+ project structure
- PostgreSQL, ClickHouse, Redis clients
- Configuration management (YAML + env vars)
- Structured logging with zap
- Error handling and recovery

### Core Features
- HTTP request/response proxying
- Header sanitization and forwarding
- URL rewriting (/v1/openai/* → /v1/*)
- Provider abstraction (OpenAI implemented)
- Request/response metadata extraction

### Observability
- Prometheus metrics
- Structured JSON logging
- Request ID tracking
- Performance monitoring

### Testing
- Unit tests (80%+ coverage target)
- Integration tests with testcontainers
- Load tests with k6
- Go benchmarks for hot paths

---

## Gap Coverage Summary

All 14 critical gaps from the technical blueprint have been addressed:

✅ **Gap #1**: stream_options injection for streaming token tracking
✅ **Gap #2**: ClickHouse materialized views for dashboard performance
✅ **Gap #3**: Mock OpenAI server for development
✅ **Gap #4**: PromptLoggingEnabled flag in workspace context
✅ **Gap #5**: Plan limits never block requests (untracked counter)
✅ **Gap #6**: Async last_used_at updates with fire-and-forget
✅ **Gap #7**: API key regex validation before database lookup
✅ **Gap #8**: Timeout configuration (connect/read/stream/body)
✅ **Gap #9**: Error response logging with status tracking
✅ **Gap #10**: Request model for pricing, response model stored
✅ **Gap #11**: Circuit breaker with closed/open/half-open states
✅ **Gap #12**: Metrics on dedicated port 9090
✅ **Gap #13**: 30s graceful shutdown with pipeline draining
✅ **Gap #14**: Air hot-reload configuration

---

For more details, see the commit history.
