# Contributing to Preto Proxy

Thank you for your interest in contributing to Preto Proxy! This document provides guidelines for contributing.

## Development Setup

1. **Prerequisites**
   - Go 1.22 or later
   - Docker & Docker Compose
   - PostgreSQL 15+
   - ClickHouse 23+
   - Redis 7+

2. **Clone and Setup**
   ```bash
   git clone https://github.com/preto-ai/preto-proxy
   cd preto-proxy
   make setup
   ```

3. **Start Development Environment**
   ```bash
   # Start all services
   docker-compose -f deployments/docker-compose.yaml up -d

   # Run migrations
   make migrate-up

   # Seed test data
   make seed

   # Start proxy with hot-reload
   make dev
   ```

## Code Style

- Run `make fmt` before committing
- Run `make lint` to check for issues
- Follow standard Go conventions
- Write tests for new features

## Testing

```bash
# Unit tests
make test

# Integration tests
make test-integration

# All tests
make test-all

# Benchmarks
make bench

# Load tests
make load-test
```

## Pull Request Process

1. **Create a Branch**
   ```bash
   git checkout -b feature/your-feature-name
   ```

2. **Make Changes**
   - Write clear, concise commit messages
   - Add tests for new functionality
   - Update documentation as needed

3. **Test Thoroughly**
   ```bash
   make test-all
   make lint
   ```

4. **Submit PR**
   - Provide a clear description
   - Reference any related issues
   - Ensure CI passes

## Architecture Guidelines

### Core Principles

1. **Zero Modification** - Proxy must be transparent (exception: stream_options injection)
2. **Performance First** - p99 latency <100ms is critical
3. **Graceful Degradation** - Never block customer requests, even if logging fails
4. **Async Everything** - Logging, metrics, updates must be non-blocking

### Code Organization

```
internal/
├── auth/           # Authentication & key management
├── config/         # Configuration loading
├── health/         # Health check endpoints
├── logging/        # Async logging pipeline
├── middleware/     # HTTP middleware
├── models/         # Data models
├── observability/  # Prometheus metrics
├── planlimits/     # Plan limit enforcement
├── pricing/        # Cost calculation
├── proxy/          # Core proxy logic
└── server/         # HTTP server setup

pkg/
├── clickhouse/     # ClickHouse client
├── httputil/       # HTTP utilities
├── postgres/       # PostgreSQL client
└── redis/          # Redis client
```

### Adding a New Feature

1. **Plan Mode** - For significant features, use EnterPlanMode to design approach
2. **Implement** - Follow existing patterns in codebase
3. **Test** - Add comprehensive unit and integration tests
4. **Document** - Update README and relevant docs
5. **Benchmark** - Ensure performance requirements are met

## Performance Requirements

All changes must maintain:
- **p50 latency**: <10ms added overhead
- **p95 latency**: <50ms added overhead
- **p99 latency**: <100ms added overhead (CRITICAL)
- **Throughput**: >5,000 req/s per instance
- **Memory**: <200MB under 1000 req/s load

## Database Migrations

### ClickHouse

```bash
# Create new migration
touch migrations/clickhouse/NNN_description.sql

# Run migrations
make migrate-up
```

### PostgreSQL

PostgreSQL schema is managed by `preto-api`. Document any dependencies in migration files.

## Debugging

```bash
# View logs
docker-compose logs -f proxy

# Check metrics
curl http://localhost:9090/metrics

# Test health
curl http://localhost:8080/health

# Interactive debugging
dlv debug ./cmd/proxy
```

## Common Tasks

### Adding a New Metric

1. Define in `internal/observability/metrics.go`
2. Record in relevant handler/middleware
3. Document in README

### Adding a New Provider

1. Implement `Provider` interface in `internal/proxy/`
2. Add provider-specific configuration
3. Add URL rewriting logic
4. Add model name normalization
5. Update tests

### Optimizing Performance

1. Profile with pprof: `go test -cpuprofile=cpu.prof -bench=.`
2. Analyze allocations: `go test -memprofile=mem.prof -bench=.`
3. Benchmark changes: `make bench`
4. Load test: `make load-test`

## Release Process

1. **Version Bump** - Update version in relevant files
2. **Changelog** - Update CHANGELOG.md
3. **Tag Release** - `git tag v1.0.0 && git push --tags`
4. **CI/CD** - GitHub Actions builds and publishes automatically

## Getting Help

- GitHub Issues: Report bugs or request features
- Discussions: Ask questions or propose ideas
- Email: engineering@preto.ai

## Code of Conduct

Be respectful, collaborative, and constructive. We're all here to build great software.

## License

By contributing, you agree that your contributions will be licensed under the same license as the project.
