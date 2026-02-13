# Preto Proxy — Requirements Document

**Product:** Preto.ai
**Repository:** `preto-proxy`
**Version:** 1.0 (Phase 1 — MVP)
**Last Updated:** February 13, 2026
**Author:** Preto Engineering

---

## Table of Contents

1. [Overview](#1-overview)
2. [Architecture](#2-architecture)
3. [Functional Requirements](#3-functional-requirements)
4. [Non-Functional Requirements](#4-non-functional-requirements)
5. [API Contract](#5-api-contract)
6. [Data Models & Database Schema](#6-data-models--database-schema)
7. [Business Rules](#7-business-rules)
8. [Error Handling](#8-error-handling)
9. [Future Scope](#9-future-scope)

---

## 1. Overview

### 1.1 Purpose

The `preto-proxy` service is a transparent, high-performance proxy gateway that sits between customer applications and LLM API providers (OpenAI in Phase 1). It intercepts every LLM API request, logs metadata and telemetry data, calculates costs, and forwards requests/responses with zero modification.

### 1.2 Core Principle

> The proxy is **purely observational** — it logs and forwards. It must never modify the request body or response body. The customer's application should behave identically whether or not the proxy is in the path.

### 1.3 Integration Model

```
Customer App → Preto Proxy → OpenAI API → Response back through Preto Proxy → Customer App
```

The customer integrates by replacing their base URL:

- **Before:** `https://api.openai.com/v1`
- **After:** `https://proxy.preto.ai/v1/openai`

Zero code logic changes required. Only the base URL changes.

### 1.4 Scope — Phase 1

| In Scope | Out of Scope |
|---|---|
| OpenAI API proxying | Anthropic, Google, Cohere, Mistral |
| Request metadata logging | Smart model routing / auto-optimization |
| Cost calculation | Request caching |
| Streaming (SSE) support | Rate limiting on behalf of customers |
| Prompt hashing | Prompt rewriting or modification |
| Custom tag capture | Multi-region deployment |

---

## 2. Architecture

### 2.1 High-Level Data Flow

```
┌──────────────┐         ┌──────────────┐         ┌──────────────┐
│  Customer    │  HTTPS  │  Preto       │  HTTPS  │  OpenAI      │
│  Application ├────────►│  Proxy       ├────────►│  API         │
│              │◄────────┤  Service     │◄────────┤              │
└──────────────┘         └──────┬───────┘         └──────────────┘
                                │
                          (async, non-blocking)
                                │
                         ┌──────▼───────┐
                         │  ClickHouse  │
                         │  (via preto  │
                         │   -api or    │
                         │   direct)    │
                         └──────────────┘
```

### 2.2 Service Responsibilities

| Responsibility | Description |
|---|---|
| **Request forwarding** | Byte-for-byte transparent forwarding to OpenAI |
| **Authentication** | Validate Preto API key (`X-Preto-Key`), resolve workspace |
| **OpenAI key resolution** | Pass-through customer's key OR inject stored key |
| **Metadata extraction** | Extract model, tokens, costs, latency, custom tags |
| **Async logging** | Non-blocking write of request metadata to data store |
| **Streaming relay** | Forward SSE chunks in real-time with zero buffering |
| **Cost calculation** | Calculate `cost_usd` using internal pricing table |
| **Request ID assignment** | Generate and return `X-Preto-Request-Id` header |

### 2.3 Tech Stack

| Component | Technology |
|---|---|
| Language | Python (FastAPI) or Go |
| HTTP Server | Uvicorn (Python) or net/http (Go) |
| Async Queue | In-process async (Python asyncio) or goroutines |
| Database Client | ClickHouse native client |
| Deployment | Docker container, Kubernetes-ready |
| TLS | Terminated at load balancer (Nginx/Cloudflare) |

---

## 3. Functional Requirements

### 3.1 Request Forwarding (US-3.1)

#### FR-3.1.1: URL Mapping

All requests to the proxy are mapped to the upstream OpenAI API:

| Proxy URL | Upstream URL |
|---|---|
| `https://proxy.preto.ai/v1/openai/*` | `https://api.openai.com/v1/*` |

Supported OpenAI endpoints (Phase 1):

- `/chat/completions`
- `/completions`
- `/embeddings`
- `/audio/*`
- `/images/*`
- `/moderations`

Any path under `/v1/openai/` is forwarded. The proxy does not validate whether the endpoint exists on OpenAI's side — it forwards and lets OpenAI respond.

#### FR-3.1.2: Transparent Forwarding

- Request body forwarded to OpenAI **byte-for-byte**. No parsing, no modification.
- Response body returned to caller **byte-for-byte**. No parsing, no modification.
- All OpenAI response headers forwarded to caller as-is.
- The proxy adds **only** the `X-Preto-Request-Id` header to the response.

#### FR-3.1.3: Streaming Support (SSE)

When the request body contains `"stream": true`:

- Forward Server-Sent Event (SSE) chunks from OpenAI to the caller in **real-time**.
- No additional buffering — each chunk forwarded as received.
- After the stream completes, extract token counts from the final `[DONE]` chunk or the accumulated `usage` object.
- Log the complete request metadata asynchronously after stream completion.

#### FR-3.1.4: Error Passthrough

If OpenAI returns an error (HTTP 429, 500, 503, etc.):

- Forward the error response to the caller **unchanged** (status code, headers, body).
- Still log the request with `status: "error"` and the relevant `error_code` and `http_status_code`.

### 3.2 Authentication

#### FR-3.2.1: Preto API Key Validation

Every request to the proxy must include a valid Preto API key:

- **Header:** `X-Preto-Key`
- **Format:** `pk_live_{32_random_chars}` or `pk_test_{32_random_chars}`
- **Validation steps:**
  1. Check header exists → if missing, return `401` with body: `{"error": "Missing X-Preto-Key header"}`
  2. Check format matches `pk_live_*` or `pk_test_*` → if invalid, return `401`
  3. Look up key in database → if not found or revoked, return `401` with body: `{"error": "Invalid or revoked API key"}`
  4. Resolve `workspace_id` and `preto_key_id` from the key record

#### FR-3.2.2: OpenAI Key — Pass-Through Mode

If the incoming request includes an `Authorization: Bearer sk-...` header:

- Forward this header to OpenAI as-is.
- Do not look up any stored key.

#### FR-3.2.3: OpenAI Key — Stored Key Mode

If the incoming request does **not** include an `Authorization` header:

1. Look up the stored OpenAI API key for this workspace.
2. If found → decrypt and inject as `Authorization: Bearer {decrypted_key}` before forwarding to OpenAI.
3. If not found → return `401` with body: `{"error": "No OpenAI API key provided. Include Authorization header or store a key in Settings."}`

### 3.3 Request Logging (US-3.2)

#### FR-3.3.1: Captured Metadata

For every proxied request (successful or failed), capture and store:

| Field | Source | Type |
|---|---|---|
| `preto_request_id` | Generated (UUID v4) | String |
| `timestamp` | System clock (UTC) | DateTime |
| `workspace_id` | Resolved from Preto key | String |
| `preto_key_id` | Resolved from Preto key | String |
| `provider` | Hardcoded `"openai"` (Phase 1) | String |
| `endpoint` | Parsed from request path (e.g., `/chat/completions`) | String |
| `model` | From request body `model` field, or response body | String |
| `input_tokens` | From response `usage.prompt_tokens` | UInt32 |
| `output_tokens` | From response `usage.completion_tokens` | UInt32 |
| `total_tokens` | `input_tokens + output_tokens` | UInt32 |
| `cost_usd` | Calculated per BR-06 | Float64 |
| `latency_ms` | Total round-trip time (proxy receive → proxy respond) | Float64 |
| `status` | `"success"` or `"error"` | String |
| `error_code` | If error: the OpenAI error code (e.g., `rate_limit_exceeded`) | String (nullable) |
| `http_status_code` | HTTP status from OpenAI response | UInt16 |

#### FR-3.3.2: Custom Tags

Capture optional headers sent by the customer:

| Header | Stored As | Default |
|---|---|---|
| `X-Preto-Feature` | `feature_tag` | `null` |
| `X-Preto-User-Id` | `end_user_id` | `null` |
| `X-Preto-Environment` | `environment` | `"production"` |

#### FR-3.3.3: Prompt Logging

Controlled by workspace-level setting (`prompt_logging_enabled`, default: `true`):

- **If ON:** Store the full `messages` array from the request body as `prompt_content`, and the full `response.choices[].message` as `completion_content`.
- **If OFF:** Store only metadata. No prompt or completion text stored.

#### FR-3.3.4: Prompt Hashing

**Always** calculate and store, regardless of prompt logging setting:

- `prompt_hash`: SHA-256 hash of the normalized prompt text (lowercase, whitespace-trimmed, sorted keys if JSON).
- Used for duplicate detection by the recommendation engine.

#### FR-3.3.5: Async Logging

- Logging is **asynchronous** — it must never block the proxy response to the caller.
- If logging fails, the request still succeeds for the caller.
- Failed logs are retried up to **3 times** with exponential backoff (1s, 2s, 4s).
- After 3 failures, the log is dropped and an internal error is logged (to proxy's own stderr/logging system).

### 3.4 Plan Limit Enforcement (US-3.2 AC-6)

#### FR-3.4.1: Overage Behavior

When a workspace has exceeded its monthly request limit (per BR-01/02/03):

- The proxy **still forwards** the request to OpenAI. **Never block** the customer's request.
- The proxy does **NOT** log the request metadata.
- Increment an `untracked_requests` counter for the workspace (stored in Redis or similar).

### 3.5 Response Headers

#### FR-3.5.1: Preto Request ID

Every response from the proxy includes:

```
X-Preto-Request-Id: {uuid_v4}
```

This ID is generated at the start of request processing and is also stored in the log record, allowing customers to correlate proxy logs with their own application logs.

### 3.6 Cost Calculation (BR-06)

#### FR-3.6.1: Pricing Table

The proxy maintains an internal pricing table mapping `(provider, model)` → `(input_price_per_1k_tokens, output_price_per_1k_tokens)`.

#### FR-3.6.2: Calculation Formula

```
cost_usd = (input_tokens / 1000 × input_price) + (output_tokens / 1000 × output_price)
```

#### FR-3.6.3: Pricing Updates

- Pricing table stored in a config file or database table.
- Updated manually when OpenAI changes prices.
- The price used is the price at the **time of request** (not retroactive).

#### FR-3.6.4: Phase 1 Pricing Reference

| Model | Input (per 1K tokens) | Output (per 1K tokens) |
|---|---|---|
| gpt-4 | $0.03 | $0.06 |
| gpt-4-turbo | $0.01 | $0.03 |
| gpt-4o | $0.005 | $0.015 |
| gpt-4o-mini | $0.00015 | $0.0006 |
| gpt-3.5-turbo | $0.0005 | $0.0015 |
| text-embedding-3-small | $0.00002 | N/A |
| text-embedding-3-large | $0.00013 | N/A |

*Note: These prices are illustrative. The actual pricing table must be configurable and kept up-to-date.*

### 3.7 Stored OpenAI API Key (US-3.3)

This feature is exposed via the `preto-api` but the proxy **reads** stored keys:

- Stored keys are encrypted at rest using **AES-256** (BR-12).
- The proxy decrypts stored keys at request time to inject into outgoing requests.
- One stored key per provider per workspace (Phase 1).

---

## 4. Non-Functional Requirements

### 4.1 Performance

| Metric | Requirement | Target |
|---|---|---|
| **Added latency (p99)** | < 100ms | < 50ms p95 (BR-10) |
| **Throughput per workspace** | 1,000 requests/second | (BR-16) |
| **Data freshness** | Logged data queryable within 60 seconds | (BR-17) |
| **Streaming first-byte** | No additional delay beyond OpenAI's TTFB | — |

### 4.2 Reliability

| Requirement | Detail |
|---|---|
| **Availability** | 99.9% uptime SLA (excludes planned maintenance) |
| **Graceful degradation** | If logging subsystem fails, proxy continues forwarding. Customer requests are never blocked. |
| **Retry logic** | Failed log writes retried 3x with exponential backoff |
| **Health check** | `/health` endpoint returning 200 if proxy can reach OpenAI and database |
| **Circuit breaker** | If ClickHouse is unreachable for >30s, disable logging temporarily and resume when available |

### 4.3 Security

| Requirement | Detail |
|---|---|
| **TLS** | All traffic encrypted via TLS 1.2+. TLS terminated at load balancer. |
| **API key encryption** | Stored OpenAI keys encrypted at rest using AES-256 (BR-12) |
| **Preto key hashing** | Preto API keys stored as bcrypt hashes in database. Full key shown only once at creation. |
| **No logging of secrets** | Never log `Authorization` headers, OpenAI API keys, or Preto API keys in plaintext. |
| **Header sanitization** | Strip `X-Preto-Key` before forwarding to OpenAI. Do not forward internal headers upstream. |
| **Input validation** | Validate `X-Preto-Key` format before any database lookup to prevent injection. |
| **Rate limiting** | Proxy endpoint rate limited to 1,000 requests/second per workspace (BR-16). Return `429` if exceeded. |

### 4.4 Scalability

| Requirement | Detail |
|---|---|
| **Horizontal scaling** | Proxy is stateless — scale by adding instances behind load balancer |
| **Connection pooling** | Maintain connection pools to both OpenAI API and ClickHouse |
| **Async writes** | All logging is async and non-blocking |
| **Backpressure** | If the internal logging queue exceeds threshold (e.g., 10K pending writes), start dropping oldest unwritten logs and emit a metric |

### 4.5 Observability (Self-Monitoring)

The proxy service itself must be observable:

| Signal | Detail |
|---|---|
| **Metrics** | Request count, latency histogram, error rate, logging queue depth, OpenAI response time, active connections |
| **Logs** | Structured JSON logs (timestamp, level, request_id, workspace_id, message) |
| **Health endpoint** | `GET /health` → `{"status": "ok", "openai_reachable": true, "db_reachable": true}` |
| **Readiness endpoint** | `GET /ready` → 200 when service is ready to accept traffic |

---

## 5. API Contract

### 5.1 Proxy Endpoints

#### 5.1.1 Proxied Requests

```
ANY /v1/openai/{path:path}
```

- **Method:** Any HTTP method (GET, POST, etc.) — forwarded as-is
- **Request Headers (Required):**
  - `X-Preto-Key: pk_live_{key}` — Preto authentication
- **Request Headers (Optional):**
  - `Authorization: Bearer sk-{key}` — OpenAI API key (pass-through)
  - `X-Preto-Feature: {string}` — Feature tag for cost attribution
  - `X-Preto-User-Id: {string}` — End user ID for per-user cost tracking
  - `X-Preto-Environment: {string}` — Environment tag (default: `"production"`)
- **Request Body:** Forwarded byte-for-byte to OpenAI
- **Response:** OpenAI's response byte-for-byte, plus `X-Preto-Request-Id` header

#### 5.1.2 Example — Chat Completion

**Request:**
```http
POST /v1/openai/chat/completions HTTP/1.1
Host: proxy.preto.ai
X-Preto-Key: pk_live_a3f8c91b2d4e7f0123456789abcdef01
Authorization: Bearer sk-abc123...
X-Preto-Feature: chat-assistant
X-Preto-User-Id: user_42
X-Preto-Environment: production
Content-Type: application/json

{
  "model": "gpt-4",
  "messages": [{"role": "user", "content": "Hello!"}]
}
```

**Response:**
```http
HTTP/1.1 200 OK
X-Preto-Request-Id: 550e8400-e29b-41d4-a716-446655440000
Content-Type: application/json

{
  "id": "chatcmpl-abc123",
  "choices": [...],
  "usage": {
    "prompt_tokens": 10,
    "completion_tokens": 25,
    "total_tokens": 35
  }
}
```

### 5.2 Proxy Error Responses

These are errors from the proxy itself (not forwarded OpenAI errors):

| Status | Condition | Body |
|---|---|---|
| `401` | Missing `X-Preto-Key` header | `{"error": "Missing X-Preto-Key header", "code": "missing_key"}` |
| `401` | Invalid or revoked key | `{"error": "Invalid or revoked API key", "code": "invalid_key"}` |
| `401` | No OpenAI key (pass-through or stored) | `{"error": "No OpenAI API key provided. Include Authorization header or store a key in Settings.", "code": "no_provider_key"}` |
| `429` | Workspace rate limit exceeded | `{"error": "Rate limit exceeded. Max 1000 req/s per workspace.", "code": "rate_limited"}` |
| `502` | OpenAI unreachable | `{"error": "Upstream provider unreachable", "code": "upstream_error"}` |
| `504` | OpenAI timeout | `{"error": "Upstream provider timeout", "code": "upstream_timeout"}` |

### 5.3 Health & Readiness Endpoints

#### `GET /health`

```json
{
  "status": "ok",
  "version": "1.0.0",
  "uptime_seconds": 86400,
  "checks": {
    "openai_reachable": true,
    "database_reachable": true,
    "logging_queue_depth": 42
  }
}
```

#### `GET /ready`

Returns `200 OK` when the service is fully initialized and ready to accept traffic. Returns `503` during startup or if critical dependencies are unavailable.

---

## 6. Data Models & Database Schema

### 6.1 ClickHouse — `llm_requests` Table

This is the primary table where all proxied request metadata is stored.

```sql
CREATE TABLE llm_requests (
    -- Identity
    preto_request_id    String,
    timestamp           DateTime64(3),
    workspace_id        String,
    preto_key_id        String,

    -- Provider & Endpoint
    provider            LowCardinality(String),
    endpoint            LowCardinality(String),
    model               LowCardinality(String),

    -- Token Metrics
    input_tokens        UInt32      DEFAULT 0,
    output_tokens       UInt32      DEFAULT 0,
    total_tokens        UInt32      DEFAULT 0,

    -- Cost
    cost_usd            Float64     DEFAULT 0.0,

    -- Performance
    latency_ms          Float64     DEFAULT 0.0,

    -- Status
    status              LowCardinality(String),
    error_code          Nullable(String),
    http_status_code    UInt16      DEFAULT 200,

    -- Custom Tags
    feature_tag         Nullable(String),
    end_user_id         Nullable(String),
    environment         LowCardinality(String) DEFAULT 'production',

    -- Prompt Data
    prompt_hash         String,
    prompt_content      Nullable(String),
    completion_content  Nullable(String),

    -- Indexes
    INDEX idx_timestamp     timestamp       TYPE minmax GRANULARITY 8192,
    INDEX idx_workspace     workspace_id    TYPE set(1000) GRANULARITY 4,
    INDEX idx_model         model           TYPE set(100) GRANULARITY 4,
    INDEX idx_feature       feature_tag     TYPE set(1000) GRANULARITY 4,
    INDEX idx_prompt_hash   prompt_hash     TYPE bloom_filter(0.01) GRANULARITY 4,
    INDEX idx_status        status          TYPE set(10) GRANULARITY 4
)
ENGINE = MergeTree()
PARTITION BY toYYYYMM(timestamp)
ORDER BY (workspace_id, timestamp, model)
TTL timestamp + INTERVAL 400 DAY
SETTINGS index_granularity = 8192;
```

### 6.2 ClickHouse — `llm_metrics_hourly` (Materialized View)

Pre-aggregated hourly metrics for fast dashboard queries:

```sql
CREATE MATERIALIZED VIEW llm_metrics_hourly
ENGINE = SummingMergeTree()
PARTITION BY toYYYYMM(hour)
ORDER BY (workspace_id, hour, provider, model, feature_tag, environment)
AS SELECT
    workspace_id,
    toStartOfHour(timestamp)        AS hour,
    provider,
    model,
    feature_tag,
    environment,

    count()                          AS total_requests,
    sum(input_tokens)                AS total_input_tokens,
    sum(output_tokens)               AS total_output_tokens,
    sum(total_tokens)                AS total_tokens,
    sum(cost_usd)                    AS total_cost,

    avg(latency_ms)                  AS avg_latency,
    quantile(0.95)(latency_ms)       AS p95_latency,
    quantile(0.99)(latency_ms)       AS p99_latency,

    countIf(status = 'error')        AS error_count
FROM llm_requests
GROUP BY
    workspace_id, hour, provider, model, feature_tag, environment;
```

### 6.3 PostgreSQL — `preto_api_keys` Table

Managed by `preto-api`, read by `preto-proxy` for authentication:

```sql
CREATE TABLE preto_api_keys (
    id              UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    workspace_id    UUID NOT NULL REFERENCES workspaces(id),
    key_hash        VARCHAR(255) NOT NULL,
    key_prefix      VARCHAR(20) NOT NULL,
    key_suffix      VARCHAR(10) NOT NULL,
    name            VARCHAR(100) NOT NULL,
    status          VARCHAR(20) DEFAULT 'active',
    created_at      TIMESTAMPTZ DEFAULT NOW(),
    last_used_at    TIMESTAMPTZ,
    revoked_at      TIMESTAMPTZ
);
```

### 6.4 PostgreSQL — `stored_provider_keys` Table

Managed by `preto-api`, read by `preto-proxy` for key injection:

```sql
CREATE TABLE stored_provider_keys (
    id              UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    workspace_id    UUID NOT NULL REFERENCES workspaces(id),
    provider        VARCHAR(50) NOT NULL,
    encrypted_key   BYTEA NOT NULL,
    key_prefix      VARCHAR(20) NOT NULL,
    key_suffix      VARCHAR(10) NOT NULL,
    is_valid        BOOLEAN DEFAULT true,
    created_at      TIMESTAMPTZ DEFAULT NOW(),
    updated_at      TIMESTAMPTZ DEFAULT NOW(),
    UNIQUE(workspace_id, provider)
);
```

### 6.5 Redis — Ephemeral Counters

| Key Pattern | Purpose | TTL |
|---|---|---|
| `ws:{workspace_id}:monthly_requests:{YYYY-MM}` | Monthly request count for plan limit checks | 35 days |
| `ws:{workspace_id}:untracked:{YYYY-MM}` | Untracked requests counter (over-limit) | 35 days |
| `ws:{workspace_id}:rate_limit` | Sliding window rate limiter (1000 req/s) | Rolling |
| `key:{key_hash}:valid` | Cached key validity (avoid DB lookup every request) | 5 minutes |

---

## 7. Business Rules

These are the global business rules that directly affect proxy behavior:

| ID | Rule | Proxy Impact |
|---|---|---|
| **BR-01** | Free: 10K requests/month | Check counter before logging |
| **BR-02** | Pro: 250K requests/month | Check counter before logging |
| **BR-03** | Business: 2M requests/month | Check counter before logging |
| **BR-04** | Overage: proxy forwards but stops logging | Never block customer requests |
| **BR-06** | Cost calculation using OpenAI pricing | Calculate `cost_usd` per request |
| **BR-10** | Proxy latency < 100ms p99 | Critical performance SLA |
| **BR-11** | Proxy never modifies request/response body | Core transparency guarantee |
| **BR-12** | API keys encrypted at rest (AES-256) | Decrypt stored keys at runtime |
| **BR-15** | Prompt logging ON by default | Check workspace setting per request |
| **BR-16** | Proxy rate limit: 1,000 req/s per workspace | Enforce via sliding window |
| **BR-17** | Data queryable within 60 seconds | Async logging latency budget |
| **BR-18** | Every request gets a UUID (`X-Preto-Request-Id`) | Generate and return in header |

---

## 8. Error Handling

### 8.1 Error Classification

| Category | Example | Proxy Behavior |
|---|---|---|
| **Auth errors** | Missing/invalid Preto key | Return 401, do not forward to OpenAI |
| **Provider key errors** | No OpenAI key available | Return 401, do not forward |
| **Upstream errors** | OpenAI returns 429/500/503 | Forward error to caller as-is, log with error status |
| **Upstream timeout** | OpenAI doesn't respond within 120s | Return 504, log with error status |
| **Upstream unreachable** | DNS failure, connection refused | Return 502, log with error status |
| **Logging failures** | ClickHouse write fails | Retry 3x, then drop. Never block request. |
| **Internal errors** | Proxy crashes, OOM | Return 500, restart via orchestrator |

### 8.2 Timeout Configuration

| Timeout | Value | Notes |
|---|---|---|
| OpenAI connection timeout | 10 seconds | Time to establish TCP connection |
| OpenAI read timeout (non-streaming) | 120 seconds | Max time for full response |
| OpenAI read timeout (streaming) | 300 seconds | Streams can run longer |
| Client request body read | 30 seconds | Time to receive full request body |

---

## 9. Future Scope

These items are explicitly **out of scope** for Phase 1 but planned:

| Feature | Phase | Description |
|---|---|---|
| **Anthropic provider** | 1B | `proxy.preto.ai/v1/anthropic/*` → `api.anthropic.com/v1/*` |
| **Google Vertex AI** | 2 | Google AI provider support |
| **Request caching** | 2 | Semantic caching based on `prompt_hash` |
| **Smart model routing** | 2 | Route requests to optimal model based on complexity |
| **Automatic retry** | 2 | Intelligent retry with fallback models on rate limits |
| **Multi-region** | 3 | Deploy proxy in US, EU, APAC for lower latency |
| **WebSocket support** | 3 | Real-time streaming beyond SSE |
| **Self-hosted deployment** | 2 | Docker Compose + Helm charts for self-hosting |

---

*End of preto-proxy requirements.*
