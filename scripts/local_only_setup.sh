#!/bin/bash

set -e

echo "🚀 Preto Proxy - Fully Local Setup (No Docker)"
echo "==============================================="
echo "Using locally running: ClickHouse, PostgreSQL, Redis"
echo ""

# Check for Go installation
if ! command -v go &> /dev/null; then
    echo "❌ Go is not installed. Please install Go 1.22 or later."
    exit 1
fi

echo "✅ Go version: $(go version)"

# Check for ClickHouse client (try both formats)
CLICKHOUSE_CMD=""
if command -v clickhouse-client &> /dev/null; then
    CLICKHOUSE_CMD="clickhouse-client"
    echo "✅ ClickHouse client found (clickhouse-client)"
elif command -v clickhouse &> /dev/null; then
    CLICKHOUSE_CMD="clickhouse client"
    echo "✅ ClickHouse client found (clickhouse client)"
else
    echo "❌ ClickHouse client not found."
    echo "   Install with: brew install clickhouse (macOS)"
    exit 1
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

    echo "✅ .env file created"
    echo "⚠️  Please review .env and update with your local credentials if needed"
else
    echo ""
    echo "✅ .env file already exists"
fi

# Load environment variables
if [ -f .env ]; then
    export $(cat .env | grep -v '^#' | xargs)
fi

# Set defaults
POSTGRES_HOST=${POSTGRES_HOST:-localhost}
POSTGRES_PORT=${POSTGRES_PORT:-5432}
POSTGRES_USER=${POSTGRES_USER:-preto}
POSTGRES_PASSWORD=${POSTGRES_PASSWORD:-preto_dev_password}
POSTGRES_DB=${POSTGRES_DB:-preto}

CLICKHOUSE_HOST=${CLICKHOUSE_HOST:-localhost}
CLICKHOUSE_PORT=${CLICKHOUSE_PORT:-9000}
CLICKHOUSE_USER=${CLICKHOUSE_USER:-default}
CLICKHOUSE_PASSWORD=${CLICKHOUSE_PASSWORD:-}
CLICKHOUSE_DB=${CLICKHOUSE_DB:-preto}

# Build ClickHouse connection params
CH_PARAMS="--host=$CLICKHOUSE_HOST --port=$CLICKHOUSE_PORT --user=$CLICKHOUSE_USER"
if [ -n "$CLICKHOUSE_PASSWORD" ]; then
    CH_PARAMS="$CH_PARAMS --password=$CLICKHOUSE_PASSWORD"
fi

REDIS_HOST=${REDIS_HOST:-localhost}
REDIS_PORT=${REDIS_PORT:-6379}

# Create necessary directories
echo ""
echo "📁 Creating directories..."
mkdir -p tmp bin logs

# Test ClickHouse connection
echo ""
echo "🗄️  Testing ClickHouse connection..."
echo "   Host: $CLICKHOUSE_HOST:$CLICKHOUSE_PORT"
echo "   User: $CLICKHOUSE_USER"

if $CLICKHOUSE_CMD $CH_PARAMS --query "SELECT 1" &> /dev/null; then
    echo "✅ ClickHouse is accessible"

    # Create database
    echo "Creating ClickHouse database '$CLICKHOUSE_DB'..."
    $CLICKHOUSE_CMD $CH_PARAMS \
        --query "CREATE DATABASE IF NOT EXISTS $CLICKHOUSE_DB"

    # Run ClickHouse migrations
    echo ""
    echo "Running ClickHouse migrations..."
    for migration in migrations/clickhouse/*.sql; do
        if [ -f "$migration" ]; then
            echo "  - Applying $(basename $migration)..."
            $CLICKHOUSE_CMD $CH_PARAMS \
                --database=$CLICKHOUSE_DB --multiquery < "$migration"
        fi
    done
    echo "✅ ClickHouse migrations complete"
else
    echo "❌ Cannot connect to ClickHouse at $CLICKHOUSE_HOST:$CLICKHOUSE_PORT"
    echo ""
    echo "Troubleshooting:"
    echo "  1. Ensure ClickHouse is running:"
    echo "     - macOS: brew services start clickhouse"
    echo "     - Linux: sudo systemctl start clickhouse-server"
    echo ""
    echo "  2. If ClickHouse requires a password, set it in .env:"
    echo "     CLICKHOUSE_PASSWORD=your_password"
    echo ""
    echo "  3. Test connection manually:"
    echo "     $CLICKHOUSE_CMD $CH_PARAMS --query 'SELECT 1'"
    exit 1
fi

# Test PostgreSQL connection
echo ""
echo "🗄️  Testing PostgreSQL connection..."
if PGPASSWORD=$POSTGRES_PASSWORD psql -h $POSTGRES_HOST -p $POSTGRES_PORT -U $POSTGRES_USER -d $POSTGRES_DB -c "SELECT 1" &> /dev/null; then
    echo "✅ PostgreSQL is accessible at $POSTGRES_HOST:$POSTGRES_PORT"

    # Check for required tables from preto-api
    echo "Checking for preto-api tables..."

    if PGPASSWORD=$POSTGRES_PASSWORD psql -h $POSTGRES_HOST -p $POSTGRES_PORT -U $POSTGRES_USER -d $POSTGRES_DB \
        -c "SELECT 1 FROM preto_api_keys LIMIT 0" &> /dev/null; then
        echo "✅ preto_api_keys table exists"
    else
        echo "⚠️  preto_api_keys table not found"
        echo "   The proxy needs this table for authentication."
        echo "   Please run preto-api migrations first, or create manually."
    fi

    if PGPASSWORD=$POSTGRES_PASSWORD psql -h $POSTGRES_HOST -p $POSTGRES_PORT -U $POSTGRES_USER -d $POSTGRES_DB \
        -c "SELECT 1 FROM workspaces LIMIT 0" &> /dev/null; then
        echo "✅ workspaces table exists"
    else
        echo "⚠️  workspaces table not found"
        echo "   Please run preto-api migrations first, or create manually."
    fi
else
    echo "❌ Cannot connect to PostgreSQL at $POSTGRES_HOST:$POSTGRES_PORT"
    echo "   Please ensure PostgreSQL is running:"
    echo "   - macOS: brew services start postgresql"
    echo "   - Linux: sudo systemctl start postgresql"
    exit 1
fi

# Test Redis connection
echo ""
echo "📦 Testing Redis connection..."
if redis-cli -h $REDIS_HOST -p $REDIS_PORT ping &> /dev/null; then
    echo "✅ Redis is accessible at $REDIS_HOST:$REDIS_PORT"
else
    echo "❌ Cannot connect to Redis at $REDIS_HOST:$REDIS_PORT"
    echo "   Please ensure Redis is running:"
    echo "   - macOS: brew services start redis"
    echo "   - Linux: sudo systemctl start redis-server"
    exit 1
fi

# Seed test data
echo ""
echo "🌱 Seeding test data..."
./scripts/seed.sh

echo ""
echo "✅ Fully local setup complete!"
echo ""
echo "📊 All Services Verified:"
echo "  ✅ ClickHouse:  $CLICKHOUSE_HOST:$CLICKHOUSE_PORT (database: $CLICKHOUSE_DB)"
echo "  ✅ PostgreSQL:  $POSTGRES_HOST:$POSTGRES_PORT (database: $POSTGRES_DB)"
echo "  ✅ Redis:       $REDIS_HOST:$REDIS_PORT"
echo "  ✅ Mock OpenAI: https://openai-mock.mock.beeceptor.com (Beeceptor)"
echo ""
echo "Next steps:"
echo "  1. Review .env file if needed"
echo "  2. Run 'make dev' to start the proxy with hot-reload"
echo "  3. Test: curl http://localhost:8080/health"
echo ""
echo "Development commands:"
echo "  make dev          - Start proxy with hot-reload"
echo "  make test         - Run unit tests"
echo "  make build        - Build production binaries"
echo ""
echo "Query ClickHouse:"
echo "  $CLICKHOUSE_CMD --database=$CLICKHOUSE_DB"
echo "  SELECT * FROM llm_requests ORDER BY request_timestamp DESC LIMIT 10;"
echo ""
