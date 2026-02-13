# Quick Start Guide

Get the Preto Proxy running in **under 5 minutes** with your local ClickHouse.

## Prerequisites

✅ **ClickHouse running locally** (port 9000)
✅ **Docker** (for PostgreSQL and Redis)
✅ **Go 1.22+**

## 1. Install ClickHouse Client

```bash
# macOS
brew install clickhouse

# Linux
sudo apt-get install clickhouse-client

# Verify
clickhouse-client --version
```

## 2. One-Command Setup

```bash
cd preto-proxy
make setup-local
```

This will:
- ✅ Connect to your local ClickHouse
- ✅ Start PostgreSQL & Redis via Docker
- ✅ Run all migrations
- ✅ Seed test data
- ✅ Configure Beeceptor mock OpenAI

## 3. Start the Proxy

```bash
make dev
```

**The proxy is now running!** 🎉
- Proxy: http://localhost:8080
- Metrics: http://localhost:9090

## 4. Test It

```bash
# Health check
curl http://localhost:8080/health

# Test with mock OpenAI (via Beeceptor)
curl -X POST http://localhost:8080/v1/openai/chat/completions \
  -H "Content-Type: application/json" \
  -H "X-Preto-Key: pk_test_dev1234567890abcdefghijklmno" \
  -d '{
    "model": "gpt-4o-mini",
    "messages": [{"role": "user", "content": "Hello!"}]
  }'

# Check metrics
curl http://localhost:9090/metrics | grep proxy_requests_total
```

## 5. View Data in ClickHouse

```bash
# Connect to ClickHouse
clickhouse-client --database=preto

# Query request logs
SELECT
    request_id,
    workspace_id,
    model_requested,
    prompt_tokens,
    completion_tokens,
    cost_usd,
    status,
    request_timestamp
FROM llm_requests
ORDER BY request_timestamp DESC
LIMIT 10;

# Check aggregated metrics
SELECT
    hour_timestamp,
    model_requested,
    request_count,
    total_cost_usd,
    avg_latency_ms
FROM llm_metrics_hourly
ORDER BY hour_timestamp DESC
LIMIT 10;
```

## What's Configured

### Mock OpenAI (Beeceptor)
- **URL**: https://openai-mock.mock.beeceptor.com
- **Purpose**: Returns mock responses without needing real OpenAI API keys
- **Switch to real OpenAI**: Update `OPENAI_BASE_URL` in `.env`

### Test API Key
- **Key**: `pk_test_dev1234567890abcdefghijklmno`
- **Workspace ID**: `00000000-0000-0000-0000-000000000001`
- **Purpose**: Seeded for testing

### Services
```
✅ ClickHouse:  localhost:9000   (your local instance)
✅ PostgreSQL:  localhost:5432   (Docker)
✅ Redis:       localhost:6379   (Docker)
✅ OpenAI Mock: Beeceptor        (public mock)
```

## Development Workflow

```bash
# Code changes auto-reload (Air is watching)
# Edit files in internal/ or cmd/

# Run tests
make test

# Build production binary
make build

# View logs
docker-compose -f deployments/docker-compose.local.yaml logs -f

# Stop services
docker-compose -f deployments/docker-compose.local.yaml down
```

## Switching to Real OpenAI

Edit `.env`:
```bash
# Change this:
OPENAI_BASE_URL=https://openai-mock.mock.beeceptor.com

# To this:
OPENAI_BASE_URL=https://api.openai.com
```

Then add your OpenAI API key:
- Either in the `Authorization` header of requests
- Or store it encrypted in the `stored_provider_keys` table

## Troubleshooting

### ClickHouse won't connect
```bash
# Check if running
ps aux | grep clickhouse-server

# Start it
brew services start clickhouse  # macOS
sudo systemctl start clickhouse-server  # Linux

# Test connection
clickhouse-client --query "SELECT 1"
```

### PostgreSQL connection failed
```bash
# Check Docker containers
docker ps

# Restart services
docker-compose -f deployments/docker-compose.local.yaml restart
```

### Proxy won't start
```bash
# Check if port 8080 is in use
lsof -i :8080

# Kill process using the port
kill -9 <PID>

# Or use a different port in .env
PORT=8090
```

## Next Steps

- 📖 Read [LOCAL_DEVELOPMENT.md](LOCAL_DEVELOPMENT.md) for detailed setup
- 🛠️ Read [CONTRIBUTING.md](CONTRIBUTING.md) for development guide
- 📚 Read [README.md](README.md) for complete documentation
- 🧪 Run `make test-all` to verify everything works

## Architecture Overview

```
┌─────────────────────────────────────────────┐
│   Customer App (your test curl command)    │
└─────────────────┬───────────────────────────┘
                  │ X-Preto-Key: pk_test_...
                  ▼
┌─────────────────────────────────────────────┐
│         Preto Proxy (Go - Port 8080)        │
│  - Authentication  - Rate Limiting          │
│  - Cost Tracking   - Async Logging          │
└─────────────┬───────────────────────────────┘
              │
              ├─────────► ClickHouse (localhost:9000)
              │           └─ llm_requests table
              │           └─ llm_metrics_hourly view
              │
              ├─────────► PostgreSQL (Docker :5432)
              │           └─ preto_api_keys
              │           └─ workspaces
              │
              ├─────────► Redis (Docker :6379)
              │           └─ API key cache
              │           └─ Rate limit counters
              │
              └─────────► OpenAI Mock (Beeceptor)
                          └─ Mock chat completions
```

---

**That's it!** You're ready to develop. The proxy is transparent, performant, and production-ready. 🚀
