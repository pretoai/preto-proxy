# Fully Local Setup (No Docker)

For developers who have **all services running locally**: ClickHouse, PostgreSQL, and Redis.

## Prerequisites

✅ **ClickHouse** running locally (port 9000)
✅ **PostgreSQL** running locally (port 5432)
✅ **Redis** running locally (port 6379)
✅ **Go 1.22+**
✅ **clickhouse-client** CLI tool

## Quick Start

### 1. One-Command Setup

```bash
make setup-local-only
```

This will:
- ✅ Verify all local services are running
- ✅ Install Go dependencies
- ✅ Run ClickHouse migrations (creates tables + views)
- ✅ Verify PostgreSQL tables exist
- ✅ Test Redis connection
- ✅ Seed test data
- ✅ Configure for Beeceptor mock OpenAI

**No Docker required!** 🎉

### 2. Start the Proxy

```bash
make dev
```

### 3. Test It

```bash
# Health check
curl http://localhost:8080/health

# Test proxy
curl -X POST http://localhost:8080/v1/openai/chat/completions \
  -H "Content-Type: application/json" \
  -H "X-Preto-Key: pk_test_dev1234567890abcdefghijklmno" \
  -d '{
    "model": "gpt-4o-mini",
    "messages": [{"role": "user", "content": "Hello from local setup!"}]
  }'

# Check metrics
curl http://localhost:9090/metrics | grep proxy_requests
```

## Service Status Check

Before running setup, ensure all services are running:

```bash
# ClickHouse
clickhouse-client --query "SELECT version()"

# PostgreSQL
psql -U preto -d preto -c "SELECT version()"

# Redis
redis-cli ping
```

### Start Services (if needed)

```bash
# macOS (Homebrew)
brew services start clickhouse
brew services start postgresql@15
brew services start redis

# Linux (systemd)
sudo systemctl start clickhouse-server
sudo systemctl start postgresql
sudo systemctl start redis-server

# Verify
brew services list  # macOS
systemctl status clickhouse-server postgresql redis-server  # Linux
```

## Configuration

The setup script creates `.env` with these defaults:

```bash
# All local services
CLICKHOUSE_HOST=localhost
CLICKHOUSE_PORT=9000
POSTGRES_HOST=localhost
POSTGRES_PORT=5432
REDIS_HOST=localhost
REDIS_PORT=6379

# Beeceptor mock (no API key needed)
OPENAI_BASE_URL=https://openai-mock.mock.beeceptor.com
```

**Customize**: Copy `.env.local` to `.env` and modify as needed.

## Architecture

```
┌─────────────────────────────────────┐
│   Preto Proxy (Go - Port 8080)     │
│   + Metrics Server (Port 9090)     │
└────────┬────────────────────────────┘
         │
         ├─────► ClickHouse (localhost:9000)
         │       └─ Your local instance
         │
         ├─────► PostgreSQL (localhost:5432)
         │       └─ Your local instance
         │
         ├─────► Redis (localhost:6379)
         │       └─ Your local instance
         │
         └─────► Beeceptor Mock
                 └─ https://openai-mock.mock.beeceptor.com
```

## Verify Setup

### 1. Check ClickHouse Tables

```bash
clickhouse-client --database=preto --query "SHOW TABLES"

# Expected output:
# llm_metrics_daily
# llm_metrics_hourly
# llm_requests
```

### 2. Check PostgreSQL Tables

```bash
psql -U preto -d preto -c "\dt"

# Should include (from preto-api):
# preto_api_keys
# workspaces
# stored_provider_keys
```

### 3. Query Test Data

```bash
# ClickHouse - should be empty initially
clickhouse-client --database=preto --query "SELECT count() FROM llm_requests"

# PostgreSQL - should have test workspace + API key
psql -U preto -d preto -c "SELECT id, name FROM workspaces"
psql -U preto -d preto -c "SELECT key_prefix, name FROM preto_api_keys"
```

## Development Workflow

```bash
# Start proxy with hot-reload
make dev

# Make code changes in internal/ or cmd/
# Air automatically reloads

# Run tests
make test

# Build binary
make build

# Check logs
tail -f logs/*.log  # If you configure file logging
```

## Query Your Data

After making requests, query the logged data:

```bash
# Connect to ClickHouse
clickhouse-client --database=preto

# Recent requests
SELECT
    request_id,
    workspace_id,
    model_requested,
    prompt_tokens,
    completion_tokens,
    cost_usd,
    status,
    formatDateTime(request_timestamp, '%Y-%m-%d %H:%M:%S') as time
FROM llm_requests
ORDER BY request_timestamp DESC
LIMIT 10;

# Hourly metrics
SELECT
    formatDateTime(hour_timestamp, '%Y-%m-%d %H:00') as hour,
    model_requested,
    request_count,
    round(total_cost_usd, 4) as cost,
    round(avg_latency_ms, 2) as avg_latency
FROM llm_metrics_hourly
ORDER BY hour_timestamp DESC
LIMIT 24;

# Cost by model
SELECT
    model_requested,
    count() as requests,
    sum(prompt_tokens) as total_prompt,
    sum(completion_tokens) as total_completion,
    round(sum(cost_usd), 2) as total_cost_usd
FROM llm_requests
WHERE status = 'success'
GROUP BY model_requested
ORDER BY total_cost_usd DESC;
```

## Troubleshooting

### Setup Script Fails

```bash
# Check which service is failing
clickhouse-client --query "SELECT 1"  # ClickHouse
psql -U preto -d preto -c "SELECT 1"  # PostgreSQL
redis-cli ping                         # Redis

# View service logs
tail -f /opt/homebrew/var/log/clickhouse-server/clickhouse-server.log  # macOS
tail -f /var/log/clickhouse-server/clickhouse-server.log  # Linux

tail -f /opt/homebrew/var/log/postgresql@15.log  # macOS PostgreSQL
sudo journalctl -u postgresql -f  # Linux PostgreSQL
```

### Port Already in Use

```bash
# Check what's using ports
lsof -i :8080  # Proxy
lsof -i :9090  # Metrics
lsof -i :9000  # ClickHouse
lsof -i :5432  # PostgreSQL
lsof -i :6379  # Redis

# Change proxy ports in .env
PORT=8090
METRICS_PORT=9091
```

### Migration Errors

```bash
# Reset ClickHouse database
clickhouse-client --query "DROP DATABASE IF EXISTS preto"
clickhouse-client --query "CREATE DATABASE preto"

# Re-run migrations
./scripts/local_clickhouse_migrate.sh
```

### Authentication Issues

If you get 401 Unauthorized:

```bash
# Verify test API key exists
psql -U preto -d preto -c "SELECT key_prefix, is_active FROM preto_api_keys"

# Re-seed data
./scripts/seed.sh
```

## Performance Benefits

Running everything locally gives you:

✅ **Fastest performance** - No container overhead
✅ **Easy debugging** - Direct access to all logs
✅ **Persistent data** - Data survives restarts
✅ **Lower resource usage** - No Docker daemon
✅ **Better tooling** - Use native database clients

## Switching to Real OpenAI

Edit `.env`:

```bash
# Change from Beeceptor
OPENAI_BASE_URL=https://openai-mock.mock.beeceptor.com

# To real OpenAI
OPENAI_BASE_URL=https://api.openai.com
```

Then add your OpenAI API key in requests:
```bash
curl -X POST http://localhost:8080/v1/openai/chat/completions \
  -H "Authorization: Bearer sk-YOUR-OPENAI-KEY" \
  -H "X-Preto-Key: pk_test_dev1234567890abcdefghijklmno" \
  ...
```

## Stop Services

```bash
# macOS
brew services stop clickhouse
brew services stop postgresql@15
brew services stop redis

# Linux
sudo systemctl stop clickhouse-server
sudo systemctl stop postgresql
sudo systemctl stop redis-server
```

## Next Steps

- 📖 Read [QUICKSTART.md](QUICKSTART.md) for testing guide
- 🛠️ Read [CONTRIBUTING.md](CONTRIBUTING.md) for development patterns
- 📚 Read [README.md](README.md) for complete docs

---

**You're running a zero-Docker, all-local, production-grade proxy!** 🚀
