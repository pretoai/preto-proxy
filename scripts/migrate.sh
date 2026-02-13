#!/bin/bash

set -e

DIRECTION=${1:-up}

# Load environment variables
if [ -f .env ]; then
    export $(cat .env | grep -v '^#' | xargs)
fi

# Default values
POSTGRES_HOST=${POSTGRES_HOST:-localhost}
POSTGRES_PORT=${POSTGRES_PORT:-5432}
POSTGRES_USER=${POSTGRES_USER:-preto}
POSTGRES_PASSWORD=${POSTGRES_PASSWORD:-preto_dev_password}
POSTGRES_DB=${POSTGRES_DB:-preto}

CLICKHOUSE_HOST=${CLICKHOUSE_HOST:-localhost}
CLICKHOUSE_PORT=${CLICKHOUSE_PORT:-9000}
CLICKHOUSE_USER=${CLICKHOUSE_USER:-default}
CLICKHOUSE_PASSWORD=${CLICKHOUSE_PASSWORD:-default}
CLICKHOUSE_DB=${CLICKHOUSE_DB:-default}

echo "🗄️  Database Migrations - ${DIRECTION}"
echo "======================================"

if [ "$DIRECTION" == "up" ]; then
    echo ""
    echo "Running ClickHouse migrations..."

    # Run ClickHouse migrations
    for migration in migrations/clickhouse/*.sql; do
        if [ -f "$migration" ]; then
            echo "  - Applying $(basename $migration)..."
            if [ -z "$CLICKHOUSE_PASSWORD" ]; then
                clickhouse-client \
                    --host=$CLICKHOUSE_HOST \
                    --port=$CLICKHOUSE_PORT \
                    --user=$CLICKHOUSE_USER \
                    --database=$CLICKHOUSE_DB \
                    --multiquery < "$migration"
            else
                clickhouse-client \
                    --host=$CLICKHOUSE_HOST \
                    --port=$CLICKHOUSE_PORT \
                    --user=$CLICKHOUSE_USER \
                    --password=$CLICKHOUSE_PASSWORD \
                    --database=$CLICKHOUSE_DB \
                    --multiquery < "$migration"
            fi
        fi
    done

    echo ""
    echo "✅ ClickHouse migrations complete"

    echo ""
    echo "PostgreSQL migrations are managed by preto-api."
    echo "Verifying required tables exist..."

    # Check if required tables exist
    PGPASSWORD=$POSTGRES_PASSWORD psql \
        -h $POSTGRES_HOST \
        -p $POSTGRES_PORT \
        -U $POSTGRES_USER \
        -d $POSTGRES_DB \
        -c "SELECT 'preto_api_keys' as table FROM preto_api_keys LIMIT 0;" > /dev/null 2>&1 || \
        echo "⚠️  Warning: preto_api_keys table not found. Please run preto-api migrations first."

    PGPASSWORD=$POSTGRES_PASSWORD psql \
        -h $POSTGRES_HOST \
        -p $POSTGRES_PORT \
        -U $POSTGRES_USER \
        -d $POSTGRES_DB \
        -c "SELECT 'stored_provider_keys' as table FROM stored_provider_keys LIMIT 0;" > /dev/null 2>&1 || \
        echo "⚠️  Warning: stored_provider_keys table not found. Please run preto-api migrations first."

    echo ""
    echo "✅ All migrations complete"

elif [ "$DIRECTION" == "down" ]; then
    echo ""
    echo "⚠️  Rollback is not fully implemented for safety reasons."
    echo "Please manually drop tables if needed:"
    echo ""
    echo "ClickHouse:"
    echo "  DROP TABLE IF EXISTS llm_requests;"
    echo "  DROP VIEW IF EXISTS llm_metrics_hourly;"
    echo "  DROP VIEW IF EXISTS llm_metrics_daily;"
    echo ""
else
    echo "❌ Invalid direction: $DIRECTION (use 'up' or 'down')"
    exit 1
fi
