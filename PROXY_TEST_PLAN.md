# Preto Proxy — Comprehensive Test Plan

**Document:** `PROXY_TEST_PLAN.md`
**Repository:** `preto-proxy`
**Version:** 1.0
**Date:** 2026-03-18
**Status:** Active — Single source of truth for all test implementation

---

## Table of Contents

1. [Overview](#1-overview)
2. [Test Infrastructure](#2-test-infrastructure)
3. [Unit Tests](#3-unit-tests)
4. [Integration Tests](#4-integration-tests)
5. [Load Tests (k6)](#5-load-tests-k6)
6. [Go Benchmarks](#6-go-benchmarks)
7. [Test Data & Fixtures](#7-test-data--fixtures)
8. [CI/CD Integration](#8-cicd-integration)
9. [Traceability Matrix](#9-traceability-matrix)

---

## 1. Overview

### 1.1 Purpose

This document is the single source of truth for all test design and implementation in `preto-proxy`. Every test case traces to an Acceptance Criterion (AC) or Business Rule (BR). No Go code is written unless a corresponding row appears in the [Traceability Matrix](#9-traceability-matrix).

### 1.2 Scope

| Layer | Tool | Location |
|---|---|---|
| Unit | stdlib `testing` + `testify` | `internal/*/` |
| Integration | `testcontainers-go` + `httptest` | `tests/integration/` |
| Load | k6 | `tests/load/k6/` |
| Benchmarks | stdlib `testing.B` | alongside unit tests |

### 1.3 Acceptance Criteria Reference

**US-3.1 — Request Forwarding & Authentication**

| AC ID | Description | Source |
|---|---|---|
| US-3.1 AC-1 | URL rewriting: `/v1/openai/*` → OpenAI `/v1/*` | FR-3.1.1 |
| US-3.1 AC-2 | Transparent forwarding — request/response byte-for-byte unchanged (one exception: `stream_options` injection) | FR-3.1.2, BR-11 |
| US-3.1 AC-3 | Streaming SSE — chunks forwarded in real-time; token usage extracted from final chunk | FR-3.1.3 |
| US-3.1 AC-4 | Error passthrough — upstream errors forwarded unchanged; still logged with `status:"error"` | FR-3.1.4 |
| US-3.1 AC-5 | `X-Preto-Request-Id` UUID v4 added to every response | FR-3.5.1, BR-18 |
| US-3.1 AC-6 | `X-Preto-Key` required; format validated with regex BEFORE DB lookup; missing/invalid → 401 | FR-3.2.1 |
| US-3.1 AC-7 | Pass-through mode: customer `Authorization` header forwarded as-is; no stored key lookup | FR-3.2.2 |
| US-3.1 AC-8 | Stored key mode: workspace key decrypted and injected as `Authorization: Bearer {key}` | FR-3.2.3 |
| US-3.1 AC-9 | Rate limit enforced: 1,000 req/s per workspace → `429` | FR-3.2, BR-16 |

**US-3.2 — Request Logging**

| AC ID | Description | Source |
|---|---|---|
| US-3.2 AC-1 | All 16 metadata fields captured and written to ClickHouse `llm_requests` | FR-3.3.1 |
| US-3.2 AC-2 | Custom tags (`X-Preto-Feature`, `X-Preto-User-Id`, `X-Preto-Environment`) captured | FR-3.3.2 |
| US-3.2 AC-3 | Prompt logging toggle: content stored when ON; NULL when OFF; hash **always** stored | FR-3.3.3, BR-15 |
| US-3.2 AC-4 | SHA-256 prompt hash calculated and stored regardless of logging toggle | FR-3.3.4 |
| US-3.2 AC-5 | Logging is async — never blocks proxy response; failed logs retried 3× then dropped | FR-3.3.5 |
| US-3.2 AC-6 | Plan limit: request still forwarded; logging skipped; `untracked:{id}:{YYYY-MM}` incremented | FR-3.4.1, BR-04 |

### 1.4 Business Rules Coverage

| BR | Description | Test Sections |
|---|---|---|
| BR-01 | Free plan: 10,000 req/month | §3.11, §4.4 |
| BR-02 | Pro plan: 250,000 req/month | §3.11, §4.4 |
| BR-03 | Business plan: 2,000,000 req/month | §3.11, §4.4 |
| BR-04 | Overage: forward but skip logging + untracked counter | §3.11, §4.4 |
| BR-06 | Cost = (input/1000 × input_price) + (output/1000 × output_price) | §3.9, §4.3 |
| BR-10 | Proxy added latency < 100ms p99 | §5, §6 |
| BR-11 | Proxy never modifies request/response body (one exception: `stream_options`) | §3.4, §4.2 |
| BR-12 | Stored API keys encrypted at rest (AES-256-GCM) | §3.13 |
| BR-15 | Prompt logging ON by default | §3.8 |
| BR-16 | Rate limit: 1,000 req/s per workspace → 429 | §3.6, §4.5 |
| BR-17 | Logged data queryable within 60 seconds | §4.3 |
| BR-18 | Every response includes `X-Preto-Request-Id` (UUID v4) | §3.3, §4.1 |

### 1.5 Gap Analysis — Dedicated Test Coverage

The following 8 implementation gaps have explicit dedicated test sections:

| Gap | Description | Section |
|---|---|---|
| Gap-1 | `stream_options` injection (the ONE exception to no-body-modification) | §3.4, §4.2 |
| Gap-2 | Prompt logging toggle (ON → store; OFF → NULL; hash always stored) | §3.8 |
| Gap-3 | Untracked requests counter (`untracked:{id}:{YYYY-MM}` in Redis) | §3.11 |
| Gap-4 | `last_used_at` async update (fire-and-forget, must not block latency) | §3.12 |
| Gap-5 | Key format regex BEFORE DB lookup (prevents unnecessary DB round-trips) | §3.5 |
| Gap-6 | Error response logging (OpenAI errors still logged with `status:"error"`) | §3.7, §4.2 |
| Gap-7 | Model name normalization (request model for pricing; response model for storage) | §3.9, §3.10 |
| Gap-8 | Circuit breaker: Closed → Open → Half-Open on ClickHouse failure >30s | §3.14 |

---

## 2. Test Infrastructure

### 2.1 Go Modules — Required Additions

Before implementing any tests, add the following to `go.mod`:

```bash
go get github.com/stretchr/testify@v1.9.0
go get github.com/testcontainers/testcontainers-go@v0.33.0
go get github.com/testcontainers/testcontainers-go/modules/clickhouse@v0.33.0
go get github.com/testcontainers/testcontainers-go/modules/postgres@v0.33.0
go get github.com/testcontainers/testcontainers-go/modules/redis@v0.33.0
```

Expected `go.mod` additions:

```
require (
    github.com/stretchr/testify v1.9.0
    github.com/testcontainers/testcontainers-go v0.33.0
    github.com/testcontainers/testcontainers-go/modules/clickhouse v0.33.0
    github.com/testcontainers/testcontainers-go/modules/postgres v0.33.0
    github.com/testcontainers/testcontainers-go/modules/redis v0.33.0
)
```

> **Note:** `testify` replaces manual `t.Fatal(...)` error checking with `assert.*`/`require.*`. `testcontainers-go` replaces the need for pre-running external databases in CI.

### 2.2 Mock OpenAI Server

The existing `cmd/mock-openai/main.go` is used for integration tests. It runs on port 8081 (configurable via `PORT` env var) and supports:

- `POST /v1/chat/completions` — non-streaming and streaming responses
- `POST /v1/embeddings` — mock embeddings

**Test Helper: `tests/helpers/mock_openai.go`**

```go
// StartMockOpenAI starts the mock server on a random port and returns the URL.
// Registers t.Cleanup to shut it down after the test.
func StartMockOpenAI(t *testing.T) string

// StartMockOpenAIWithErrors starts a mock server configured to return
// error responses (e.g., 429, 500).
func StartMockOpenAIWithErrors(t *testing.T, statusCode int, body string) string

// StartMockOpenAIStreaming starts a mock server that always streams.
func StartMockOpenAIStreaming(t *testing.T, chunks []string) string
```

**Mock Server Behavior Contract:**

| Scenario | Request | Response |
|---|---|---|
| Normal chat | `POST /v1/chat/completions`, `"stream": false` | 200, `prompt_tokens: 50`, `completion_tokens: 10` |
| Streaming chat | `POST /v1/chat/completions`, `"stream": true` | 200, SSE chunks, final usage chunk |
| Embeddings | `POST /v1/embeddings` | 200, `prompt_tokens: 8`, `completion_tokens: 0` |
| Rate limit | Any (configured) | 429, `{"error": {"type": "rate_limit_exceeded"}}` |
| Server error | Any (configured) | 500, `{"error": {"type": "server_error"}}` |

### 2.3 Testcontainers Setup

**File: `tests/helpers/containers.go`**

```go
// TestContainers holds all running test containers.
type TestContainers struct {
    ClickHouse *clickhouse.ClickHouseContainer
    Postgres   *postgres.PostgresContainer
    Redis      *redis.RedisContainer
    CHDSN      string
    PGDSN      string
    RedisAddr  string
}

// StartContainers starts all required containers.
// Uses t.Cleanup to terminate them after the test.
// Applies migrations automatically.
func StartContainers(t *testing.T) *TestContainers

// StartClickHouseOnly starts only ClickHouse (for logging-focused tests).
func StartClickHouseOnly(t *testing.T) *clickhouse.ClickHouseContainer

// StartRedisOnly starts only Redis (for rate limit / plan limit tests).
func StartRedisOnly(t *testing.T) *redis.RedisContainer
```

**Container Configuration:**

| Container | Image | Init SQL |
|---|---|---|
| ClickHouse | `clickhouse/clickhouse-server:24.3` | `migrations/clickhouse/001_create_llm_requests.sql`, `002_create_metrics_hourly.sql` |
| PostgreSQL | `postgres:16-alpine` | `migrations/postgres/001_create_preto_api_keys.sql`, `002_create_stored_provider_keys.sql` |
| Redis | `redis:7-alpine` | None |

### 2.4 Fixtures

All fixture files live in `tests/testdata/`. See §7 for exact file content.

| File | Used By |
|---|---|
| `valid_chat_request.json` | §3, §4 |
| `valid_chat_request_stream.json` | §3.4, §4.2 |
| `valid_embeddings_request.json` | §3.9 |
| `mock_chat_response.json` | §3.7, §4.3 |
| `mock_chat_response_error.json` | §3.7, §4.2 |
| `mock_stream_chunks.txt` | §3.4, §4.2 |
| `anthropic_chat_request.json` | §3.2 |
| `anthropic_chat_response.json` | §3.2 |
| `pricing_table_test.yaml` | §3.9 |
| `key_store_seed.sql` | §3.12, §4.1 |

### 2.5 Test Helper Functions

**File: `tests/helpers/proxy.go`**

```go
// BuildProxyRequest builds an *http.Request with all required headers.
// pretoKey defaults to "pk_live_testkey00000000000000000001" if empty.
func BuildProxyRequest(t *testing.T, method, path, pretoKey string, body io.Reader) *http.Request

// MustReadBody reads and closes the body, calling t.Fatal on error.
func MustReadBody(t *testing.T, r io.ReadCloser) []byte

// MustParseJSON parses JSON body into dst, calling t.Fatal on error.
func MustParseJSON(t *testing.T, data []byte, dst interface{})

// AssertNoPretoHeaders asserts X-Preto-Key and Authorization are absent.
func AssertNoPretoHeaders(t *testing.T, req *http.Request)

// AssertUUIDv4 asserts that s is a valid UUID v4.
func AssertUUIDv4(t *testing.T, s string)
```

---

## 3. Unit Tests

### 3.1 Package: `internal/config`

**File:** `internal/config/config_test.go`

#### UT-CFG-1: `TestConfig_LoadDefaults`
- **AC:** Infrastructure baseline
- **Setup:** Call `Load()` with no config file present; rely on env vars only.
- **Expected:**
  - `cfg.Server.Port == 8888`
  - `cfg.Server.ReadTimeout == 30 * time.Second`
  - `cfg.Server.WriteTimeout == 120 * time.Second`
  - `cfg.Proxy.UpstreamTimeout == 120 * time.Second`
  - `cfg.Proxy.StreamTimeout == 300 * time.Second`
  - `cfg.Logging.QueueSize == 10000`
  - `cfg.RateLimit.RequestsPerSecond == 1000`

#### UT-CFG-2: `TestConfig_EnvVarOverride`
- **AC:** Infrastructure baseline
- **Setup:** Set `PROXY_SERVER_PORT=9999` before calling `Load()`.
- **Expected:** `cfg.Server.Port == 9999`

#### UT-CFG-3: `TestConfig_MissingRequiredFields_Error`
- **AC:** Infrastructure baseline
- **Setup:** Provide a config with empty `AESEncryptionKey`.
- **Expected:** `Load()` returns non-nil error containing `"AESEncryptionKey"`.

---

### 3.2 Package: `internal/proxy` — Provider Implementations

#### OpenAI Provider

Tests exist in `openai_provider_test.go` (7 tests). **Extend with:**

**File:** `internal/proxy/openai_provider_test.go`

#### UT-OAI-1: `TestOpenAIProvider_NeedsStreamBodyModification_True`
- **AC:** Gap-1 (stream_options injection)
- **Input:** `provider := NewOpenAIProvider(...)`
- **Expected:** `provider.NeedsStreamBodyModification() == true`

#### UT-OAI-2: `TestOpenAIProvider_ModifyStreamRequestBody_InjectsStreamOptions`
- **AC:** Gap-1, US-3.1 AC-2
- **Input:** `body = {"model":"gpt-4o","messages":[...],"stream":true}`
- **Expected:**
  - Output JSON contains `"stream_options":{"include_usage":true}`
  - All other fields remain identical (byte-level equivalence after re-serialization)
  - Output JSON does NOT contain `X-Preto-Key`

#### UT-OAI-3: `TestOpenAIProvider_ModifyStreamRequestBody_NonStream_Unmodified`
- **AC:** Gap-1, BR-11
- **Input:** `body = {"model":"gpt-4o","messages":[...]}`  (no `"stream"` key)
- **Expected:** Output body identical to input body.

#### UT-OAI-4: `TestOpenAIProvider_ModifyStreamRequestBody_AlreadyHasStreamOptions`
- **AC:** Gap-1 idempotency
- **Input:** `body = {"model":"gpt-4o","stream":true,"stream_options":{"include_usage":true}}`
- **Expected:** Output contains exactly one `stream_options` key; value `include_usage: true`.

#### UT-OAI-5: `TestOpenAIProvider_ExtractUsage_Success`
- **AC:** US-3.2 AC-1
- **Input:** `statusCode=200`, `body` = `mock_chat_response.json`
- **Expected:**
  - `usage.InputTokens == 50`
  - `usage.OutputTokens == 10`
  - `usage.TotalTokens == 60`
  - `usage.Model == "gpt-4o"`

#### UT-OAI-6: `TestOpenAIProvider_ExtractUsage_ErrorResponse`
- **AC:** Gap-6, US-3.1 AC-4
- **Input:** `statusCode=429`, `body` = `mock_chat_response_error.json`
- **Expected:**
  - `usage.InputTokens == 0`
  - `usage.OutputTokens == 0`
  - `usage.TotalTokens == 0`

#### UT-OAI-7: `TestOpenAIProvider_ExtractErrorCode`
- **AC:** Gap-6, US-3.2 AC-1
- **Input:** `statusCode=429`, body `{"error":{"type":"rate_limit_exceeded","message":"..."}}`
- **Expected:** Return value `== "rate_limit_exceeded"`

#### Anthropic Provider

Tests already exist in `anthropic_provider_test.go` (17 tests). **Verify coverage includes:**

- `NeedsStreamBodyModification() == false` ✓ (test exists)
- `InjectRequiredHeaders` adds `anthropic-version` ✓ (test exists)
- `ExtractUsage` from `message_delta` SSE event ✓ (test exists)

---

### 3.3 Package: `internal/proxy` — Response Headers

**File:** `internal/proxy/headers_test.go` (extend existing)

#### UT-HDR-1: `TestAddProxyHeaders_ContainsRequestId` (exists — verify)
- **AC:** US-3.1 AC-5, BR-18
- **Expected:** `X-Preto-Request-Id` header present and is a valid UUID v4.

#### UT-HDR-2: `TestAddProxyHeaders_UUIDUnique`
- **AC:** BR-18
- **Setup:** Call `AddProxyHeaders` twice with different request IDs.
- **Expected:** The two `X-Preto-Request-Id` values are different.

#### UT-HDR-3: `TestAddProxyHeaders_VersionHeader`
- **AC:** US-3.1 AC-5
- **Expected:** `X-Preto-Version` header present and non-empty.

---

### 3.4 Package: `internal/proxy` — Body Modifier (Gap-1)

**File:** `internal/proxy/body_modifier_test.go`

#### UT-BM-1: `TestBodyModifier_InjectStreamOptions_Success`
- **AC:** Gap-1, US-3.1 AC-2
- **Input:** `body = {"model":"gpt-4o","messages":[{"role":"user","content":"hi"}],"stream":true}`
- **Assertion:** `json.Unmarshal(result)["stream_options"]["include_usage"] == true`
- **Assertion:** `json.Unmarshal(result)["model"] == "gpt-4o"` (unchanged)
- **Assertion:** `json.Unmarshal(result)["messages"]` same length as input

#### UT-BM-2: `TestBodyModifier_NoInjection_WhenStreamFalse`
- **AC:** BR-11
- **Input:** `body = {"model":"gpt-4o","messages":[...],"stream":false}`
- **Expected:** Output == Input (byte-for-byte after JSON round-trip)

#### UT-BM-3: `TestBodyModifier_NoInjection_WhenNoStream`
- **AC:** BR-11
- **Input:** `body = {"model":"gpt-4o","messages":[...]}` (no stream key)
- **Expected:** Output == Input

#### UT-BM-4: `TestBodyModifier_InvalidJSON_ReturnsError`
- **Input:** `body = "not json"`
- **Expected:** Returns non-nil error; original body returned as fallback

#### UT-BM-5: `TestBodyModifier_PreservesAllOriginalFields`
- **AC:** BR-11
- **Input:** Full request with `temperature`, `max_tokens`, `top_p`, `presence_penalty`, `frequency_penalty`, `n`, `stop`
- **Expected:** All fields present in output; only `stream_options` is new.

---

### 3.5 Package: `internal/middleware` — Auth (Gap-5)

**File:** `internal/middleware/auth_test.go`

#### UT-AUTH-1: `TestAuth_MissingHeader_Returns401`
- **AC:** US-3.1 AC-6
- **Setup:** HTTP request with no `X-Preto-Key` header.
- **Expected:**
  - Status `401`
  - Body: `{"error":"Missing X-Preto-Key header","code":"missing_key"}`
  - DB lookup NOT called (mock keystore call count == 0)

#### UT-AUTH-2: `TestAuth_InvalidFormat_Returns401_NoDB`
- **AC:** US-3.1 AC-6, Gap-5
- **Input:** `X-Preto-Key: invalid_format`
- **Expected:**
  - Status `401`
  - Body contains `"code":"invalid_key"`
  - DB lookup NOT called (regex check fires before DB) — verified by mock keystore call count == 0

#### UT-AUTH-3: `TestAuth_ValidFormat_DBLookupOccurs`
- **AC:** Gap-5 (positive test)
- **Input:** `X-Preto-Key: pk_live_abcdefghijklmnopqrstuvwxyz123456`
- **Setup:** Mock keystore returns valid workspace context.
- **Expected:** DB lookup IS called (mock call count == 1); request proceeds.

#### UT-AUTH-4: `TestAuth_RevokedKey_Returns401`
- **AC:** US-3.1 AC-6
- **Input:** Valid format key; mock keystore returns `ErrKeyRevoked`.
- **Expected:** Status `401`, body `{"error":"Invalid or revoked API key","code":"invalid_key"}`

#### UT-AUTH-5: `TestAuth_ValidKey_InjectsWorkspaceContext`
- **AC:** US-3.1 AC-6
- **Setup:** Valid key; mock keystore returns `WorkspaceContext{WorkspaceID: 42, APIKeyID: 7}`.
- **Expected:** Next handler receives request with workspace context injected; `WorkspaceID == 42`.

#### UT-AUTH-6: `TestAuth_KeyFormatRegex_LiveKey`
- **AC:** US-3.1 AC-6, Gap-5
- **Valid inputs:**
  - `pk_live_abcdefghijklmnopqrstuvwxyz123456` (32 chars)
  - `pk_test_ABCDEFGHIJKLMNOPQRSTUVWXYZ123456`
- **Invalid inputs:**
  - `pk_live_short` (< 32 chars)
  - `pk_live_toolongkeyname00000000000000000` (> 32 chars)
  - `sk-abcdefghijklmnopqrstuvwxyz123456` (OpenAI key format)
  - `pk_prod_abcdefghijklmnopqrstuvwxyz123456` (wrong environment)
  - `""`
- **Expected:** All valid inputs pass regex; all invalid fail.

#### UT-AUTH-7: `TestAuth_XPretoKey_StrippedFromUpstreamRequest`
- **AC:** US-3.1 AC-7, FR-3.2.2 (header sanitization)
- **Setup:** Use `HeaderSanitizer` in the request pipeline.
- **Expected:** The request forwarded to upstream has no `X-Preto-Key` header.

---

### 3.6 Package: `internal/middleware` — Rate Limiter

**File:** `internal/middleware/ratelimit_test.go`

#### UT-RL-1: `TestRateLimiter_WithinLimit_Passes`
- **AC:** US-3.1 AC-9, BR-16
- **Setup:** Mock Redis; sliding window returns count=500 (under 1000 limit).
- **Expected:** Request proceeds; next handler called.

#### UT-RL-2: `TestRateLimiter_AtLimit_Returns429`
- **AC:** US-3.1 AC-9, BR-16
- **Setup:** Mock Redis; counter returns 1000 (at limit).
- **Expected:**
  - Status `429`
  - Body: `{"error":"Rate limit exceeded. Max 1000 req/s per workspace.","code":"rate_limited"}`

#### UT-RL-3: `TestRateLimiter_ExceededLimit_Returns429`
- **AC:** BR-16
- **Setup:** Counter returns 1001.
- **Expected:** Status `429`.

#### UT-RL-4: `TestRateLimiter_RedisFailure_AllowsRequest`
- **AC:** BR-16 (fail-open on Redis failure)
- **Setup:** Mock Redis returns error on INCR.
- **Expected:** Request proceeds (fail-open behavior); status from next handler.

#### UT-RL-5: `TestRateLimiter_DifferentWorkspaces_IsolatedCounters`
- **AC:** BR-16
- **Setup:** Two requests with `WorkspaceID=1` and `WorkspaceID=2`; workspace 1 is at limit.
- **Expected:** Workspace 1 → 429; Workspace 2 → passes.

---

### 3.7 Package: `internal/middleware` — Request ID

**File:** `internal/middleware/requestid_test.go`

#### UT-RID-1: `TestRequestID_GeneratesUUID`
- **AC:** BR-18
- **Expected:** Every request receives a unique UUID v4 in context.

#### UT-RID-2: `TestRequestID_AddsResponseHeader`
- **AC:** US-3.1 AC-5, BR-18
- **Expected:** Response `X-Preto-Request-Id` matches UUID set in context.

#### UT-RID-3: `TestRequestID_UniqueAcrossRequests`
- **Setup:** Send 100 requests through the middleware.
- **Expected:** All 100 `X-Preto-Request-Id` values are unique (no collisions).

---

### 3.8 Package: `internal/logging` — Hasher

**File:** `internal/logging/hasher_test.go`

#### UT-HASH-1: `TestHashPrompt_Deterministic`
- **AC:** US-3.2 AC-4
- **Input:** Same messages array called twice.
- **Expected:** Both calls return identical SHA-256 hex string.

#### UT-HASH-2: `TestHashPrompt_DifferentInputs_DifferentHashes`
- **AC:** US-3.2 AC-4
- **Input A:** `[{"role":"user","content":"Hello"}]`
- **Input B:** `[{"role":"user","content":"Goodbye"}]`
- **Expected:** Hash A ≠ Hash B.

#### UT-HASH-3: `TestHashPrompt_KnownValue`
- **AC:** US-3.2 AC-4 (regression anchor)
- **Input:** `[{"role":"user","content":"test"}]` (normalized)
- **Expected:** Exact SHA-256 hex = `"<precomputed_value>"` (compute once, fix in test)
  > To compute: `echo -n '[{"content":"test","role":"user"}]' | sha256sum`

#### UT-HASH-4: `TestHashPrompt_WhitespaceNormalization`
- **AC:** FR-3.3.4 (whitespace-trimmed)
- **Input A:** `[{"role":"user","content":"  hello  "}]`
- **Input B:** `[{"role":"user","content":"hello"}]`
- **Note:** Verify whether the implementation trims content or just JSON whitespace; fix test accordingly.

#### UT-HASH-5: `TestHashPrompt_NilInput_ReturnsEmpty`
- **Input:** `nil`
- **Expected:** Returns `""` (empty string; no panic).

#### UT-HASH-6: `TestHashString_KnownValue`
- **Input:** `"hello"`
- **Expected:** `"2cf24dba5fb0a30e26e83b2ac5b9e29e1b161e5c1fa7425e73043362938b9824"`

---

### 3.9 Package: `internal/logging` — Extractor (Gap-2, Gap-6, Gap-7)

**File:** `internal/logging/extractor_test.go`

#### UT-EXT-1: `TestExtractMetadata_SuccessResponse_AllFields`
- **AC:** US-3.2 AC-1
- **Setup:**
  - `reqBody` = `valid_chat_request.json` (model: `"gpt-4o"`)
  - `respBody` = `mock_chat_response.json` (model: `"gpt-4o"`, prompt_tokens: 50, completion_tokens: 10)
  - `resp.StatusCode = 200`
  - `workspaceCtx.WorkspaceID = 42`, `APIKeyID = 7`
- **Expected (exact values):**
  - `metadata.Provider == "openai"`
  - `metadata.HTTPStatus == 200`
  - `metadata.Status == "success"`
  - `metadata.PromptTokens == 50`
  - `metadata.CompletionTokens == 10`
  - `metadata.TotalTokens == 60`
  - `metadata.ModelRequested == "gpt-4o"` (from request body — for pricing)
  - `metadata.ModelUsed == "gpt-4o"` (from response body — for storage)
  - `metadata.WorkspaceID == 42`
  - `metadata.APIKeyID == 7`
  - `metadata.PromptHash != ""`
  - `metadata.LatencyMs >= 0`

#### UT-EXT-2: `TestExtractMetadata_PromptLogging_ON`
- **AC:** US-3.2 AC-3, Gap-2, BR-15
- **Setup:** `workspaceCtx.PromptLoggingEnabled = true`
- **Expected:**
  - `metadata.PromptText != ""` (messages JSON stored)
  - `metadata.CompletionText != ""` (choices content stored)
  - `metadata.PromptHash != ""` (always computed)

#### UT-EXT-3: `TestExtractMetadata_PromptLogging_OFF`
- **AC:** US-3.2 AC-3, Gap-2
- **Setup:** `workspaceCtx.PromptLoggingEnabled = false`
- **Expected:**
  - `metadata.PromptText == ""` (NOT stored)
  - `metadata.CompletionText == ""` (NOT stored)
  - `metadata.PromptHash != ""` (STILL computed — hash always stored)

#### UT-EXT-4: `TestExtractMetadata_ErrorResponse_LoggedWithErrorStatus`
- **AC:** Gap-6, US-3.1 AC-4, US-3.2 AC-1
- **Setup:**
  - `resp.StatusCode = 429`
  - `respBody = {"error":{"type":"rate_limit_exceeded","message":"Too many requests"}}`
- **Expected:**
  - `metadata.Status == "error"`
  - `metadata.ErrorType == "rate_limit_exceeded"`
  - `metadata.ErrorMessage == "Too many requests"`
  - `metadata.HTTPStatus == 429`
  - `metadata.PromptTokens == 0`
  - `metadata.CompletionTokens == 0`

#### UT-EXT-5: `TestExtractMetadata_CustomTags`
- **AC:** US-3.2 AC-2
- **Setup:** Request headers include:
  - `X-Preto-Feature: chat-assistant`
  - `X-Preto-User-Id: user_42`
  - `X-Preto-Environment: staging`
- **Expected:**
  - `metadata.Feature == "chat-assistant"`
  - `metadata.EndUserID == "user_42"`
  - `metadata.Environment == "staging"`

#### UT-EXT-6: `TestExtractMetadata_DefaultEnvironment`
- **AC:** US-3.2 AC-2
- **Setup:** Request has no `X-Preto-Environment` header.
- **Expected:** `metadata.Environment == ""` — note: default `"production"` is set at write time in ClickHouse schema (`DEFAULT 'production'`); the extractor leaves it empty.

#### UT-EXT-7: `TestExtractMetadata_ModelNormalization`
- **AC:** Gap-7
- **Setup:**
  - Request body model: `"gpt-4o-2024-11-20"` (dated variant)
  - Response body model: `"gpt-4o"` (normalized)
- **Expected:**
  - `metadata.ModelRequested == "gpt-4o-2024-11-20"` (raw request model — used for pricing lookup)
  - `metadata.ModelUsed == "gpt-4o"` (from response — stored in ClickHouse)

#### UT-EXT-8: `TestExtractMetadata_StreamingRequest`
- **AC:** US-3.1 AC-3
- **Setup:** Request body contains `"stream": true`.
- **Expected:** `metadata.IsStreaming == true`.

---

### 3.10 Package: `internal/pricing` — Table (Gap-7)

> Existing tests in `table_test.go` (11 tests) already cover basic functionality.
> **Add the following** for Gap-7 and specific cost calculation assertions:

**File:** `internal/pricing/table_test.go`

#### UT-PRICE-1: `TestTable_CalculateCost_KnownValues` (verify exact math)
- **AC:** BR-06
- **Setup:** Model `"gpt-4o"`: input_price = $0.005/1K, output_price = $0.015/1K
- **Input:** `inputTokens=1000`, `outputTokens=500`
- **Expected:** `cost == 0.005 + 0.0075 == 0.0125` (within `1e-9` tolerance)

#### UT-PRICE-2: `TestTable_CalculateCost_GPT4MiniKnownValues`
- **AC:** BR-06
- **Setup:** Model `"gpt-4o-mini"`: input_price = $0.00015/1K, output_price = $0.0006/1K
- **Input:** `inputTokens=10000`, `outputTokens=2000`
- **Expected:** `cost == 0.0015 + 0.0012 == 0.0027`

#### UT-PRICE-3: `TestTable_CalculateCost_EmbeddingModel_ZeroOutput`
- **AC:** BR-06
- **Setup:** Model `"text-embedding-3-small"`: input_price = $0.00002/1K, output_price = $0.0/1K
- **Input:** `inputTokens=500`, `outputTokens=0`
- **Expected:** `cost == 0.00001`

#### UT-PRICE-4: `TestNormalizeModelName_DatedVariants`
- **AC:** Gap-7
- **Input → Expected:**
  - `"gpt-4o-2024-11-20"` → `"gpt-4o"`
  - `"gpt-4-turbo-2024-04-09"` → `"gpt-4-turbo"`
  - `"claude-opus-4-5-20250929"` → `"claude-opus-4-5"`
  - `"claude-3-5-sonnet-20241022"` → `"claude-3-5-sonnet"`
  - `"gpt-4o"` → `"gpt-4o"` (already normalized — no change)
  - `"gpt-4"` → `"gpt-4"` (no date suffix — no change)

---

### 3.11 Package: `internal/planlimits` — Checker (Gap-3)

**File:** `internal/planlimits/checker_test.go`

#### UT-PL-1: `TestChecker_WithinLimit_ReturnsTrue`
- **AC:** FR-3.4.1, US-3.2 AC-6
- **Setup:** `workspace.PlanLimit = 10000`, `workspace.CurrentUsage = 9999`
- **Expected:** `CheckPlanLimit(ctx, workspace) == true` (should log)

#### UT-PL-2: `TestChecker_AtLimit_ReturnsFalse`
- **AC:** FR-3.4.1, BR-04
- **Setup:** `workspace.PlanLimit = 10000`, `workspace.CurrentUsage = 10000`
- **Expected:** `CheckPlanLimit(ctx, workspace) == false` (skip logging)

#### UT-PL-3: `TestChecker_OverLimit_ReturnsFalse`
- **AC:** BR-01, BR-04
- **Setup:** `workspace.PlanLimit = 10000`, `workspace.CurrentUsage = 15000`
- **Expected:** `CheckPlanLimit(ctx, workspace) == false`

#### UT-PL-4: `TestChecker_NoPlanLimit_AlwaysTrue`
- **AC:** FR-3.4.1
- **Setup:** `workspace.PlanLimit = 0`
- **Expected:** `CheckPlanLimit(ctx, workspace) == true` regardless of usage.

#### UT-PL-5: `TestChecker_OverLimit_IncrementsUntrackedCounter` (Gap-3)
- **AC:** FR-3.4.1, Gap-3
- **Setup:**
  - Real Redis (via `StartRedisOnly`)
  - `workspace.WorkspaceID = 99`, `PlanLimit = 100`, `CurrentUsage = 200`
  - Current month: `2026-03`
- **Action:** Call `CheckPlanLimit` 3 times.
- **Wait:** 100ms (async goroutine completes)
- **Expected:**
  - Redis key `untracked:99:2026-03` exists
  - Value == `3` (one increment per call)
  - TTL > 0 (expiration set)

#### UT-PL-6: `TestChecker_OverLimit_NeverBlocksRequest`
- **AC:** FR-3.4.1, BR-04
- **Setup:** Over-limit workspace; slow Redis (mock with 1s delay on INCR).
- **Expected:** `CheckPlanLimit` returns `false` immediately (does not wait for Redis INCR to complete).

#### UT-PL-7: `TestChecker_FreePlanBoundary_BR01`
- **AC:** BR-01
- **Setup:** `PlanLimit = 10000`, `CurrentUsage = 9999` → passes; `CurrentUsage = 10000` → fails.

#### UT-PL-8: `TestChecker_ProPlanBoundary_BR02`
- **AC:** BR-02
- **Setup:** `PlanLimit = 250000`, `CurrentUsage = 249999` → passes; `CurrentUsage = 250000` → fails.

#### UT-PL-9: `TestChecker_BusinessPlanBoundary_BR03`
- **AC:** BR-03
- **Setup:** `PlanLimit = 2000000`, `CurrentUsage = 1999999` → passes; `CurrentUsage = 2000000` → fails.

---

### 3.12 Package: `internal/auth` — KeyStore (Gap-4, Gap-5)

**File:** `internal/auth/keystore_test.go`

#### UT-KS-1: `TestKeyStore_ValidKey_ReturnsWorkspaceContext`
- **AC:** US-3.1 AC-6
- **Setup:** PostgreSQL via testcontainers; seed `preto_api_keys` with active key.
- **Input:** `apiKey = "pk_live_testkey00000000000000000001"`
- **Expected:**
  - No error
  - `wctx.WorkspaceID == <expected_id>`
  - `wctx.PromptLoggingEnabled == true` (default)

#### UT-KS-2: `TestKeyStore_InvalidFormat_ReturnsError_NoDB`
- **AC:** Gap-5, US-3.1 AC-6
- **Input:** `apiKey = "badformat"`
- **Expected:**
  - Returns `ErrInvalidKeyFormat` (or equivalent)
  - Query counter == 0 (no DB query executed)

#### UT-KS-3: `TestKeyStore_RevokedKey_ReturnsError`
- **AC:** US-3.1 AC-6
- **Setup:** Seed revoked key (`status = 'revoked'`, `revoked_at IS NOT NULL`).
- **Expected:** Returns `ErrKeyRevoked` (or equivalent 401 error).

#### UT-KS-4: `TestKeyStore_NotFoundKey_ReturnsError`
- **AC:** US-3.1 AC-6
- **Input:** Valid format key that does not exist in DB.
- **Expected:** Returns error; caller gets 401.

#### UT-KS-5: `TestKeyStore_RedisCachesValidKey`
- **AC:** Performance (avoid DB on every request)
- **Setup:** Real Redis; first call hits DB; second call should use cache.
- **Expected:** DB query count == 1 after two identical lookups.

#### UT-KS-6: `TestKeyStore_LastUsedAt_AsyncUpdate` (Gap-4)
- **AC:** Gap-4
- **Setup:** PostgreSQL via testcontainers; seed active key.
- **Action:** Call `ValidateAndGetWorkspace`.
- **Wait:** 200ms for goroutine.
- **Expected:**
  - `ValidateAndGetWorkspace` returns immediately (does not block for DB update)
  - `last_used_at` is NOT NULL in database after the wait
  - `last_used_at` timestamp is recent (within 5 seconds of test execution)

#### UT-KS-7: `TestKeyStore_LastUsedAt_DoesNotBlockLatency` (Gap-4)
- **AC:** Gap-4, BR-10
- **Setup:** Mock DB with 500ms delay on UPDATE.
- **Action:** Call `ValidateAndGetWorkspace`; measure duration.
- **Expected:** Duration < 50ms (UPDATE is fire-and-forget, not awaited).

#### UT-KS-8: `TestKeyStore_StoredProviderKey_Decrypted`
- **AC:** US-3.1 AC-8, BR-12
- **Setup:** Seed `stored_provider_keys` with AES-256-GCM encrypted key for provider `"openai"`.
- **Expected:**
  - `wctx.HasProviderKey == true`
  - `wctx.ProviderKeys["openai"]` == decrypted plaintext key (e.g., `"sk-test123"`)

---

### 3.13 Package: `internal/auth` — Crypto

**File:** `internal/auth/crypto_test.go`

#### UT-CRYPTO-1: `TestCrypto_EncryptDecrypt_RoundTrip`
- **AC:** BR-12
- **Input:** plaintext = `"sk-test_openai_key_abc123"`
- **Expected:** `Decrypt(Encrypt(plaintext)) == plaintext`

#### UT-CRYPTO-2: `TestCrypto_Encrypt_ProducesDifferentCiphertexts`
- **AC:** BR-12 (AES-GCM uses random nonce)
- **Input:** Same plaintext encrypted twice.
- **Expected:** Both ciphertexts are different (random nonce).

#### UT-CRYPTO-3: `TestCrypto_Decrypt_WrongKey_ReturnsError`
- **AC:** BR-12
- **Setup:** Encrypt with key A; decrypt with key B (different 32-byte key).
- **Expected:** Returns non-nil error.

#### UT-CRYPTO-4: `TestCrypto_Decrypt_TamperedCiphertext_ReturnsError`
- **AC:** BR-12
- **Setup:** Encrypt valid data; flip one byte in ciphertext.
- **Expected:** Returns non-nil error (GCM authentication tag fails).

#### UT-CRYPTO-5: `TestCrypto_KeyLength_32Bytes`
- **AC:** BR-12 (AES-256 requires 32-byte key)
- **Input:** 16-byte key (AES-128).
- **Expected:** `NewCrypto` returns error or `Encrypt` panics/errors.

---

### 3.14 Package: `internal/logging` — Circuit Breaker (Gap-8)

**File:** `internal/logging/circuitbreaker_test.go`

#### UT-CB-1: `TestCircuitBreaker_InitialState_Closed`
- **AC:** Gap-8
- **Expected:** `cb.State() == StateClosed`

#### UT-CB-2: `TestCircuitBreaker_FailuresBelowThreshold_RemainsClosed`
- **AC:** Gap-8
- **Setup:** `maxFailures = 5`; inject 4 failures.
- **Expected:** `cb.State() == StateClosed`

#### UT-CB-3: `TestCircuitBreaker_FailuresAtThreshold_OpensCircuit`
- **AC:** Gap-8
- **Setup:** `maxFailures = 5`; inject 5 failures.
- **Expected:** `cb.State() == StateOpen`

#### UT-CB-4: `TestCircuitBreaker_Open_RejectsCall`
- **AC:** Gap-8
- **Setup:** Force circuit to `StateOpen`.
- **Expected:** `cb.Call(fn)` returns `"circuit breaker is open"` error; `fn` is NOT called.

#### UT-CB-5: `TestCircuitBreaker_Open_TransitionsToHalfOpen_AfterTimeout`
- **AC:** Gap-8, FR-4.2 (circuit breaker >30s)
- **Setup:** `timeout = 100ms`; force open; wait 150ms.
- **Action:** Call `cb.Call(successFn)`.
- **Expected:** `cb.State() == StateHalfOpen` then call succeeds.

#### UT-CB-6: `TestCircuitBreaker_HalfOpen_SuccessfulCalls_CloseCircuit`
- **AC:** Gap-8
- **Setup:** Force `StateHalfOpen`; `halfOpenSuccess` threshold = 3.
- **Action:** 3 successful calls.
- **Expected:** `cb.State() == StateClosed`

#### UT-CB-7: `TestCircuitBreaker_HalfOpen_Failure_ReOpens`
- **AC:** Gap-8
- **Setup:** Force `StateHalfOpen`.
- **Action:** 1 failure.
- **Expected:** `cb.State() == StateOpen`

#### UT-CB-8: `TestCircuitBreaker_30SecondTimeout_ProductionConfig`
- **AC:** Gap-8, FR-4.2
- **Note:** This is a documentation test verifying production config is set correctly.
- **Setup:** Load production config; create circuit breaker with config values.
- **Expected:** `cb.timeout == 30 * time.Second`

---

### 3.15 Package: `internal/health` — Handler

**File:** `internal/health/handler_test.go`

#### UT-HEALTH-1: `TestHealth_AllDepsUp_Returns200`
- **AC:** FR-4.5
- **Setup:** Mock all 3 deps returning success.
- **Expected:** Status `200`, body `{"status":"ok"}`, `checks.database_reachable: true`.

#### UT-HEALTH-2: `TestHealth_ClickHouseDown_Returns200_WithWarning`
- **AC:** FR-4.2 (graceful degradation)
- **Setup:** Mock ClickHouse returning error.
- **Expected:** Status `200` (proxy still serving), `checks.database_reachable: false`.

#### UT-HEALTH-3: `TestReady_AllDepsUp_Returns200`
- **AC:** FR-4.5
- **Expected:** Status `200`.

#### UT-HEALTH-4: `TestReady_PostgreSQLDown_Returns503`
- **AC:** FR-4.5 (readiness requires critical deps)
- **Setup:** Mock PostgreSQL returning error.
- **Expected:** Status `503`.

#### UT-HEALTH-5: `TestLive_AlwaysReturns200`
- **AC:** FR-4.5
- **Expected:** Status `200` regardless of dependency state.

---

### 3.16 Package: `internal/proxy` — Header Sanitizer (Security)

> Existing tests in `header_sanitizer_test.go` (6 tests) cover core scenarios.
> **Verify the following are covered:**

#### UT-SANIT-1: `TestHeaderSanitizer_XPretoKey_NeverForwardedToUpstream` (existing, verify)
- **AC:** US-3.1 AC-7, security
- **Expected:** `X-Preto-Key` absent from outgoing request.

#### UT-SANIT-2: `TestHeaderSanitizer_SecurityIsolation_OpenAI_Key_NotSentToAnthropic` (existing, verify)
- **AC:** Security isolation
- **Expected:** `Authorization: Bearer sk-...` not forwarded to Anthropic endpoint.

#### UT-SANIT-3: `TestHeaderSanitizer_StoredKey_PassThrough_Priority`
- **AC:** US-3.1 AC-7 over AC-8
- **Setup:** Request has both `Authorization` header AND workspace has stored key.
- **Expected:** Customer's `Authorization` header used (pass-through wins).

---

## 4. Integration Tests

**Location:** `tests/integration/`
**Dependencies:** testcontainers (ClickHouse + PostgreSQL + Redis) + httptest mock OpenAI

### 4.1 Full Roundtrip — Basic Request

**File:** `tests/integration/roundtrip_test.go`

#### IT-1: `TestIntegration_ChatCompletion_Success`
- **AC:** US-3.1 AC-1, US-3.1 AC-5, US-3.2 AC-1, BR-18
- **Setup:**
  - Containers: PostgreSQL (with seeded key), Redis, ClickHouse
  - Mock OpenAI: returns 200 with 50 prompt + 10 completion tokens
- **Request:**
  ```http
  POST /v1/openai/chat/completions
  X-Preto-Key: pk_live_testkey00000000000000000001
  Authorization: Bearer sk-test
  Content-Type: application/json

  {"model":"gpt-4o","messages":[{"role":"user","content":"Hello"}]}
  ```
- **Expected:**
  - Response status `200`
  - Response body identical to mock OpenAI response (byte-for-byte, except `X-Preto-Request-Id` header)
  - `X-Preto-Request-Id` header present and is valid UUID v4
  - Wait 2s; ClickHouse `llm_requests` has 1 row with:
    - `workspace_id == <seed_workspace_id>`
    - `provider == "openai"`
    - `endpoint == "/v1/openai/chat/completions"`
    - `model == "gpt-4o"`
    - `input_tokens == 50`
    - `output_tokens == 10`
    - `total_tokens == 60`
    - `status == "success"`
    - `http_status_code == 200`
    - `cost_usd > 0`
    - `latency_ms > 0`
    - `prompt_hash != ""`

#### IT-2: `TestIntegration_RequestID_PresentInResponse`
- **AC:** US-3.1 AC-5, BR-18
- **Setup:** Same as IT-1.
- **Expected:**
  - `X-Preto-Request-Id` is non-empty
  - Value is a valid UUID v4 (matches regex `[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}`)
  - The same UUID is stored in ClickHouse `preto_request_id` column

### 4.2 Error Passthrough

**File:** `tests/integration/error_passthrough_test.go`

#### IT-3: `TestIntegration_UpstreamRateLimit_ForwardedToClient_AndLogged`
- **AC:** US-3.1 AC-4, Gap-6
- **Setup:** Mock OpenAI returns `429`, `{"error":{"type":"rate_limit_exceeded","message":"Too many requests"}}`
- **Expected:**
  - Client receives `429` with exact same body from OpenAI (no modification)
  - `X-Preto-Request-Id` still present in response
  - ClickHouse row with `status == "error"`, `http_status_code == 429`, `error_code == "rate_limit_exceeded"`

#### IT-4: `TestIntegration_UpstreamServerError_ForwardedToClient_AndLogged`
- **AC:** US-3.1 AC-4, Gap-6
- **Setup:** Mock OpenAI returns `500`, `{"error":{"type":"server_error"}}`
- **Expected:** Client receives `500`; ClickHouse row with `status == "error"`, `http_status_code == 500`

#### IT-5: `TestIntegration_StreamOptions_InjectedForStreaming`
- **AC:** Gap-1, US-3.1 AC-2, US-3.1 AC-3
- **Setup:** Mock OpenAI server captures incoming request body.
- **Request:** Chat completion with `"stream": true`
- **Expected:**
  - Mock OpenAI received request contains `"stream_options": {"include_usage": true}`
  - Response forwarded to client is unchanged SSE stream
  - ClickHouse row has `input_tokens > 0` (usage extracted from stream final chunk)

#### IT-6: `TestIntegration_StreamOptions_NotInjectedForNonStreaming`
- **AC:** Gap-1, BR-11
- **Setup:** Mock OpenAI server captures incoming request body.
- **Request:** Chat completion with `"stream": false`
- **Expected:** Mock OpenAI received request does NOT contain `stream_options`

### 4.3 Logging Correctness

**File:** `tests/integration/logging_test.go`

#### IT-7: `TestIntegration_PromptLogging_ON`
- **AC:** US-3.2 AC-3, Gap-2, BR-15
- **Setup:** Workspace seeded with `prompt_logging_enabled = true`
- **Request:** `{"model":"gpt-4o","messages":[{"role":"user","content":"Hello proxy!"}]}`
- **Expected (ClickHouse):**
  - `prompt_content` contains `"Hello proxy!"`
  - `completion_content != NULL`
  - `prompt_hash != ""`

#### IT-8: `TestIntegration_PromptLogging_OFF`
- **AC:** US-3.2 AC-3, Gap-2
- **Setup:** Workspace seeded with `prompt_logging_enabled = false`
- **Request:** Same as IT-7
- **Expected (ClickHouse):**
  - `prompt_content IS NULL`
  - `completion_content IS NULL`
  - `prompt_hash != ""` (hash still computed and stored)

#### IT-9: `TestIntegration_CustomTags_Captured`
- **AC:** US-3.2 AC-2
- **Request headers:**
  - `X-Preto-Feature: checkout-flow`
  - `X-Preto-User-Id: user_999`
  - `X-Preto-Environment: staging`
- **Expected (ClickHouse):**
  - `feature_tag == "checkout-flow"`
  - `end_user_id == "user_999"`
  - `environment == "staging"`

#### IT-10: `TestIntegration_CostCalculation_Correct`
- **AC:** BR-06
- **Setup:** Mock OpenAI returns `input_tokens=1000`, `output_tokens=500`; model `"gpt-4o"` (input: $0.005/1K, output: $0.015/1K)
- **Expected (ClickHouse):** `cost_usd` within `1e-9` of `0.005 + 0.0075 = 0.0125`

#### IT-11: `TestIntegration_DataQueryable_Within60s`
- **AC:** BR-17
- **Setup:** Send request.
- **Poll:** Query ClickHouse every 1s for up to 60s.
- **Expected:** Row appears within 60 seconds.

### 4.4 Plan Limits

**File:** `tests/integration/planlimits_test.go`

#### IT-12: `TestIntegration_OverPlanLimit_RequestStillForwarded`
- **AC:** FR-3.4.1, BR-04
- **Setup:** Workspace with `plan_limit = 5`, `current_usage = 5` (at limit)
- **Expected:**
  - Request forwarded to OpenAI (response returns 200 to client)
  - No ClickHouse row created (logging skipped)
  - Redis key `untracked:{workspace_id}:{YYYY-MM}` incremented to 1

#### IT-13: `TestIntegration_OverPlanLimit_UntrackedCounterAccumulates`
- **AC:** Gap-3, FR-3.4.1
- **Setup:** Over-limit workspace.
- **Action:** Send 5 requests.
- **Expected:** `untracked:{id}:{YYYY-MM}` == 5; no ClickHouse rows.

#### IT-14: `TestIntegration_FreePlanLimit_BR01`
- **AC:** BR-01
- **Setup:** `plan_limit = 10000`, `current_usage = 9999`.
- **Action:** Send 2 requests.
- **Expected:** First request logged (row in CH); second NOT logged (over limit); untracked == 1.

### 4.5 Rate Limiting

**File:** `tests/integration/ratelimit_test.go`

#### IT-15: `TestIntegration_RateLimit_429_WhenExceeded`
- **AC:** US-3.1 AC-9, BR-16
- **Setup:** Send burst of 1001 requests to same workspace quickly.
- **Expected:** At least some requests return `429` with `{"code":"rate_limited"}`.

#### IT-16: `TestIntegration_RateLimit_DifferentWorkspaces_Isolated`
- **AC:** BR-16
- **Setup:** Two workspaces; workspace A at limit; workspace B below limit.
- **Expected:** Workspace A → 429; Workspace B → 200.

### 4.6 Authentication

**File:** `tests/integration/auth_test.go`

#### IT-17: `TestIntegration_MissingKey_401`
- **AC:** US-3.1 AC-6
- **Expected:** `401`, `{"error":"Missing X-Preto-Key header","code":"missing_key"}`

#### IT-18: `TestIntegration_InvalidKeyFormat_401_NoDB`
- **AC:** US-3.1 AC-6, Gap-5
- **Setup:** Intercept DB calls with counter.
- **Input:** `X-Preto-Key: invalid`
- **Expected:** `401`; DB query count == 0.

#### IT-19: `TestIntegration_StoredKey_InjectedToUpstream`
- **AC:** US-3.1 AC-8
- **Setup:** Workspace with stored, encrypted OpenAI key; request has no `Authorization` header.
- **Expected:** Mock OpenAI receives `Authorization: Bearer sk-stored-test-key` (decrypted value).

#### IT-20: `TestIntegration_PassThroughKey_TakesPriority`
- **AC:** US-3.1 AC-7
- **Setup:** Workspace has stored key; request has `Authorization: Bearer sk-passthrough`.
- **Expected:** Mock OpenAI receives `Authorization: Bearer sk-passthrough` (not stored key).

---

## 5. Load Tests (k6)

**Location:** `tests/load/k6/`
**Requirement:** BR-10 (p99 < 100ms added latency), BR-16 (1000 req/s)

### 5.1 Scenario: Steady State

**File:** `tests/load/k6/scenarios/steady_state.js`

```javascript
export const options = {
  scenarios: {
    steady: {
      executor: 'constant-vus',
      vus: 50,
      duration: '5m',
    },
  },
  thresholds: {
    http_req_duration: ['p(99)<100'],   // BR-10: p99 < 100ms added latency
    http_req_failed: ['rate<0.01'],      // < 1% error rate
  },
};
```

**Purpose:** Baseline performance; confirm p99 < 100ms under 50 concurrent users.
**Pass criteria:**
- `http_req_duration{p99} < 100ms`
- Error rate < 1%
- Throughput > 500 req/s

### 5.2 Scenario: Ramp Up

**File:** `tests/load/k6/scenarios/ramp_up.js`

```javascript
export const options = {
  stages: [
    { duration: '1m', target: 100 },
    { duration: '3m', target: 500 },
    { duration: '1m', target: 1000 },
    { duration: '2m', target: 1000 },
    { duration: '1m', target: 0 },
  ],
  thresholds: {
    http_req_duration: ['p(95)<50', 'p(99)<100'],   // BR-10
    http_req_failed: ['rate<0.005'],
  },
};
```

**Purpose:** Verify behavior as load increases to 1000 req/s (BR-16 limit).
**Pass criteria:** p99 < 100ms at all stages; no degradation pattern.

### 5.3 Scenario: Burst

**File:** `tests/load/k6/scenarios/burst.js`

```javascript
export const options = {
  scenarios: {
    burst: {
      executor: 'ramping-arrival-rate',
      startRate: 100,
      timeUnit: '1s',
      preAllocatedVUs: 200,
      maxVUs: 500,
      stages: [
        { target: 1500, duration: '30s' },  // burst above limit → expect 429s
        { target: 500, duration: '30s' },   // return to normal
      ],
    },
  },
  thresholds: {
    // 429s expected during burst — filter them out for latency check
    'http_req_duration{status:200}': ['p(99)<150'],
  },
};
```

**Purpose:** Validate rate limiter correctly returns 429 (not 500/502) during burst.
**Pass criteria:** During burst phase, `http_req_failed{error_code:429}` increases predictably; non-rate-limited requests stay < 150ms.

### 5.4 Scenario: Streaming

**File:** `tests/load/k6/scenarios/streaming.js`

```javascript
export const options = {
  scenarios: {
    stream: {
      executor: 'constant-vus',
      vus: 20,
      duration: '3m',
    },
  },
  thresholds: {
    http_req_duration: ['p(99)<5000'],  // streaming can be long
    'http_req_duration{stream:true}': ['p(50)<2000'],  // TTFB check
    http_req_failed: ['rate<0.01'],
  },
};
```

**Purpose:** Validate SSE streaming under concurrent load; check TTFB (first chunk) is not delayed by proxy.
**Pass criteria:** First chunk arrives within 2s (p50); no broken streams.

### 5.5 Scenario: Mixed (Chat + Embeddings)

**File:** `tests/load/k6/scenarios/mixed.js`

```javascript
export const options = {
  scenarios: {
    chat: { executor: 'constant-vus', vus: 40, duration: '5m' },
    embeddings: { executor: 'constant-vus', vus: 10, duration: '5m' },
  },
  thresholds: {
    http_req_duration: ['p(99)<100'],
    http_req_failed: ['rate<0.01'],
  },
};
```

**Purpose:** Confirm proxy handles diverse endpoint types without regression.

### 5.6 Scenario: Endurance

**File:** `tests/load/k6/scenarios/endurance.js`

```javascript
export const options = {
  scenarios: {
    endurance: {
      executor: 'constant-vus',
      vus: 30,
      duration: '30m',
    },
  },
  thresholds: {
    http_req_duration: ['p(99)<100'],
    http_req_failed: ['rate<0.01'],
  },
};
```

**Purpose:** Detect memory leaks, goroutine leaks, or Redis connection exhaustion over 30 minutes.
**Pass criteria:** Memory usage stable (< 200MB); no goroutine growth; p99 stays flat.

### 5.7 Scenario: Rate Limit Stress

**File:** `tests/load/k6/scenarios/rate_limit_stress.js`

```javascript
export const options = {
  scenarios: {
    stress: {
      executor: 'constant-arrival-rate',
      rate: 1200,          // 20% above 1000 req/s limit
      timeUnit: '1s',
      duration: '2m',
      preAllocatedVUs: 300,
    },
  },
  thresholds: {
    'http_req_failed{status:429}': ['rate>0.1'],  // >10% should be rate limited
    'http_req_duration{status:200}': ['p(99)<100'],  // Non-limited still fast
  },
};
```

**Purpose:** BR-16 validation — verify 429s appear at correct rate under sustained over-limit load.

---

## 6. Go Benchmarks

**Convention:** All benchmarks run with `make test-bench` or `go test -bench=. -benchmem ./...`

### BM-1: `BenchmarkHeaderSanitizer_SanitizeAndInject`
- **File:** `internal/proxy/header_sanitizer_bench_test.go`
- **What:** Benchmark header sanitization on hot path.
- **Setup:** Pre-built request with 10 headers; pre-configured sanitizer.
- **Report:** ns/op, allocs/op
- **Target:** < 1µs/op, 0 allocs (after optimization)

### BM-2: `BenchmarkHashPrompt_Messages`
- **File:** `internal/logging/hasher_bench_test.go`
- **What:** SHA-256 hashing of typical chat messages array.
- **Setup:** `[{"role":"user","content":"typical 100-word message..."}]`
- **Target:** < 5µs/op

### BM-3: `BenchmarkPricingTable_CalculateCost`
- **File:** `internal/pricing/table_bench_test.go`
- **What:** Cost lookup + calculation on in-memory table.
- **Setup:** Loaded pricing table; lookup `"gpt-4o"`.
- **Target:** < 500ns/op, 0 allocs (read-only, no allocation)

### BM-4: `BenchmarkBodyModifier_InjectStreamOptions`
- **File:** `internal/proxy/body_modifier_bench_test.go`
- **What:** JSON modification (stream_options injection).
- **Setup:** Typical 500-byte chat request body.
- **Target:** < 10µs/op

### BM-5: `BenchmarkExtractMetadata`
- **File:** `internal/logging/extractor_bench_test.go`
- **What:** Full metadata extraction from request + response.
- **Setup:** Typical 1KB request, 2KB response.
- **Target:** < 20µs/op

### BM-6: `BenchmarkCircuitBreaker_Call_ClosedState`
- **File:** `internal/logging/circuitbreaker_bench_test.go`
- **What:** Circuit breaker overhead for successful calls.
- **Setup:** Circuit in closed state; fn = no-op.
- **Target:** < 200ns/op (mutex overhead)

### BM-7: `BenchmarkKeyStore_ValidateFromCache`
- **File:** `internal/auth/keystore_bench_test.go`
- **What:** Key lookup hitting Redis cache (not DB).
- **Setup:** Redis populated with cached key; no DB.
- **Target:** < 1ms/op (Redis round-trip)

---

## 7. Test Data & Fixtures

### 7.1 `tests/testdata/valid_chat_request.json`

```json
{
  "model": "gpt-4o",
  "messages": [
    {
      "role": "system",
      "content": "You are a helpful assistant."
    },
    {
      "role": "user",
      "content": "Hello, world!"
    }
  ],
  "temperature": 0.7,
  "max_tokens": 256
}
```

### 7.2 `tests/testdata/valid_chat_request_stream.json`

```json
{
  "model": "gpt-4o",
  "messages": [
    {
      "role": "user",
      "content": "Count to 3."
    }
  ],
  "stream": true,
  "max_tokens": 50
}
```

### 7.3 `tests/testdata/valid_embeddings_request.json`

```json
{
  "model": "text-embedding-3-small",
  "input": "The food was delicious and the waiter was very friendly."
}
```

### 7.4 `tests/testdata/mock_chat_response.json`

```json
{
  "id": "chatcmpl-test12345",
  "object": "chat.completion",
  "created": 1700000000,
  "model": "gpt-4o",
  "choices": [
    {
      "index": 0,
      "message": {
        "role": "assistant",
        "content": "Hello! How can I help you today?"
      },
      "finish_reason": "stop"
    }
  ],
  "usage": {
    "prompt_tokens": 50,
    "completion_tokens": 10,
    "total_tokens": 60
  }
}
```

### 7.5 `tests/testdata/mock_chat_response_error.json`

```json
{
  "error": {
    "message": "Rate limit reached for gpt-4o. Limit: 20 RPM.",
    "type": "rate_limit_exceeded",
    "param": null,
    "code": "rate_limit_exceeded"
  }
}
```

### 7.6 `tests/testdata/mock_stream_chunks.txt`

```
data: {"id":"chatcmpl-stream1","object":"chat.completion.chunk","created":1700000000,"model":"gpt-4o","choices":[{"index":0,"delta":{"role":"assistant","content":""},"finish_reason":null}]}

data: {"id":"chatcmpl-stream1","object":"chat.completion.chunk","created":1700000000,"model":"gpt-4o","choices":[{"index":0,"delta":{"content":"Hello"},"finish_reason":null}]}

data: {"id":"chatcmpl-stream1","object":"chat.completion.chunk","created":1700000000,"model":"gpt-4o","choices":[{"index":0,"delta":{"content":"!"},"finish_reason":null}]}

data: {"id":"chatcmpl-stream1","object":"chat.completion.chunk","created":1700000000,"model":"gpt-4o","choices":[{"index":0,"delta":{},"finish_reason":"stop"}],"usage":{"prompt_tokens":50,"completion_tokens":10,"total_tokens":60}}

data: [DONE]
```

### 7.7 `tests/testdata/anthropic_chat_request.json`

```json
{
  "model": "claude-opus-4-5",
  "messages": [
    {
      "role": "user",
      "content": "Hello, Claude!"
    }
  ],
  "max_tokens": 256
}
```

### 7.8 `tests/testdata/anthropic_chat_response.json`

```json
{
  "id": "msg_test12345",
  "type": "message",
  "role": "assistant",
  "content": [
    {
      "type": "text",
      "text": "Hello! How can I assist you today?"
    }
  ],
  "model": "claude-opus-4-5",
  "stop_reason": "end_turn",
  "usage": {
    "input_tokens": 15,
    "output_tokens": 12
  }
}
```

### 7.9 `tests/testdata/pricing_table_test.yaml`

```yaml
models:
  - provider: "openai"
    model: "gpt-4o"
    input_price_per_1k: 0.005
    output_price_per_1k: 0.015

  - provider: "openai"
    model: "gpt-4o-mini"
    input_price_per_1k: 0.00015
    output_price_per_1k: 0.0006

  - provider: "openai"
    model: "gpt-4"
    input_price_per_1k: 0.03
    output_price_per_1k: 0.06

  - provider: "openai"
    model: "text-embedding-3-small"
    input_price_per_1k: 0.00002
    output_price_per_1k: 0.0

provider_defaults:
  - provider: "openai"
    input_price_per_1k: 0.001
    output_price_per_1k: 0.002

global_default:
  input_price_per_1k: 0.001
  output_price_per_1k: 0.002
```

### 7.10 `tests/testdata/key_store_seed.sql`

```sql
-- Insert test workspace
INSERT INTO workspaces (id, name, created_at)
VALUES ('00000000-0000-0000-0000-000000000001', 'Test Workspace', NOW());

-- Insert active API key
-- key_hash is bcrypt of "pk_live_testkey00000000000000000001"
-- Generate with: htpasswd -bnBC 10 "" pk_live_testkey00000000000000000001 | tr -d ':\n'
INSERT INTO preto_api_keys (
    id,
    workspace_id,
    key_hash,
    key_prefix,
    key_suffix,
    name,
    status
)
VALUES (
    '00000000-0000-0000-0000-000000000002',
    '00000000-0000-0000-0000-000000000001',
    '$2a$10$REPLACE_WITH_ACTUAL_BCRYPT_HASH',
    'pk_live_test',
    '0001',
    'Test Key',
    'active'
);

-- Insert revoked API key
INSERT INTO preto_api_keys (
    id,
    workspace_id,
    key_hash,
    key_prefix,
    key_suffix,
    name,
    status,
    revoked_at
)
VALUES (
    '00000000-0000-0000-0000-000000000003',
    '00000000-0000-0000-0000-000000000001',
    '$2a$10$REPLACE_WITH_ACTUAL_BCRYPT_HASH_REVOKED',
    'pk_live_revo',
    '0001',
    'Revoked Key',
    'revoked',
    NOW()
);

-- Insert stored provider key (AES-256-GCM encrypted "sk-stored-test-key")
-- Use: go run scripts/encrypt_key.go "sk-stored-test-key"
INSERT INTO stored_provider_keys (
    id,
    workspace_id,
    provider,
    encrypted_key,
    key_prefix,
    key_suffix,
    is_valid
)
VALUES (
    '00000000-0000-0000-0000-000000000004',
    '00000000-0000-0000-0000-000000000001',
    'openai',
    '\xREPLACE_WITH_AES256_ENCRYPTED_BYTES',
    'sk-stor',
    'key',
    true
);
```

> **Note:** The `key_hash` values in `key_store_seed.sql` must be generated once using the production bcrypt cost factor and stored as test constants. Similarly, `encrypted_key` must be generated using the test `AES_ENCRYPTION_KEY` value. Create a `scripts/generate_test_fixtures.go` helper to automate this.

---

## 8. CI/CD Integration

### 8.1 PR Gates (Required to Merge)

**File:** `.github/workflows/pr.yml` (or `Jenkinsfile` stage `PR Checks`)

```yaml
jobs:
  unit-tests:
    name: Unit Tests
    runs-on: ubuntu-latest
    steps:
      - uses: actions/checkout@v4
      - uses: actions/setup-go@v5
        with: { go-version: '1.25' }
      - run: go test -race -count=1 -timeout 120s ./internal/... ./pkg/...
      - name: Coverage Gate
        run: |
          go test -race -coverprofile=coverage.out ./internal/... ./pkg/...
          go tool cover -func=coverage.out | grep total | awk '{print $3}' | \
            awk -F'%' '{if ($1 < 80) exit 1}'
        # Fail if total coverage < 80%

  integration-tests:
    name: Integration Tests
    runs-on: ubuntu-latest
    steps:
      - uses: actions/checkout@v4
      - uses: actions/setup-go@v5
        with: { go-version: '1.25' }
      - name: Run Integration Tests
        run: go test -v -count=1 -timeout 300s ./tests/integration/...
        env:
          TESTCONTAINERS_RYUK_DISABLED: "false"

  lint:
    name: Lint
    runs-on: ubuntu-latest
    steps:
      - uses: golangci/golangci-lint-action@v4
        with: { version: latest }
```

### 8.2 Coverage Gating

| Package | Minimum Coverage | Rationale |
|---|---|---|
| `internal/auth/` | 90% | Security-critical |
| `internal/middleware/` | 85% | Every request path |
| `internal/logging/` | 80% | Data integrity |
| `internal/proxy/` | 80% | Core proxy logic |
| `internal/pricing/` | 85% | Financial calculation |
| `internal/planlimits/` | 90% | Business rules |
| Overall | 80% | Minimum bar |

**Coverage enforcement command:**

```bash
go test -coverprofile=coverage.out ./internal/... ./pkg/...
go tool cover -html=coverage.out -o coverage.html
go tool cover -func=coverage.out
```

### 8.3 Nightly Jobs

**File:** `.github/workflows/nightly.yml`

```yaml
on:
  schedule:
    - cron: '0 2 * * *'  # 2 AM UTC nightly

jobs:
  integration-full:
    name: Full Integration Suite
    runs-on: ubuntu-latest
    steps:
      - run: go test -v -count=3 -timeout 600s ./tests/integration/...
        # -count=3 for flakiness detection

  benchmarks:
    name: Benchmark Regression
    runs-on: ubuntu-latest
    steps:
      - run: go test -bench=. -benchmem -count=5 ./... | tee bench-current.txt
      - name: Compare with baseline
        run: |
          go install golang.org/x/perf/cmd/benchstat@latest
          benchstat bench-baseline.txt bench-current.txt
          # Fail if any benchmark regresses >10%

  load-test-steady:
    name: Load Test — Steady State
    runs-on: ubuntu-latest
    steps:
      - uses: grafana/setup-k6-action@v1
      - run: |
          docker-compose -f deployments/docker-compose.yaml up -d
          sleep 10
          k6 run tests/load/k6/scenarios/steady_state.js
```

### 8.4 Benchmark Regression Detection

```bash
# Save baseline on main branch:
go test -bench=. -benchmem -count=10 ./... > bench-baseline.txt
git add bench-baseline.txt

# In CI, compare:
benchstat bench-baseline.txt bench-current.txt
# Exit code 1 if >10% regression in any benchmark
```

### 8.5 Makefile Targets

Add to `Makefile`:

```makefile
test-unit:
	go test -race -count=1 -timeout 120s ./internal/... ./pkg/...

test-integration:
	go test -v -count=1 -timeout 300s ./tests/integration/...

test-coverage:
	go test -race -coverprofile=coverage.out ./internal/... ./pkg/...
	go tool cover -html=coverage.out -o coverage.html
	@go tool cover -func=coverage.out | grep total

test-bench:
	go test -bench=. -benchmem -count=3 ./...

test-all: test-unit test-integration test-bench

load-test-steady:
	k6 run tests/load/k6/scenarios/steady_state.js

load-test-all:
	k6 run tests/load/k6/scenarios/steady_state.js
	k6 run tests/load/k6/scenarios/streaming.js
	k6 run tests/load/k6/scenarios/rate_limit_stress.js
```

---

## 9. Traceability Matrix

Every AC and BR maps to ≥1 test case ID. Every gap maps to dedicated tests.

### 9.1 US-3.1 Acceptance Criteria → Tests

| AC | Description | Unit Tests | Integration Tests | Load Tests |
|---|---|---|---|---|
| US-3.1 AC-1 | URL rewriting | UT-OAI-1 (RewritePath) | IT-1 | LT-1 |
| US-3.1 AC-2 | Transparent forwarding (+ stream_options exception) | UT-BM-1 through UT-BM-5 | IT-5, IT-6 | LT-1 |
| US-3.1 AC-3 | Streaming SSE support | UT-OAI-2, UT-OAI-3 | IT-5 | LT-4 |
| US-3.1 AC-4 | Error passthrough + still logged | UT-OAI-6, UT-OAI-7, UT-EXT-4 | IT-3, IT-4 | — |
| US-3.1 AC-5 | X-Preto-Request-Id in every response | UT-HDR-1, UT-HDR-2, UT-HDR-3 | IT-1, IT-2 | LT-1 |
| US-3.1 AC-6 | X-Preto-Key validation | UT-AUTH-1 through UT-AUTH-7, UT-KS-1 through UT-KS-5 | IT-17, IT-18 | — |
| US-3.1 AC-7 | Pass-through key mode | UT-SANIT-3 | IT-20 | — |
| US-3.1 AC-8 | Stored key mode | UT-KS-8 | IT-19 | — |
| US-3.1 AC-9 | Rate limit 1000 req/s → 429 | UT-RL-1 through UT-RL-5 | IT-15, IT-16 | LT-3, LT-7 |

### 9.2 US-3.2 Acceptance Criteria → Tests

| AC | Description | Unit Tests | Integration Tests |
|---|---|---|---|
| US-3.2 AC-1 | All 16 metadata fields captured | UT-EXT-1, UT-EXT-5, UT-EXT-6, UT-EXT-7 | IT-1, IT-9, IT-10 |
| US-3.2 AC-2 | Custom tags captured | UT-EXT-5, UT-EXT-6 | IT-9 |
| US-3.2 AC-3 | Prompt logging toggle | UT-EXT-2, UT-EXT-3 | IT-7, IT-8 |
| US-3.2 AC-4 | SHA-256 hash always stored | UT-HASH-1 through UT-HASH-6, UT-EXT-2, UT-EXT-3 | IT-7, IT-8 |
| US-3.2 AC-5 | Async logging (never blocks) | UT-PL-6, UT-KS-7 | IT-11 |
| US-3.2 AC-6 | Plan limit: forward + skip log + increment untracked | UT-PL-1 through UT-PL-9 | IT-12, IT-13, IT-14 |

### 9.3 Business Rules → Tests

| BR | Description | Unit Tests | Integration Tests | Load Tests |
|---|---|---|---|---|
| BR-01 | Free plan 10K req/month | UT-PL-7 | IT-14 | — |
| BR-02 | Pro plan 250K req/month | UT-PL-8 | — | — |
| BR-03 | Business plan 2M req/month | UT-PL-9 | — | — |
| BR-04 | Overage: forward, skip log, untracked | UT-PL-2 through UT-PL-5 | IT-12, IT-13 | — |
| BR-06 | Cost formula | UT-PRICE-1 through UT-PRICE-3 | IT-10 | — |
| BR-10 | p99 < 100ms | BM-1 through BM-7 | — | LT-1, LT-2, LT-3 |
| BR-11 | No body modification (stream_options exception) | UT-BM-2, UT-BM-3, UT-BM-5 | IT-6 | — |
| BR-12 | AES-256-GCM encryption | UT-CRYPTO-1 through UT-CRYPTO-5, UT-KS-8 | IT-19 | — |
| BR-15 | Prompt logging ON by default | UT-EXT-2 | IT-7 | — |
| BR-16 | Rate limit 1000 req/s → 429 | UT-RL-2, UT-RL-3 | IT-15, IT-16 | LT-2, LT-3, LT-7 |
| BR-17 | Data queryable within 60s | — | IT-11 | — |
| BR-18 | UUID in every response | UT-HDR-1, UT-HDR-2, UT-RID-1 through UT-RID-3 | IT-1, IT-2 | — |

### 9.4 Gap Analysis → Dedicated Tests

| Gap | Description | Dedicated Tests |
|---|---|---|
| Gap-1 | `stream_options` injection | UT-BM-1 through UT-BM-5, UT-OAI-1, UT-OAI-2, IT-5, IT-6 |
| Gap-2 | Prompt logging toggle | UT-EXT-2, UT-EXT-3, IT-7, IT-8 |
| Gap-3 | `untracked:{id}:{YYYY-MM}` counter | UT-PL-5, IT-12, IT-13 |
| Gap-4 | `last_used_at` async (fire-and-forget) | UT-KS-6, UT-KS-7 |
| Gap-5 | Key format regex BEFORE DB lookup | UT-AUTH-2, UT-AUTH-6, UT-KS-2, IT-18 |
| Gap-6 | Error response logged with `status:"error"` | UT-EXT-4, UT-OAI-6, UT-OAI-7, IT-3, IT-4 |
| Gap-7 | Model normalization (request vs. response model) | UT-PRICE-4, UT-EXT-7, UT-EXT-1 |
| Gap-8 | Circuit breaker Closed→Open→Half-Open | UT-CB-1 through UT-CB-8 |

### 9.5 Complete Test Inventory

| ID | Name | Package | Type | Status |
|---|---|---|---|---|
| UT-CFG-1 | LoadDefaults | config | unit | TODO |
| UT-CFG-2 | EnvVarOverride | config | unit | TODO |
| UT-CFG-3 | MissingRequiredFields | config | unit | TODO |
| UT-OAI-1 | NeedsStreamBodyModification_True | proxy | unit | TODO |
| UT-OAI-2 | ModifyStreamRequestBody_InjectsStreamOptions | proxy | unit | TODO |
| UT-OAI-3 | ModifyStreamRequestBody_NonStream_Unmodified | proxy | unit | TODO |
| UT-OAI-4 | ModifyStreamRequestBody_AlreadyHasStreamOptions | proxy | unit | TODO |
| UT-OAI-5 | ExtractUsage_Success | proxy | unit | TODO |
| UT-OAI-6 | ExtractUsage_ErrorResponse | proxy | unit | TODO |
| UT-OAI-7 | ExtractErrorCode | proxy | unit | TODO |
| UT-HDR-1 | AddProxyHeaders_ContainsRequestId | proxy | unit | EXISTS |
| UT-HDR-2 | AddProxyHeaders_UUIDUnique | proxy | unit | TODO |
| UT-HDR-3 | AddProxyHeaders_VersionHeader | proxy | unit | TODO |
| UT-BM-1 | InjectStreamOptions_Success | proxy | unit | TODO |
| UT-BM-2 | NoInjection_WhenStreamFalse | proxy | unit | TODO |
| UT-BM-3 | NoInjection_WhenNoStream | proxy | unit | TODO |
| UT-BM-4 | InvalidJSON_ReturnsError | proxy | unit | TODO |
| UT-BM-5 | PreservesAllOriginalFields | proxy | unit | TODO |
| UT-AUTH-1 | MissingHeader_Returns401 | middleware | unit | TODO |
| UT-AUTH-2 | InvalidFormat_Returns401_NoDB | middleware | unit | TODO |
| UT-AUTH-3 | ValidFormat_DBLookupOccurs | middleware | unit | TODO |
| UT-AUTH-4 | RevokedKey_Returns401 | middleware | unit | TODO |
| UT-AUTH-5 | ValidKey_InjectsWorkspaceContext | middleware | unit | TODO |
| UT-AUTH-6 | KeyFormatRegex_LiveKey | middleware | unit | TODO |
| UT-AUTH-7 | XPretoKey_StrippedFromUpstreamRequest | middleware | unit | TODO |
| UT-RL-1 | WithinLimit_Passes | middleware | unit | TODO |
| UT-RL-2 | AtLimit_Returns429 | middleware | unit | TODO |
| UT-RL-3 | ExceededLimit_Returns429 | middleware | unit | TODO |
| UT-RL-4 | RedisFailure_AllowsRequest | middleware | unit | TODO |
| UT-RL-5 | DifferentWorkspaces_IsolatedCounters | middleware | unit | TODO |
| UT-RID-1 | GeneratesUUID | middleware | unit | TODO |
| UT-RID-2 | AddsResponseHeader | middleware | unit | TODO |
| UT-RID-3 | UniqueAcrossRequests | middleware | unit | TODO |
| UT-HASH-1 | Deterministic | logging | unit | TODO |
| UT-HASH-2 | DifferentInputs_DifferentHashes | logging | unit | TODO |
| UT-HASH-3 | KnownValue | logging | unit | TODO |
| UT-HASH-4 | WhitespaceNormalization | logging | unit | TODO |
| UT-HASH-5 | NilInput_ReturnsEmpty | logging | unit | TODO |
| UT-HASH-6 | HashString_KnownValue | logging | unit | TODO |
| UT-EXT-1 | SuccessResponse_AllFields | logging | unit | TODO |
| UT-EXT-2 | PromptLogging_ON | logging | unit | TODO |
| UT-EXT-3 | PromptLogging_OFF | logging | unit | TODO |
| UT-EXT-4 | ErrorResponse_LoggedWithErrorStatus | logging | unit | TODO |
| UT-EXT-5 | CustomTags | logging | unit | TODO |
| UT-EXT-6 | DefaultEnvironment | logging | unit | TODO |
| UT-EXT-7 | ModelNormalization | logging | unit | TODO |
| UT-EXT-8 | StreamingRequest | logging | unit | TODO |
| UT-PRICE-1 | CalculateCost_KnownValues | pricing | unit | TODO |
| UT-PRICE-2 | CalculateCost_GPT4MiniKnownValues | pricing | unit | TODO |
| UT-PRICE-3 | CalculateCost_EmbeddingModel | pricing | unit | TODO |
| UT-PRICE-4 | NormalizeModelName_DatedVariants | pricing | unit | TODO |
| UT-PL-1 | WithinLimit_ReturnsTrue | planlimits | unit | TODO |
| UT-PL-2 | AtLimit_ReturnsFalse | planlimits | unit | TODO |
| UT-PL-3 | OverLimit_ReturnsFalse | planlimits | unit | TODO |
| UT-PL-4 | NoPlanLimit_AlwaysTrue | planlimits | unit | TODO |
| UT-PL-5 | OverLimit_IncrementsUntrackedCounter | planlimits | unit | TODO |
| UT-PL-6 | OverLimit_NeverBlocksRequest | planlimits | unit | TODO |
| UT-PL-7 | FreePlanBoundary_BR01 | planlimits | unit | TODO |
| UT-PL-8 | ProPlanBoundary_BR02 | planlimits | unit | TODO |
| UT-PL-9 | BusinessPlanBoundary_BR03 | planlimits | unit | TODO |
| UT-KS-1 | ValidKey_ReturnsWorkspaceContext | auth | unit | TODO |
| UT-KS-2 | InvalidFormat_ReturnsError_NoDB | auth | unit | TODO |
| UT-KS-3 | RevokedKey_ReturnsError | auth | unit | TODO |
| UT-KS-4 | NotFoundKey_ReturnsError | auth | unit | TODO |
| UT-KS-5 | RedisCachesValidKey | auth | unit | TODO |
| UT-KS-6 | LastUsedAt_AsyncUpdate | auth | unit | TODO |
| UT-KS-7 | LastUsedAt_DoesNotBlockLatency | auth | unit | TODO |
| UT-KS-8 | StoredProviderKey_Decrypted | auth | unit | TODO |
| UT-CRYPTO-1 | EncryptDecrypt_RoundTrip | auth | unit | TODO |
| UT-CRYPTO-2 | Encrypt_DifferentCiphertexts | auth | unit | TODO |
| UT-CRYPTO-3 | Decrypt_WrongKey_ReturnsError | auth | unit | TODO |
| UT-CRYPTO-4 | Decrypt_TamperedCiphertext | auth | unit | TODO |
| UT-CRYPTO-5 | KeyLength_32Bytes | auth | unit | TODO |
| UT-CB-1 | InitialState_Closed | logging | unit | TODO |
| UT-CB-2 | FailuresBelowThreshold_RemainsClosed | logging | unit | TODO |
| UT-CB-3 | FailuresAtThreshold_OpensCircuit | logging | unit | TODO |
| UT-CB-4 | Open_RejectsCall | logging | unit | TODO |
| UT-CB-5 | Open_TransitionsToHalfOpen_AfterTimeout | logging | unit | TODO |
| UT-CB-6 | HalfOpen_SuccessfulCalls_CloseCircuit | logging | unit | TODO |
| UT-CB-7 | HalfOpen_Failure_ReOpens | logging | unit | TODO |
| UT-CB-8 | 30SecondTimeout_ProductionConfig | logging | unit | TODO |
| UT-HEALTH-1 | AllDepsUp_Returns200 | health | unit | TODO |
| UT-HEALTH-2 | ClickHouseDown_Returns200 | health | unit | TODO |
| UT-HEALTH-3 | Ready_AllDepsUp_Returns200 | health | unit | TODO |
| UT-HEALTH-4 | Ready_PostgreSQLDown_Returns503 | health | unit | TODO |
| UT-HEALTH-5 | Live_AlwaysReturns200 | health | unit | TODO |
| UT-SANIT-1 | XPretoKey_NeverForwardedToUpstream | proxy | unit | EXISTS |
| UT-SANIT-2 | SecurityIsolation_OpenAI_Key_NotSentToAnthropic | proxy | unit | EXISTS |
| UT-SANIT-3 | StoredKey_PassThrough_Priority | proxy | unit | TODO |
| IT-1 | ChatCompletion_Success | integration | integration | TODO |
| IT-2 | RequestID_PresentInResponse | integration | integration | TODO |
| IT-3 | UpstreamRateLimit_ForwardedToClient_AndLogged | integration | integration | TODO |
| IT-4 | UpstreamServerError_ForwardedToClient_AndLogged | integration | integration | TODO |
| IT-5 | StreamOptions_InjectedForStreaming | integration | integration | TODO |
| IT-6 | StreamOptions_NotInjectedForNonStreaming | integration | integration | TODO |
| IT-7 | PromptLogging_ON | integration | integration | TODO |
| IT-8 | PromptLogging_OFF | integration | integration | TODO |
| IT-9 | CustomTags_Captured | integration | integration | TODO |
| IT-10 | CostCalculation_Correct | integration | integration | TODO |
| IT-11 | DataQueryable_Within60s | integration | integration | TODO |
| IT-12 | OverPlanLimit_RequestStillForwarded | integration | integration | TODO |
| IT-13 | OverPlanLimit_UntrackedCounterAccumulates | integration | integration | TODO |
| IT-14 | FreePlanLimit_BR01 | integration | integration | TODO |
| IT-15 | RateLimit_429_WhenExceeded | integration | integration | TODO |
| IT-16 | RateLimit_DifferentWorkspaces_Isolated | integration | integration | TODO |
| IT-17 | MissingKey_401 | integration | integration | TODO |
| IT-18 | InvalidKeyFormat_401_NoDB | integration | integration | TODO |
| IT-19 | StoredKey_InjectedToUpstream | integration | integration | TODO |
| IT-20 | PassThroughKey_TakesPriority | integration | integration | TODO |
| BM-1 | HeaderSanitizer_SanitizeAndInject | proxy | benchmark | TODO |
| BM-2 | HashPrompt_Messages | logging | benchmark | TODO |
| BM-3 | PricingTable_CalculateCost | pricing | benchmark | TODO |
| BM-4 | BodyModifier_InjectStreamOptions | proxy | benchmark | TODO |
| BM-5 | ExtractMetadata | logging | benchmark | TODO |
| BM-6 | CircuitBreaker_Call_ClosedState | logging | benchmark | TODO |
| BM-7 | KeyStore_ValidateFromCache | auth | benchmark | TODO |

---

## Notes & Implementation Guidance

### On Redis Key Format (Gap-3)

The requirements document specifies `ws:{workspace_id}:untracked:{YYYY-MM}` but the current implementation in `internal/planlimits/checker.go:81` uses `untracked:{workspaceID}:{YYYY-MM}`. Tests must use the **actual implementation key format** (`untracked:{id}:{YYYY-MM}`) until the requirements and implementation are reconciled.

### On Test Key Values

All test Preto API keys must match the regex `^pk_(live|test)_[a-zA-Z0-9]{32}$`. The canonical test key used throughout is:

```
pk_live_testkey00000000000000000001
```

### On `testify` Assertions

Prefer `require.*` over `assert.*` when test continuation after failure would produce misleading results (e.g., nil pointer dereferences). Use `assert.*` for non-fatal checks where subsequent assertions still make sense.

### On Timing in Async Tests

Tests for async operations (Gap-3, Gap-4) must use `time.Sleep` with a minimum buffer of 200ms for goroutine completion. For reliability, prefer a polling loop with timeout:

```go
require.Eventually(t, func() bool {
    // check condition
    return conditionMet
}, 2*time.Second, 50*time.Millisecond)
```

### On Circuit Breaker Tests

The production circuit breaker opens after `maxFailures` failures. Confirm the exact `maxFailures` value from `internal/config/config.go` before writing UT-CB-3. The test must use the same value the production code uses — not a hardcoded assumption.

---

*End of PROXY_TEST_PLAN.md*
