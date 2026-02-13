# Preto Proxy

A high-performance, transparent HTTP proxy for LLM API observability and cost tracking.

## Overview

Preto Proxy is a production-grade Go service that sits between your application and LLM providers (OpenAI, Anthropic, etc.), providing:

- **Transparent forwarding** - Zero modification to requests/responses
- **<100ms p99 latency** - Minimal overhead with high-performance Go
- **Async logging** - Non-blocking writes to ClickHouse
- **Streaming support** - Real-time SSE chunk forwarding
- **Cost calculation** - Accurate pricing based on token usage
- **Rate limiting** - Per-workspace controls
- **Plan enforcement** - Soft limits that never block requests
- **Full observability** - Prometheus metrics + structured logging

## Architecture

```
Customer App → Preto Proxy → LLM Provider (OpenAI/Anthropic)
                    ↓
              Async Logging
                    ↓
              ClickHouse (analytics)
              PostgreSQL (metadata)
              Redis (cache)
```

## Quick Start

### Prerequisites

- Go 1.22+
- Docker & Docker Compose
- PostgreSQL 15+
- ClickHouse 23+
- Redis 7+

### Development Setup

```bash
# Clone repository
git clone https://github.com/preto-ai/preto-proxy
cd preto-proxy

# First-time setup (installs tools, starts Docker services, runs migrations)
make setup

# Start development server with hot-reload
make dev

# In another terminal, verify it's working
curl http://localhost:8080/health
```

The proxy will be available at `http://localhost:8080` with hot-reload enabled.

### Docker Compose (Full Stack)

```bash
# Start all services
docker-compose -f deployments/docker-compose.yaml up

# View logs
docker-compose -f deployments/docker-compose.yaml logs -f proxy

# Stop services
docker-compose -f deployments/docker-compose.yaml down
```

Services started:
- **Proxy**: `localhost:8080` (HTTP), `localhost:9090` (metrics)
- **PostgreSQL**: `localhost:5432`
- **ClickHouse**: `localhost:9000` (native), `localhost:8123` (HTTP)
- **Redis**: `localhost:6379`
- **Mock OpenAI**: `localhost:8081` (for testing)
- **Mailpit**: `localhost:8025` (email testing UI)

## Usage

### Customer Integration

Customers integrate by changing their OpenAI base URL:

**Before:**
```python
import openai

client = openai.OpenAI(
    api_key="sk-..."
)
```

**After:**
```python
import openai

client = openai.OpenAI(
    api_key="sk-...",  # Still their OpenAI key
    base_url="https://proxy.preto.ai/v1/openai",
    default_headers={
        "X-Preto-Key": "pk_live_..."  # Preto API key
    }
)
```

Zero code changes required - just base URL and header updates.

### API Endpoints

- `GET /health` - Health check with service status
- `GET /ready` - Readiness probe for K8s
- `GET /live` - Liveness probe
- `POST /v1/openai/*` - Proxy to OpenAI (Phase 1+)

## Configuration

Configuration is loaded from:
1. YAML files in `configs/`
2. Environment variables (override YAML)

```bash
# Copy example env file
cp .env.example .env

# Edit with your values
vim .env
```

Key configuration:
- `PORT` - HTTP server port (default: 8080)
- `METRICS_PORT` - Prometheus metrics port (default: 9090)
- `POSTGRES_*` - PostgreSQL connection
- `CLICKHOUSE_*` - ClickHouse connection
- `REDIS_*` - Redis connection
- `ENCRYPTION_KEY` - 32-character key for AES-256 encryption

## Development

### Available Commands

```bash
make help              # Show all commands
make dev               # Start with hot-reload
make build             # Build binaries
make test              # Run unit tests
make test-integration  # Run integration tests
make test-all          # Run all tests
make bench             # Run benchmarks
make lint              # Run linter
make fmt               # Format code
make clean             # Clean build artifacts
```

### Project Structure

```
preto-proxy/
├── cmd/
│   ├── proxy/         # Main proxy application
│   └── mock-openai/   # Mock OpenAI server for testing
├── internal/
│   ├── config/        # Configuration management
│   ├── server/        # HTTP server setup
│   ├── health/        # Health check handlers
│   ├── middleware/    # HTTP middleware
│   ├── proxy/         # Core proxy logic (Phase 1+)
│   ├── auth/          # Authentication (Phase 2+)
│   ├── logging/       # Async logging pipeline (Phase 3+)
│   ├── pricing/       # Cost calculation (Phase 3+)
│   └── models/        # Data models
├── pkg/
│   ├── postgres/      # PostgreSQL client
│   ├── clickhouse/    # ClickHouse client
│   ├── redis/         # Redis client
│   └── httputil/      # HTTP utilities
├── configs/           # Configuration files
├── migrations/        # Database migrations
│   ├── clickhouse/
│   └── postgres/
├── deployments/       # Deployment configs
│   ├── docker/
│   └── kubernetes/
├── scripts/           # Utility scripts
└── tests/             # Tests and test data
    ├── integration/
    ├── load/
    └── testdata/
```

## Database Migrations

Migrations are managed via scripts:

```bash
# Run all migrations
make migrate-up

# Rollback migrations
make migrate-down

# Create new migration
# (manual: add .sql file to migrations/clickhouse/ or migrations/postgres/)
```

### ClickHouse Schema

Main tables:
- `llm_requests` - Raw request logs (partitioned by month)
- `llm_metrics_hourly` - Materialized view for fast queries
- `llm_metrics_daily` - Daily aggregations

### PostgreSQL Schema

Managed by `preto-api`:
- `preto_api_keys` - API key management
- `stored_provider_keys` - Encrypted provider API keys
- `workspaces` - Workspace metadata

## Testing

### Unit Tests

```bash
make test
```

### Integration Tests

```bash
# Requires Docker services running
make test-integration
```

### Load Tests

```bash
# Run k6 load tests
make load-test
```

## Deployment

### Kubernetes

```bash
# Apply manifests
kubectl apply -f deployments/kubernetes/

# Check status
kubectl get pods -l app=preto-proxy

# View logs
kubectl logs -f deployment/preto-proxy
```

### Docker

```bash
# Build production image
make docker-build

# Push to registry
make docker-push

# Run container
docker run -p 8080:8080 -p 9090:9090 \
  --env-file .env \
  preto-proxy:latest
```

## Monitoring

### Prometheus Metrics

Metrics exposed at `:9090/metrics`:

- `proxy_requests_total` - Total requests
- `proxy_request_duration_seconds` - Request latency
- `proxy_upstream_duration_seconds` - Upstream latency
- `proxy_active_connections` - Active connections
- `proxy_logging_queue_depth` - Logging queue size
- `proxy_logs_written_total` - Logs written to ClickHouse
- `proxy_logs_dropped_total` - Logs dropped (overflow)
- `proxy_cost_usd_total` - Total cost tracked
- `proxy_rate_limit_exceeded_total` - Rate limit hits

### Health Checks

```bash
# Basic health
curl http://localhost:8080/health

# Kubernetes readiness
curl http://localhost:8080/ready

# Kubernetes liveness
curl http://localhost:8080/live
```

## Performance

Target SLAs:
- **p50 latency**: <10ms added overhead
- **p95 latency**: <50ms added overhead
- **p99 latency**: <100ms added overhead (CRITICAL)
- **Throughput**: >5,000 req/s per instance
- **Memory**: <200MB under 1000 req/s load
- **Binary size**: <20MB

## Implementation Status

### Phase 0: Project Foundation ✅ COMPLETE
- [x] Go module setup
- [x] Configuration system
- [x] Database clients (PostgreSQL, ClickHouse, Redis)
- [x] Health endpoints
- [x] Docker setup
- [x] Migrations
- [x] Mock OpenAI server
- [x] Hot-reload (Air)
- [x] Scripts and Makefile

### Phase 1: Core Proxy (Pending)
- [ ] Transparent forwarding
- [ ] Middleware chain
- [ ] URL rewriting
- [ ] Header sanitization
- [ ] Connection pooling

### Phase 2: Authentication (Pending)
- [ ] X-Preto-Key validation
- [ ] Workspace resolution
- [ ] Redis caching
- [ ] Rate limiting

### Phase 3: Logging (Pending)
- [ ] Async logging pipeline
- [ ] Batch writes
- [ ] Cost calculation
- [ ] Circuit breaker

### Phase 4: Streaming (Pending)
- [ ] SSE support
- [ ] stream_options injection
- [ ] Token extraction

### Phase 5: Production (Pending)
- [ ] Prometheus metrics
- [ ] Kubernetes deployment
- [ ] CI/CD
- [ ] Load tests

## Contributing

1. Fork the repository
2. Create a feature branch (`git checkout -b feature/amazing-feature`)
3. Commit changes (`git commit -m 'Add amazing feature'`)
4. Push to branch (`git push origin feature/amazing-feature`)
5. Open a Pull Request

### Code Style

- Run `make fmt` before committing
- Run `make lint` to check for issues
- Maintain test coverage ≥80%
- Follow Go best practices

## License

Proprietary - Preto.ai

## Support

- Documentation: `docs/`
- Issues: GitHub Issues
- Email: support@preto.ai

---

Built with ❤️ by the Preto team
