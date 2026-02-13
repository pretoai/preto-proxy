# Local Development Setup

This guide is for developers who have **ClickHouse already running locally** and want to use it instead of Docker.

## Prerequisites

- ✅ ClickHouse server running locally (default: localhost:9000)
- ✅ Go 1.22 or later
- ✅ Docker (only for PostgreSQL, Redis, and Mock OpenAI)
- ✅ `clickhouse-client` CLI tool

### Install ClickHouse Client (if needed)

```bash
# macOS
brew install clickhouse

# Linux (Ubuntu/Debian)
sudo apt-get install -y clickhouse-client

# Verify installation
clickhouse-client --version
```

## Quick Start

### 1. First-Time Setup

```bash
# Run local setup (uses your existing ClickHouse)
make setup-local
```

This will:
- Install Go dependencies
- Start PostgreSQL and Redis via Docker (NOT ClickHouse)
- Connect to your local ClickHouse
- Run ClickHouse migrations
- Create test database and tables
- Seed test data

### 2. Start Development Server

```bash
# Start proxy with hot-reload
make dev
```

The proxy will start on:
- **Proxy**: http://localhost:8080
- **Metrics**: http://localhost:9090

### 3. Test It

```bash
# Health check
curl http://localhost:8080/health

# Test proxy request
curl -X POST http://localhost:8080/v1/openai/chat/completions \
  -H "Content-Type: application/json" \
  -H "X-Preto-Key: pk_test_dev1234567890abcdefghijklmno" \
  -d '{
    "model": "gpt-4o-mini",
    "messages": [{"role": "user", "content": "Hello!"}]
  }'

# Check metrics
curl http://localhost:9090/metrics
```

## Service Architecture (Local Mode)

```
┌─────────────────────────────────────────────┐
│         Preto Proxy (Go)                    │
│         localhost:8080                      │
└─────────────────────────────────────────────┘
            │         │         │
            ▼         ▼         ▼
    ┌──────────┐ ┌─────────┐ ┌──────────────┐
    │ ClickHouse│ │PostgreSQL│ │    Redis     │
    │  (Local)  │ │ (Docker) │ │  (Docker)    │
    │   :9000   │ │  :5432   │ │   :6379      │
    └──────────┘ └─────────┘ └──────────────┘
```

## Environment Configuration

Your `.env` file will be auto-configured for local ClickHouse:

```bash
# ClickHouse (local)
CLICKHOUSE_HOST=127.0.0.1
CLICKHOUSE_PORT=9000
CLICKHOUSE_USER=default
CLICKHOUSE_PASSWORD=
CLICKHOUSE_DB=preto

# PostgreSQL (Docker)
POSTGRES_HOST=localhost
POSTGRES_PORT=5432
POSTGRES_USER=preto
POSTGRES_PASSWORD=preto_dev_password
POSTGRES_DB=preto

# Redis (Docker)
REDIS_HOST=localhost
REDIS_PORT=6379
```

## Manual Migration (If Needed)

If you need to run ClickHouse migrations separately:

```bash
# Run only ClickHouse migrations
make migrate-clickhouse-local

# Or run the script directly
./scripts/local_clickhouse_migrate.sh
```

## Verify ClickHouse Setup

```bash
# Check if ClickHouse is running
clickhouse-client --query "SELECT version()"

# List databases
clickhouse-client --query "SHOW DATABASES"

# Check tables in preto database
clickhouse-client --database=preto --query "SHOW TABLES"

# Verify materialized views
clickhouse-client --database=preto --query "SHOW TABLES LIKE '%metrics%'"

# Check table schema
clickhouse-client --database=preto --query "DESCRIBE llm_requests"
```

## Common Commands

```bash
# Setup
make setup-local              # First-time local setup
make migrate-clickhouse-local # Run ClickHouse migrations only

# Development
make dev                      # Start with hot-reload
make test                     # Run unit tests
make build                    # Build binaries

# Docker Services (PostgreSQL, Redis, Mock OpenAI only)
docker-compose -f deployments/docker-compose.local.yaml up -d
docker-compose -f deployments/docker-compose.local.yaml logs -f
docker-compose -f deployments/docker-compose.local.yaml down

# ClickHouse (local)
clickhouse-client             # Connect to ClickHouse
clickhouse-client --database=preto  # Connect to preto database
```

## Troubleshooting

### ClickHouse Connection Issues

```bash
# Check if ClickHouse is running
ps aux | grep clickhouse-server

# Start ClickHouse (depends on installation method)
# macOS (Homebrew):
brew services start clickhouse

# Linux (systemd):
sudo systemctl start clickhouse-server

# Test connection
clickhouse-client --query "SELECT 1"
```

### View ClickHouse Logs

```bash
# macOS (Homebrew)
tail -f /opt/homebrew/var/log/clickhouse-server/clickhouse-server.log

# Linux
tail -f /var/log/clickhouse-server/clickhouse-server.log
```

### Reset Everything

```bash
# Stop Docker services
docker-compose -f deployments/docker-compose.local.yaml down -v

# Drop ClickHouse database (careful!)
clickhouse-client --query "DROP DATABASE IF EXISTS preto"

# Re-run setup
make setup-local
```

## Differences from Full Docker Setup

| Aspect | Full Docker (`make setup`) | Local ClickHouse (`make setup-local`) |
|--------|---------------------------|---------------------------------------|
| ClickHouse | Docker container | Your local installation |
| PostgreSQL | Docker container | Docker container |
| Redis | Docker container | Docker container |
| Mock OpenAI | Docker container | Docker container |
| Mailpit | Docker container | Not included |
| Setup Speed | Slower (pulls images) | Faster (uses local CH) |
| Data Persistence | Docker volumes | ClickHouse data dir |

## Performance Benefits

Using local ClickHouse can improve development performance:
- **Faster queries** (no Docker overhead)
- **Better debugging** (direct access to logs)
- **Persistent data** (survives Docker restarts)
- **Lower resource usage** (one less container)

## Production Notes

This local setup is **for development only**. For production:
- Use the full Kubernetes deployment
- Deploy ClickHouse as a cluster
- Use managed services where possible

## Next Steps

After setup:
1. Read [CONTRIBUTING.md](CONTRIBUTING.md) for development guidelines
2. Check [README.md](README.md) for complete documentation
3. Run tests: `make test-all`
4. Start building!

---

**Questions?** Check the main README or open an issue.
