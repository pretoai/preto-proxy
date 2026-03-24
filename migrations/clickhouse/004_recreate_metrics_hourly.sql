-- Migration 004: Recreate llm_metrics_hourly and llm_metrics_daily materialized views.
--
-- The original 002_create_metrics_hourly.sql was written against the old schema
-- (cost_usd, request_timestamp, no routing/TTS/agent columns).
-- This migration recreates both views to:
--   1. Use the new column names (timestamp, total_cost_cents, model, feature, environment)
--   2. Add routing aggregations for the auto-routing savings dashboard
--   3. Add TTS character aggregations for Voice AI cost breakdown
--   4. Add cache hit aggregations
--   5. Include feature and environment in the GROUP BY so the Python API can
--      query "cost by feature" and "cost by environment" without scanning raw rows
--
-- ClickHouse alias-conflict note:
--   `sum(X) AS X` creates an alias with the same name as the source column.
--   Any later aggregate in the SAME SELECT that references X will then resolve X
--   to the alias (= the aggregated value), producing a nested-aggregation error.
--   Fix: compute `total_cost_cents` from its components (prompt + completion),
--   whose aliases differ from their column names. Also SET prefer_column_name_to_alias
--   as a belt-and-suspenders safeguard.
--
-- Depends on: 003_add_routing_columns.sql (llm_requests must exist first)

-- Make column names take priority over aliases within the same SELECT.
-- Guards against ClickHouse resolving column refs to same-named aliases.
SET prefer_column_name_to_alias = 1;

-- Drop old views if they were not already dropped by migration 003
DROP VIEW IF EXISTS llm_metrics_hourly;
DROP VIEW IF EXISTS llm_metrics_daily;

-- ─────────────────────────────────────────────────────────────────────────────
-- Hourly materialized view
-- SummingMergeTree automatically sums numeric columns on background merges,
-- so dashboard queries can do SUM() over the pre-aggregated rows instead of
-- scanning all raw requests.
-- ─────────────────────────────────────────────────────────────────────────────
CREATE MATERIALIZED VIEW llm_metrics_hourly
ENGINE = SummingMergeTree()
PARTITION BY toYYYYMM(hour_timestamp)
ORDER BY (workspace_id, provider, model, feature, environment, hour_timestamp)
AS
SELECT
    workspace_id,
    provider,
    model,                              -- actual model used (post-routing)
    model_requested,                    -- original model requested by client
    feature,                            -- X-Preto-Feature tag
    environment,                        -- X-Preto-Environment tag
    toStartOfHour(timestamp)    AS hour_timestamp,

    -- Volume
    count()                     AS request_count,

    -- Token aggregations
    sum(prompt_tokens)          AS total_prompt_tokens,
    sum(completion_tokens)      AS total_completion_tokens,
    sum(total_tokens)           AS total_tokens,

    -- Cost aggregations (integer cents — convert to USD in application layer)
    -- NOTE: expressed as prompt+completion rather than total_cost_cents directly
    -- to avoid alias-collision with any subsequent aggregates referencing the
    -- same column name. Mathematically identical: total = prompt + completion.
    sum(prompt_cost_cents + completion_cost_cents)   AS total_cost_cents,
    sum(prompt_cost_cents)                           AS total_prompt_cost_cents,
    sum(completion_cost_cents)                       AS total_completion_cost_cents,

    -- TTS / audio aggregations (ICP Gap 1)
    sum(input_characters)               AS total_input_characters,

    -- HTTP status breakdown
    countIf(status >= 200 AND status < 300)  AS success_count,
    countIf(status >= 400)                   AS error_count,
    countIf(status = 429)                    AS rate_limit_count,

    -- Routing aggregations (Phase 1 — auto-routing savings dashboard)
    countIf(routing_applied = true)          AS routed_requests,
    -- routed_cost_cents: use component columns (prompt+completion) so ClickHouse
    -- doesn't confuse this with the total_cost_cents alias defined above.
    sum((prompt_cost_cents + completion_cost_cents) * toUInt32(routing_applied)) AS routed_cost_cents,

    -- Cache aggregations
    countIf(cache_hit = true)                AS cache_hit_count,

    -- Streaming
    countIf(is_streaming = true)             AS streaming_count,

    -- Performance metrics
    -- avg() is NOT summable in SummingMergeTree; store sum+count and compute
    -- the average in the application layer as sum_latency / request_count.
    sum(toUInt64(latency_ms))           AS sum_latency_ms,
    sum(toUInt64(ttfb_ms))              AS sum_ttfb_ms,
    max(latency_ms)                     AS max_latency_ms,

    -- PII
    sum(toUInt32(pii_detected_count))   AS total_pii_detected,

    -- Context window utilization (ICP Gap 5)
    -- avg() is not summable; store sum+count and compute avg in app layer.
    -- High-utilization count is directly summable.
    sum(toFloat64(context_utilization_pct)) AS sum_context_utilization_pct,
    countIf(context_utilization_pct > 80)   AS high_context_utilization_count

FROM llm_requests
GROUP BY
    workspace_id,
    provider,
    model,
    model_requested,
    feature,
    environment,
    hour_timestamp;

-- ─────────────────────────────────────────────────────────────────────────────
-- Daily materialized view
-- Same structure as hourly but grouped by day for long-term trend queries.
-- ─────────────────────────────────────────────────────────────────────────────
CREATE MATERIALIZED VIEW llm_metrics_daily
ENGINE = SummingMergeTree()
PARTITION BY toYYYYMM(day_timestamp)
ORDER BY (workspace_id, provider, model, feature, environment, day_timestamp)
AS
SELECT
    workspace_id,
    provider,
    model,
    model_requested,
    feature,
    environment,
    toStartOfDay(timestamp)     AS day_timestamp,

    -- Volume
    count()                     AS request_count,

    -- Token aggregations
    sum(prompt_tokens)          AS total_prompt_tokens,
    sum(completion_tokens)      AS total_completion_tokens,
    sum(total_tokens)           AS total_tokens,

    -- Cost aggregations (same alias-safe pattern as hourly view)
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

    -- Performance
    sum(toUInt64(latency_ms))           AS sum_latency_ms,
    max(latency_ms)                     AS max_latency_ms,

    -- PII
    sum(toUInt32(pii_detected_count))   AS total_pii_detected,

    -- Context window utilization (ICP Gap 5)
    sum(toFloat64(context_utilization_pct)) AS sum_context_utilization_pct,
    countIf(context_utilization_pct > 80)   AS high_context_utilization_count

FROM llm_requests
GROUP BY
    workspace_id,
    provider,
    model,
    model_requested,
    feature,
    environment,
    day_timestamp;
