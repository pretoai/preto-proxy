-- Migration 007: Add thinking_tokens column for Gemini provider support
-- Gemini 2.5+ models include thinking/reasoning tokens in their responses.
-- These are billed at the output rate and already included in completion_tokens,
-- but tracked separately here for analytics and recommendation rule NEW-3
-- (Thinking Token Waste detection).
--
-- Safe to run on existing tables: IF NOT EXISTS prevents errors on re-run.
-- Default value of 0 means no thinking tokens for all historical records.

ALTER TABLE llm_requests
    ADD COLUMN IF NOT EXISTS thinking_tokens UInt32 DEFAULT 0;

-- Update the hourly materialized view to include thinking token aggregates.
-- We must drop and recreate since ClickHouse doesn't support ALTER on materialized views.

DROP VIEW IF EXISTS llm_metrics_hourly;

CREATE MATERIALIZED VIEW llm_metrics_hourly
ENGINE = SummingMergeTree()
ORDER BY (workspace_id, provider, model, hour)
POPULATE AS
SELECT
    workspace_id,
    provider,
    model,
    toStartOfHour(timestamp)                            AS hour,
    count()                                             AS request_count,
    countIf(status = 200)                               AS success_count,
    countIf(status != 200)                              AS error_count,
    countIf(status = 429)                               AS rate_limit_count,
    sum(prompt_tokens)                                  AS total_prompt_tokens,
    sum(completion_tokens)                              AS total_completion_tokens,
    sum(total_tokens)                                   AS total_tokens,
    sum(total_cost_cents)                               AS total_cost_cents,
    sum(prompt_cost_cents)                              AS total_prompt_cost_cents,
    sum(completion_cost_cents)                          AS total_completion_cost_cents,
    sum(thinking_tokens)                                AS total_thinking_tokens,
    countIf(routing_applied = true)                     AS routed_requests,
    sumIf(r.total_cost_cents, r.routing_applied = 1)    AS routed_cost_cents,
    countIf(cache_hit = true)                           AS cache_hit_count,
    countIf(is_streaming = true)                        AS streaming_count,
    sum(latency_ms)                                     AS sum_latency_ms,
    max(latency_ms)                                     AS max_latency_ms,
    sum(ttfb_ms)                                        AS sum_ttfb_ms,
    countIf(guardrail_status = 'flagged')               AS guardrail_flagged_count,
    countIf(guardrail_status = 'blocked')               AS guardrail_blocked_count,
    countIf(guardrail_pii_detected = 1)                 AS pii_detected_count
FROM llm_requests AS r
GROUP BY r.workspace_id, r.provider, r.model, hour;
