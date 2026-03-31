-- Migration 006: Add content safety guardrail columns to llm_requests.
--
-- These columns are written by the proxy's guardrail middleware on every request
-- when guardrails are enabled for the workspace. They allow the dashboard, the
-- recommendation engine (Rules 7–15), and the playground verify_guardrails command
-- to query guardrail results without cross-table joins.
--
-- Column semantics:
--   guardrail_status      — "none" (guardrails disabled), "pass", "flagged", "blocked"
--   guardrail_pii_detected — 1 if PII was detected in the request, 0 otherwise
--   guardrail_categories  — list of detected categories, e.g. ["pii", "injection"]
--
-- Keeping guardrail results on the same row as cost, latency, and status means:
--   • Recommendation rule queries stay single-table
--   • No join overhead on high-volume analytics paths
--   • Dashboard queries get guardrail breakdown "for free" alongside cost data
--
-- Depends on: 003_add_routing_columns.sql (llm_requests must exist)

-- ─────────────────────────────────────────────────────────────────────────────
-- 1. Add guardrail columns to the raw requests table
-- ─────────────────────────────────────────────────────────────────────────────
ALTER TABLE llm_requests
    ADD COLUMN IF NOT EXISTS guardrail_status       LowCardinality(String) DEFAULT 'none',
    ADD COLUMN IF NOT EXISTS guardrail_pii_detected UInt8                  DEFAULT 0,
    ADD COLUMN IF NOT EXISTS guardrail_categories   Array(String)          DEFAULT [];

-- Bloom-filter index for fast filtering by guardrail_status on dashboard queries
-- (e.g. "show all flagged/blocked requests this week")
ALTER TABLE llm_requests
    ADD INDEX IF NOT EXISTS idx_guardrail_status guardrail_status TYPE set(10) GRANULARITY 4;

-- ─────────────────────────────────────────────────────────────────────────────
-- 2. Recreate hourly materialized view with guardrail aggregations
--
-- Drops and recreates llm_metrics_hourly to add:
--   guardrail_flagged_count  — requests flagged (observe mode: not blocked)
--   guardrail_blocked_count  — requests blocked (enforce mode)
--   pii_detected_count       — requests with PII detected
--
-- Note: llm_metrics_daily does NOT need guardrail columns — daily-level
-- guardrail analysis goes through the hourly view or raw requests.
-- ─────────────────────────────────────────────────────────────────────────────
SET prefer_column_name_to_alias = 1;

DROP VIEW IF EXISTS llm_metrics_hourly;

CREATE MATERIALIZED VIEW llm_metrics_hourly
ENGINE = SummingMergeTree()
PARTITION BY toYYYYMM(hour_timestamp)
ORDER BY (workspace_id, provider, model, feature, environment, hour_timestamp)
AS
SELECT
    workspace_id,
    provider,
    model,
    model_requested,
    feature,
    environment,
    toStartOfHour(timestamp)    AS hour_timestamp,

    -- Volume
    count()                     AS request_count,

    -- Token aggregations
    sum(prompt_tokens)          AS total_prompt_tokens,
    sum(completion_tokens)      AS total_completion_tokens,
    sum(total_tokens)           AS total_tokens,

    -- Cost aggregations (alias-safe: computed from components to avoid name collision)
    sum(prompt_cost_cents + completion_cost_cents)   AS total_cost_cents,
    sum(prompt_cost_cents)                           AS total_prompt_cost_cents,
    sum(completion_cost_cents)                       AS total_completion_cost_cents,

    -- TTS / audio aggregations
    sum(input_characters)               AS total_input_characters,

    -- HTTP status breakdown
    countIf(status >= 200 AND status < 300)  AS success_count,
    countIf(status >= 400)                   AS error_count,
    countIf(status = 429)                    AS rate_limit_count,

    -- Routing aggregations
    countIf(routing_applied = true)          AS routed_requests,
    sum((prompt_cost_cents + completion_cost_cents) * toUInt32(routing_applied)) AS routed_cost_cents,

    -- Cache aggregations
    countIf(cache_hit = true)                AS cache_hit_count,

    -- Streaming
    countIf(is_streaming = true)             AS streaming_count,

    -- Performance metrics (store sum+count; compute avg in app layer)
    sum(toUInt64(latency_ms))           AS sum_latency_ms,
    sum(toUInt64(ttfb_ms))              AS sum_ttfb_ms,
    max(latency_ms)                     AS max_latency_ms,

    -- PII (legacy column from before guardrail middleware)
    sum(toUInt32(pii_detected_count))   AS total_pii_detected,

    -- Context window utilization
    sum(toFloat64(context_utilization_pct)) AS sum_context_utilization_pct,
    countIf(context_utilization_pct > 80)   AS high_context_utilization_count,

    -- ── Guardrail aggregations (new in migration 006) ──────────────────────
    countIf(guardrail_status = 'flagged')      AS guardrail_flagged_count,
    countIf(guardrail_status = 'blocked')      AS guardrail_blocked_count,
    countIf(guardrail_pii_detected = 1)        AS pii_detected_count

FROM llm_requests
GROUP BY
    workspace_id,
    provider,
    model,
    model_requested,
    feature,
    environment,
    hour_timestamp;
