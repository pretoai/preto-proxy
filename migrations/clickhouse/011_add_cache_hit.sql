-- Gap 3: Response cache hit tracking column.
--
-- Adds cache_hit to llm_requests. Set to 1 when the response was served from
-- the Redis response cache (no upstream call made). Default 0 — backward-compatible
-- with all existing rows.
--
-- Also recreates llm_metrics_hourly to include cache_hit aggregation.
-- Historical data remains in llm_requests; the new MV aggregates only future data.

ALTER TABLE llm_requests
    ADD COLUMN IF NOT EXISTS cache_hit UInt8 DEFAULT 0;

-- Drop and recreate llm_metrics_hourly to include the new cache aggregation.

DROP TABLE IF EXISTS llm_metrics_hourly;

CREATE TABLE IF NOT EXISTS llm_metrics_hourly (
    workspace_id                    UInt32,
    hour_timestamp                  DateTime,
    provider                        LowCardinality(String),
    model                           LowCardinality(String),
    request_count                   UInt64,
    error_count                     UInt64,
    total_prompt_tokens             UInt64,
    total_completion_tokens         UInt64,
    total_cost_cents                UInt64,
    sum_latency_ms                  UInt64,
    cache_hit_count                 UInt64,
    long_context_request_count      UInt64
) ENGINE = SummingMergeTree()
PARTITION BY toYYYYMM(hour_timestamp)
ORDER BY (workspace_id, hour_timestamp, provider, model);

CREATE MATERIALIZED VIEW IF NOT EXISTS llm_metrics_hourly_mv
TO llm_metrics_hourly
AS SELECT
    workspace_id,
    toStartOfHour(timestamp)                                AS hour_timestamp,
    provider,
    model,
    count()                                                 AS request_count,
    countIf(status != 200)                                 AS error_count,
    sum(prompt_tokens)                                      AS total_prompt_tokens,
    sum(completion_tokens)                                  AS total_completion_tokens,
    sum(total_cost_cents)                                   AS total_cost_cents,
    sum(latency_ms)                                         AS sum_latency_ms,
    countIf(cache_hit = 1)                                  AS cache_hit_count,
    countIf(long_context_pricing_applied = 1)               AS long_context_request_count
FROM llm_requests
GROUP BY workspace_id, hour_timestamp, provider, model;
