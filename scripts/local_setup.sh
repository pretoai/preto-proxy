#!/bin/bash

set -e

echo "🚀 Preto Proxy - Local Development Setup (with local ClickHouse)"
echo "=================================================================="

# Check for Go installation
if ! command -v go &> /dev/null; then
    echo "❌ Go is not installed. Please install Go 1.22 or later."
    exit 1
fi

echo "✅ Go version: $(go version)"

# Check for ClickHouse client
if ! command -v clickhouse-client &> /dev/null; then
    echo "⚠️  clickhouse-client not found. Will skip ClickHouse migrations."
    echo "   Install with: brew install clickhouse (macOS)"
    SKIP_CLICKHOUSE=true
else
    echo "✅ ClickHouse client found"
    SKIP_CLICKHOUSE=false
fi

# Install Go dependencies
echo ""
echo "📦 Installing Go dependencies..."
go mod download
go mod tidy

# Install development tools
echo ""
echo "🔧 Installing development tools..."
go install github.com/air-verse/air@latest
go install github.com/golangci/golangci-lint/cmd/golangci-lint@latest

# Create .env file if it doesn't exist
if [ ! -f .env ]; then
    echo ""
    echo "📝 Creating .env file from .env.example..."
    cp .env.example .env

    # Update for local setup
    echo ""
    echo "Updating .env for local ClickHouse..."
    sed -i '' 's/CLICKHOUSE_HOST=localhost/CLICKHOUSE_HOST=127.0.0.1/g' .env || true
    sed -i '' 's/CLICKHOUSE_PASSWORD=default/CLICKHOUSE_PASSWORD=/g' .env || true

    echo "⚠️  Please review and update .env with your local configuration"
else
    echo ""
    echo "✅ .env file already exists"
fi

# Create necessary directories
echo ""
echo "📁 Creating directories..."
mkdir -p tmp bin logs

# Start only PostgreSQL and Redis via Docker (not ClickHouse)
echo ""
echo "🐳 Starting PostgreSQL and Redis via Docker..."
echo "   (ClickHouse assumed to be running locally)"

# Create a minimal docker-compose override for local development
cat > deployments/docker-compose.local.yaml <<EOF
version: '3.8'

services:
  # PostgreSQL only
  postgres:
    image: postgres:15-alpine
    container_name: preto-postgres-local
    environment:
      POSTGRES_USER: preto
      POSTGRES_PASSWORD: preto_dev_password
      POSTGRES_DB: preto
    ports:
      - "5432:5432"
    volumes:
      - postgres_local_data:/var/lib/postgresql/data
    healthcheck:
      test: ["CMD-SHELL", "pg_isready -U preto"]
      interval: 10s
      timeout: 5s
      retries: 5

  # Redis only
  redis:
    image: redis:7-alpine
    container_name: preto-redis-local
    ports:
      - "6379:6379"
    volumes:
      - redis_local_data:/data
    healthcheck:
      test: ["CMD", "redis-cli", "ping"]
      interval: 10s
      timeout: 5s
      retries: 5

volumes:
  postgres_local_data:
  redis_local_data:
EOF

docker-compose -f deployments/docker-compose.local.yaml up -d postgres redis

# Wait for services
echo ""
echo "⏳ Waiting for PostgreSQL and Redis to be ready..."
sleep 10

# Test ClickHouse connection
if [ "$SKIP_CLICKHOUSE" = false ]; then
    echo ""
    echo "🗄️  Testing local ClickHouse connection..."
    if clickhouse-client --query "SELECT 1" &> /dev/null; then
        echo "✅ ClickHouse is accessible"

        # Create database if it doesn't exist
        echo "Creating ClickHouse database if needed..."
        clickhouse-client --query "CREATE DATABASE IF NOT EXISTS preto"

        # Run ClickHouse migrations
        echo ""
        echo "🗄️  Running ClickHouse migrations..."
        for migration in migrations/clickhouse/*.sql; do
            if [ -f "$migration" ]; then
                echo "  - Applying $(basename $migration)..."
                clickhouse-client --database=preto --multiquery < "$migration"
            fi
        done
        echo "✅ ClickHouse migrations complete"
    else
        echo "❌ Cannot connect to ClickHouse. Please ensure it's running:"
        echo "   - Check if ClickHouse server is running"
        echo "   - Default connection: localhost:9000"
        echo "   - Start with: clickhouse-server (or check your installation)"
        exit 1
    fi
fi

# Run PostgreSQL migrations (verify tables exist)
echo ""
echo "🗄️  Verifying PostgreSQL tables..."
if PGPASSWORD=preto_dev_password psql -h localhost -U preto -d preto -c "SELECT 1" &> /dev/null; then
    echo "✅ PostgreSQL is accessible"

    # Check if preto-api tables exist
    echo "Checking for preto-api tables..."
    if PGPASSWORD=preto_dev_password psql -h localhost -U preto -d preto -c "SELECT 1 FROM preto_api_keys LIMIT 0" &> /dev/null 2>&1; then
        echo "✅ preto_api_keys table exists"
    else
        echo "⚠️  preto_api_keys table not found"
        echo "   Please run preto-api migrations first, or the proxy won't authenticate requests"
    fi

    if PGPASSWORD=preto_dev_password psql -h localhost -U preto -d preto -c "SELECT 1 FROM workspaces LIMIT 0" &> /dev/null 2>&1; then
        echo "✅ workspaces table exists"
    else
        echo "⚠️  workspaces table not found"
        echo "   Please run preto-api migrations first"
    fi
else
    echo "❌ Cannot connect to PostgreSQL"
    echo "   Waiting for Docker container to be ready..."
    sleep 5
fi

# Seed test data
echo ""
echo "🌱 Seeding test data..."
./scripts/seed.sh

echo ""
echo "✅ Local setup complete!"
echo ""
echo "📊 Services Status:"
echo "  - ClickHouse:  127.0.0.1:9000 (local, already running)"
echo "  - PostgreSQL:  localhost:5432 (Docker)"
echo "  - Redis:       localhost:6379 (Docker)"
echo "  - Mock OpenAI: https://openai-mock.mock.beeceptor.com (Beeceptor)"
echo ""
echo "Next steps:"
echo "  1. Review and update .env file if needed"
echo "  2. Run 'make dev' to start the proxy with hot-reload"
echo "  3. Test with: curl http://localhost:8080/health"
echo ""
echo "Useful commands:"
echo "  - Start proxy:     make dev"
echo "  - Run tests:       make test"
echo "  - View logs:       docker-compose -f deployments/docker-compose.local.yaml logs -f"
echo "  - Stop services:   docker-compose -f deployments/docker-compose.local.yaml down"
echo ""
