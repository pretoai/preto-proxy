#!/bin/bash

set -e

echo "🗄️  ClickHouse Migrations (Local)"
echo "=================================="

# Check for ClickHouse client (try both formats)
CLICKHOUSE_CMD=""
if command -v clickhouse-client &> /dev/null; then
    CLICKHOUSE_CMD="clickhouse-client"
elif command -v clickhouse &> /dev/null; then
    CLICKHOUSE_CMD="clickhouse client"
else
    echo "❌ ClickHouse client not found"
    echo "   Install with: brew install clickhouse (macOS)"
    exit 1
fi

echo "Using ClickHouse command: $CLICKHOUSE_CMD"

# Test connection
echo "Testing connection to local ClickHouse..."
if ! $CLICKHOUSE_CMD --query "SELECT 1" &> /dev/null; then
    echo "❌ Cannot connect to ClickHouse"
    echo "   Make sure ClickHouse server is running"
    echo "   Default connection: localhost:9000"
    exit 1
fi

echo "✅ Connected to ClickHouse"

# Create database
echo ""
echo "Creating database 'preto' if it doesn't exist..."
$CLICKHOUSE_CMD --query "CREATE DATABASE IF NOT EXISTS preto"

# Run migrations from both preto-proxy and preto-api directories, sorted by filename
echo ""
echo "Running migrations..."

SCRIPT_DIR="$(cd "$(dirname "$0")/.." && pwd)"
API_DIR="$SCRIPT_DIR/../preto-api"

# Gather all migration .sql files, sort by basename (001_ < 002_ < ... < 007_)
find "$SCRIPT_DIR/migrations/clickhouse" "$API_DIR/migrations/clickhouse" \
    -name '*.sql' 2>/dev/null \
  | while read -r f; do echo "$(basename "$f") $f"; done \
  | sort \
  | while read -r _base path; do
        echo "  - Applying $(basename "$path")..."
        $CLICKHOUSE_CMD --database=preto --multiquery < "$path"
    done

echo ""
echo "✅ Migrations complete"

# Verify tables
echo ""
echo "Verifying tables..."
echo "Tables in preto database:"
$CLICKHOUSE_CMD --database=preto --query "SHOW TABLES"

echo ""
echo "Materialized views:"
$CLICKHOUSE_CMD --database=preto --query "SHOW TABLES LIKE '%metrics%'"

echo ""
echo "✅ ClickHouse setup complete"
