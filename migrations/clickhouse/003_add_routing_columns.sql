-- Migration 003: Reconcile llm_requests schema with the Go proxy logging pipeline.
--
-- The original 001_create_llm_requests.sql was written independently from
-- pipeline.go and diverged on column names, types, and missing columns.
-- Specifically:
--   * workspace_id was UUID; pipeline writes UInt32 (numeric workspace ID)
--   * status was String ('success'/'error'); pipeline writes UInt16 (HTTP status code)
--   * request_timestamp → timestamp  (pipeline INSERT column name)
--   * model_used → model             (pipeline INSERT column name)
--   * cost_usd Float64 → prompt/completion/total_cost_cents UInt32
--   * 13 new columns missing entirely (routing, TTS, agent, PII, context)
--
-- Because workspace_id is in the ORDER BY key, it cannot be ALTER'd in-place.
-- This migration drops and recreates the table. Safe to run on a fresh/dev instance.
-- On a live instance with existing data, export rows first.
--
-- Column order and types exactly match the PrepareBatch INSERT in
-- internal/logging/pipeline.go so no further code changes are needed.

-- Step 1: Drop dependent materialized views first (they source from llm_requests)
-- llm_metrics_hourly_mv is a MATERIALIZED VIEW that writes into the llm_metrics_hourly table.
-- llm_metrics_daily is also a MATERIALIZED VIEW (inline ENGINE style).
-- llm_metrics_hourly itself is a SummingMergeTree TABLE — requires DROP TABLE, not DROP VIEW.
DROP VIEW IF EXISTS llm_metrics_hourly_mv;
DROP VIEW IF EXISTS llm_metrics_daily;
DROP TABLE IF EXISTS llm_metrics_hourly;

-- Step 2: Drop old tables
DROP TABLE IF EXISTS llm_requests;
DROP TABLE IF EXISTS llm_prompts;

-- Step 3: Recreate llm_requests with the correct schema
--
-- Column naming mirrors the PrepareBatch INSERT in pipeline.go exactly.
-- Positions map 1:1 with stmt.Append() arguments so adding columns later
-- requires updating both this schema and the INSERT column list.
CREATE TABLE llm_requests (
    -- Identity
    request_id          String              NOT NULL,  -- UUID stored as string
    workspace_id        UInt32              NOT NULL,  -- numeric ID (not UUID)
    api_key_id          UInt32              DEFAULT 0,

    -- Timing
    timestamp           DateTime64(3)       NOT NULL,  -- request arrival time

    -- Provider / model
    provider            LowCardinality(String) NOT NULL,
    model               LowCardinality(String) NOT NULL,  -- actual model used (post-routing)
    feature             String              DEFAULT '',   -- X-Preto-Feature header
    end_user_id         String              DEFAULT '',   -- X-Preto-User-Id header
    environment         LowCardinality(String) DEFAULT '', -- X-Preto-Environment header

    -- Token usage
    prompt_tokens       UInt32              DEFAULT 0,
    completion_tokens   UInt32              DEFAULT 0,
    total_tokens        UInt32              DEFAULT 0,

    -- Cost (stored as integer cents to avoid float rounding)
    prompt_cost_cents       UInt32          DEFAULT 0,
    completion_cost_cents   UInt32          DEFAULT 0,
    total_cost_cents        UInt32          DEFAULT 0,

    -- HTTP / performance
    status              UInt16              DEFAULT 0,   -- HTTP status code (200, 429, 500 …)
    latency_ms          UInt32              DEFAULT 0,
    ttfb_ms             UInt32              DEFAULT 0,   -- time-to-first-byte (streaming only)

    -- Request content
    error_message       String              DEFAULT '',
    prompt_hash         String              DEFAULT '',
    is_streaming        Bool                DEFAULT false,

    -- Routing (Phase 1)
    model_requested     LowCardinality(String) DEFAULT '',  -- model the client originally requested
    model_routed        LowCardinality(String) DEFAULT '',  -- model proxy substituted (empty if no routing)
    routing_applied     Bool                DEFAULT false,
    routing_action      LowCardinality(String) DEFAULT '', -- 'routed'|'simulated'|'skipped_confidence'|…
    routing_reason      String              DEFAULT '',
    routing_confidence  Float32             DEFAULT 0,

    -- Caching
    cache_hit           Bool                DEFAULT false,

    -- Provider fallback
    fallback_used       Bool                DEFAULT false,
    original_provider   LowCardinality(String) DEFAULT '',
    fallback_provider   LowCardinality(String) DEFAULT '',

    -- PII detection
    pii_detected_count  UInt16              DEFAULT 0,

    -- TTS / audio (Phase 2 — ICP Gap 1)
    -- For TTS requests this holds character count; for LLM requests it is 0.
    input_characters    UInt32              DEFAULT 0,

    -- Agent run tracking (Phase 2 — ICP Gap 4)
    agent_run_id        String              DEFAULT '',  -- X-Preto-Agent-Run-Id header value

    -- Context window utilization (Phase 2 — ICP Gap 5)
    -- Percentage 0–100: prompt_tokens / model_context_window * 100
    context_utilization_pct Float32         DEFAULT 0

) ENGINE = MergeTree()
PARTITION BY toYYYYMM(timestamp)
ORDER BY (workspace_id, timestamp, request_id)
TTL timestamp + INTERVAL 90 DAY
SETTINGS index_granularity = 8192;

-- Indexes for common filter patterns
CREATE INDEX IF NOT EXISTS idx_workspace   ON llm_requests (workspace_id)    TYPE bloom_filter GRANULARITY 1;
CREATE INDEX IF NOT EXISTS idx_model       ON llm_requests (model)            TYPE bloom_filter GRANULARITY 1;
CREATE INDEX IF NOT EXISTS idx_provider    ON llm_requests (provider)         TYPE bloom_filter GRANULARITY 1;
CREATE INDEX IF NOT EXISTS idx_prompt_hash ON llm_requests (prompt_hash)      TYPE bloom_filter GRANULARITY 1;
CREATE INDEX IF NOT EXISTS idx_feature     ON llm_requests (feature)          TYPE bloom_filter GRANULARITY 1;
CREATE INDEX IF NOT EXISTS idx_end_user    ON llm_requests (end_user_id)      TYPE bloom_filter GRANULARITY 1;
CREATE INDEX IF NOT EXISTS idx_environment ON llm_requests (environment)      TYPE bloom_filter GRANULARITY 1;
CREATE INDEX IF NOT EXISTS idx_agent_run   ON llm_requests (agent_run_id)     TYPE bloom_filter GRANULARITY 1;
CREATE INDEX IF NOT EXISTS idx_routing     ON llm_requests (routing_applied)  TYPE bloom_filter GRANULARITY 1;
CREATE INDEX IF NOT EXISTS idx_cache_hit   ON llm_requests (cache_hit)        TYPE bloom_filter GRANULARITY 1;

-- Step 4: Recreate llm_prompts
--
-- Prompt/completion text stored separately so it can be TTL-deleted independently
-- when a workspace disables logging (GDPR right-to-erasure).
-- pipeline.go:writePrompts() inserts: request_id, workspace_id, timestamp, prompt, completion
--
-- Deletion mechanism: the Python API's delete_disabled_prompts_task sets
-- deleted_at = now() for rows belonging to workspaces that opt out of logging.
-- ClickHouse TTL then physically removes those rows once deleted_at has passed.
-- The default of '2999-12-31' means rows are never deleted unless explicitly marked.
CREATE TABLE llm_prompts (
    request_id      String          NOT NULL,
    workspace_id    UInt32          NOT NULL,
    timestamp       DateTime64(3)   NOT NULL,
    prompt          String          DEFAULT '',
    completion      String          DEFAULT '',

    -- GDPR: set to now() via Python API to schedule row for deletion.
    -- Default far-future value means rows survive until explicitly marked.
    deleted_at      DateTime        DEFAULT toDateTime('2999-12-31 00:00:00', 'UTC')

) ENGINE = MergeTree()
PARTITION BY toYYYYMM(timestamp)
ORDER BY (workspace_id, timestamp, request_id)
TTL deleted_at
SETTINGS index_granularity = 8192;

CREATE INDEX IF NOT EXISTS idx_prompts_workspace ON llm_prompts (workspace_id) TYPE bloom_filter GRANULARITY 1;
