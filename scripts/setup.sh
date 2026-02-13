#!/bin/bash

set -e

echo "🚀 Preto Proxy - Development Setup"
echo "===================================="

# Check for Go installation
if ! command -v go &> /dev/null; then
    echo "❌ Go is not installed. Please install Go 1.22 or later."
    exit 1
fi

echo "✅ Go version: $(go version)"

# Check for Docker
if ! command -v docker &> /dev/null; then
    echo "❌ Docker is not installed. Please install Docker."
    exit 1
fi

echo "✅ Docker version: $(docker --version)"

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
    echo "⚠️  Please update .env with your configuration"
fi

# Create necessary directories
echo ""
echo "📁 Creating directories..."
mkdir -p tmp bin logs

# Start Docker services
echo ""
echo "🐳 Starting Docker services..."
docker-compose -f deployments/docker-compose.yaml up -d postgres clickhouse redis mock-openai

# Wait for services to be healthy
echo ""
echo "⏳ Waiting for services to be ready..."
sleep 10

# Run migrations
echo ""
echo "🗄️  Running database migrations..."
./scripts/migrate.sh up

# Seed test data
echo ""
echo "🌱 Seeding test data..."
./scripts/seed.sh

echo ""
echo "✅ Setup complete!"
echo ""
echo "Next steps:"
echo "  1. Review and update .env file if needed"
echo "  2. Run 'make dev' to start the development server with hot reload"
echo "  3. Run 'make test' to run tests"
echo ""
echo "Services:"
echo "  - PostgreSQL:  localhost:5432"
echo "  - ClickHouse:  localhost:9000 (native), localhost:8123 (HTTP)"
echo "  - Redis:       localhost:6379"
echo "  - Mock OpenAI: localhost:8081"
echo "  - Mailpit UI:  localhost:8025"
echo ""
