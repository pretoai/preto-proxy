.PHONY: help build test lint fmt clean dev docker-build docker-push setup migrate-up migrate-down seed

# Variables
BINARY_NAME=preto-proxy
MOCK_BINARY=mock-openai
DOCKER_IMAGE=preto-proxy
VERSION?=$(shell git describe --tags --always --dirty 2>/dev/null || echo "dev")
LDFLAGS=-ldflags "-X main.Version=${VERSION}"

help: ## Show this help message
	@echo 'Usage: make [target]'
	@echo ''
	@echo 'Available targets:'
	@awk 'BEGIN {FS = ":.*?## "} /^[a-zA-Z_-]+:.*?## / {printf "  %-20s %s\n", $$1, $$2}' $(MAKEFILE_LIST)

build: ## Build the proxy binary
	@echo "Building $(BINARY_NAME)..."
	@go build $(LDFLAGS) -o bin/$(BINARY_NAME) ./cmd/proxy
	@echo "Building $(MOCK_BINARY)..."
	@go build $(LDFLAGS) -o bin/$(MOCK_BINARY) ./cmd/mock-openai

build-race: ## Build with race detector
	@go build -race $(LDFLAGS) -o bin/$(BINARY_NAME) ./cmd/proxy

install: ## Install dependencies
	@echo "Installing dependencies..."
	@go mod download
	@go mod tidy

test: ## Run unit tests
	@echo "Running tests..."
	@go test -v -race -coverprofile=coverage.out ./...

test-coverage: test ## Run tests with coverage report
	@go tool cover -html=coverage.out -o coverage.html
	@echo "Coverage report: coverage.html"

test-integration: ## Run integration tests
	@echo "Running integration tests..."
	@go test -v -tags=integration ./tests/integration/...

test-all: test test-integration ## Run all tests

bench: ## Run benchmarks
	@echo "Running benchmarks..."
	@go test -bench=. -benchmem ./...

lint: ## Run linter
	@echo "Running golangci-lint..."
	@golangci-lint run --timeout 5m

fmt: ## Format code
	@echo "Formatting code..."
	@go fmt ./...
	@gofmt -s -w .

clean: ## Clean build artifacts
	@echo "Cleaning..."
	@rm -rf bin/ tmp/ coverage.out coverage.html
	@go clean

dev: ## Start development server with hot reload
	@echo "Starting development server..."
	@$(shell go env GOPATH)/bin/air -c .air.toml || (echo "Air not found. Installing..." && make deps && $(shell go env GOPATH)/bin/air -c .air.toml)

run: build ## Build and run the proxy
	@./bin/$(BINARY_NAME)

run-mock: build ## Build and run the mock OpenAI server
	@./bin/$(MOCK_BINARY)

docker-build: ## Build Docker image
	@echo "Building Docker image..."
	@docker build -t $(DOCKER_IMAGE):$(VERSION) -t $(DOCKER_IMAGE):latest .

docker-build-dev: ## Build development Docker image
	@docker build -f deployments/docker/Dockerfile.dev -t $(DOCKER_IMAGE):dev .

docker-push: ## Push Docker image
	@echo "Pushing Docker image..."
	@docker push $(DOCKER_IMAGE):$(VERSION)
	@docker push $(DOCKER_IMAGE):latest

docker-up: ## Start all services with Docker Compose
	@echo "Starting services..."
	@docker-compose -f deployments/docker-compose.yaml up -d

docker-down: ## Stop all services
	@echo "Stopping services..."
	@docker-compose -f deployments/docker-compose.yaml down

docker-logs: ## View logs
	@docker-compose -f deployments/docker-compose.yaml logs -f

setup: ## First-time development setup
	@echo "Setting up development environment..."
	@chmod +x scripts/*.sh
	@./scripts/setup.sh

setup-local: ## Setup for local development (uses local ClickHouse)
	@echo "Setting up local development environment..."
	@chmod +x scripts/*.sh
	@./scripts/local_setup.sh

setup-local-only: ## Setup with ALL local services (no Docker at all)
	@echo "Setting up fully local environment (no Docker)..."
	@chmod +x scripts/*.sh
	@./scripts/local_only_setup.sh

migrate-up: ## Run database migrations
	@echo "Running migrations..."
	@./scripts/migrate.sh up

migrate-clickhouse-local: ## Run ClickHouse migrations (local only)
	@echo "Running ClickHouse migrations on local instance..."
	@./scripts/local_clickhouse_migrate.sh

migrate-down: ## Rollback database migrations
	@echo "Rolling back migrations..."
	@./scripts/migrate.sh down

seed: ## Seed database with test data
	@echo "Seeding database..."
	@./scripts/seed.sh

deps: ## Install development tools
	@echo "Installing development tools..."
	@go install github.com/air-verse/air@latest
	@go install github.com/golangci/golangci-lint/cmd/golangci-lint@latest

tidy: ## Tidy go.mod
	@go mod tidy

vendor: ## Vendor dependencies
	@go mod vendor

.DEFAULT_GOAL := help
