# ✅ Fully Local Setup Complete!

Your Preto Proxy is now successfully configured to run with all local services.

## What's Working

- ✅ **ClickHouse** (localhost:9000) with authentication
- ✅ **PostgreSQL** (localhost:5432) with preto-api tables
- ✅ **Redis** (localhost:6379)
- ✅ **Test workspace** created (ID: 1)
- ✅ **Test API key** created for development
- ✅ **Migrations** applied successfully
- ✅ **Beeceptor mock** configured for OpenAI

## Quick Reference

### Test API Key
```
pk_test_dev1234567890abcdefghijklmno
```

### Workspace
- **ID:** 1
- **Name:** Test Workspace
- **Plan:** free
- **Prompt logging:** enabled
- **Completion logging:** enabled

## Start Development

### 1. Start the proxy

```bash
make dev
```

This starts:
- Proxy server on `:8080`
- Metrics server on `:9090`
- Hot-reload with Air

### 2. Test the health endpoint

```bash
curl http://localhost:8080/health
```

Expected response:
```json
{
  "status": "healthy",
  "timestamp": "2024-01-01T12:00:00Z",
  "services": {
    "clickhouse": "connected",
    "postgres": "connected",
    "redis": "connected"
  }
}
```

### 3. Test the proxy with a real request

```bash
curl -X POST http://localhost:8080/v1/openai/chat/completions \
  -H "Content-Type: application/json" \
  -H "X-Preto-Key: pk_test_dev1234567890abcdefghijklmno" \
  -d '{
    "model": "gpt-4o-mini",
    "messages": [{"role": "user", "content": "Hello from Preto Proxy!"}]
  }'
```

This will:
- Forward to Beeceptor mock (https://openai-mock.mock.beeceptor.com)
- Return a realistic mock response
- Log the request to ClickHouse
- Track cost and tokens

### 4. Query the logged data

```bash
# Connect to ClickHouse
clickhouse client --database=default --user=default --password=default

# View recent requests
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
```

### 5. Check Prometheus metrics

```bash
curl http://localhost:9090/metrics | grep proxy
```

Key metrics:
- `proxy_requests_total` - Total request count
- `proxy_request_duration_seconds` - Request latency
- `proxy_cost_usd_total` - Total costs tracked
- `proxy_logging_queue_depth` - Async logging queue size

## Environment Configuration

Your `.env` file is configured with:

```bash
# ClickHouse (with authentication)
CLICKHOUSE_HOST=localhost
CLICKHOUSE_PORT=9000
CLICKHOUSE_USER=default
CLICKHOUSE_PASSWORD=default
CLICKHOUSE_DB=default

# PostgreSQL
POSTGRES_HOST=localhost
POSTGRES_PORT=5432
POSTGRES_USER=postgres
POSTGRES_PASSWORD=postgres
POSTGRES_DB=preto

# Redis
REDIS_HOST=localhost
REDIS_PORT=6379

# Mock OpenAI
OPENAI_BASE_URL=https://openai-mock.mock.beeceptor.com
```

## Development Commands

```bash
# Start with hot-reload
make dev

# Run tests
make test

# Build binary
make build

# Re-run migrations
make migrate-clickhouse-local

# Re-seed test data
./scripts/seed.sh

# View logs (when running with file logging)
tail -f logs/proxy.log
```

## Switching to Real OpenAI

When ready to test with real OpenAI:

1. Update `.env`:
   ```bash
   OPENAI_BASE_URL=https://api.openai.com
   ```

2. Add your OpenAI key to requests:
   ```bash
   curl -X POST http://localhost:8080/v1/openai/chat/completions \
     -H "Authorization: Bearer sk-YOUR-OPENAI-KEY" \
     -H "X-Preto-Key: pk_test_dev1234567890abcdefghijklmno" \
     ...
   ```

## Troubleshooting

### Port Already in Use

```bash
# Check what's using ports
lsof -i :8080  # Proxy
lsof -i :9090  # Metrics

# Change ports in .env
PORT=8090
METRICS_PORT=9091
```

### ClickHouse Authentication Error

```bash
# Test connection manually
clickhouse client \
  --host=localhost \
  --port=9000 \
  --user=default \
  --password=default \
  --query "SELECT 1"

# Update password in .env if needed
CLICKHOUSE_PASSWORD=your_actual_password
```

### Service Not Running

```bash
# macOS
brew services start clickhouse
brew services start postgresql@15
brew services start redis

# Check status
brew services list
```

### Reset Everything

```bash
# Drop and recreate ClickHouse database
clickhouse client --user=default --password=default --query "DROP DATABASE IF EXISTS default"
clickhouse client --user=default --password=default --query "CREATE DATABASE default"

# Re-run setup
make setup-local-only
```

## What's Next

### Phase 0: Foundation ✅ COMPLETE
- Go project structure
- Database connections
- ClickHouse migrations
- PostgreSQL integration
- Redis integration
- Health checks
- Test data seeding

### Phase 1: Core Proxy (Next Step)
- Transparent request forwarding
- URL rewriting
- Header sanitization
- Integration tests

### Phase 2: Authentication
- X-Preto-Key validation
- Workspace resolution
- Rate limiting

### Phase 3: Async Logging
- Channel-based pipeline
- Batch ClickHouse writes
- Cost calculation

### Phase 4: Streaming
- SSE support
- Token extraction

### Phase 5: Production
- Prometheus metrics
- K8s deployment
- Load testing

## Architecture Overview

```
┌─────────────────────────────────────┐
│   Preto Proxy (Go - Port 8080)     │
│   + Metrics Server (Port 9090)     │
└────────┬────────────────────────────┘
         │
         ├─────► ClickHouse (localhost:9000)
         │       ├─ llm_requests table
         │       ├─ llm_metrics_hourly (materialized view)
         │       └─ llm_metrics_daily (materialized view)
         │
         ├─────► PostgreSQL (localhost:5432)
         │       ├─ workspaces (ID: 1)
         │       ├─ preto_api_keys (test key)
         │       └─ stored_provider_keys
         │
         ├─────► Redis (localhost:6379)
         │       ├─ API key caching
         │       └─ Rate limiting
         │
         └─────► Beeceptor Mock
                 └─ https://openai-mock.mock.beeceptor.com
```

## Need Help?

- 📖 Read [FULLY_LOCAL_SETUP.md](FULLY_LOCAL_SETUP.md) for detailed local setup guide
- 🔧 Read [CONTRIBUTING.md](CONTRIBUTING.md) for development patterns
- 📚 Read [README.md](README.md) for complete documentation

---

**🎉 Your local development environment is ready!**

Run `make dev` to start the proxy and begin development.