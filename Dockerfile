# Multi-stage build for production

# Build stage
FROM golang:1.25-alpine AS builder

# Install build dependencies
RUN apk add --no-cache git make

WORKDIR /app

# Copy go mod files
COPY go.mod go.sum ./
RUN go mod download

# Copy source code
COPY . .

# Build binaries
RUN CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -ldflags="-w -s" -o /bin/preto-proxy ./cmd/proxy
RUN CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -ldflags="-w -s" -o /bin/mock-openai ./cmd/mock-openai

# Runtime stage
FROM gcr.io/distroless/static-debian11:nonroot

WORKDIR /app

# Copy binaries from builder
COPY --from=builder /bin/preto-proxy /app/preto-proxy

# Copy config files
COPY --from=builder /app/configs /app/configs

USER nonroot:nonroot

EXPOSE 8080 9090

ENTRYPOINT ["/app/preto-proxy"]
