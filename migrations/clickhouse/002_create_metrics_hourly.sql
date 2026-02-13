-- Materialized view for hourly aggregated metrics
-- This enables fast dashboard queries without scanning millions of rows

CREATE MATERIALIZED VIEW IF NOT EXISTS llm_metrics_hourly
ENGINE = SummingMergeTree()
PARTITION BY toYYYYMM(hour_timestamp)
ORDER BY (workspace_id, provider, model_requested, hour_timestamp)
AS
SELECT
    workspace_id,
    provider,
    model_requested,
    status,
    toStartOfHour(request_timestamp) AS hour_timestamp,

    -- Aggregations
    count() AS request_count,
    sum(prompt_tokens) AS total_prompt_tokens,
    sum(completion_tokens) AS total_completion_tokens,
    sum(total_tokens) AS total_tokens,
    sum(cost_usd) AS total_cost_usd,

    -- Performance metrics
    avg(latency_ms) AS avg_latency_ms,
    quantile(0.50)(latency_ms) AS p50_latency_ms,
    quantile(0.95)(latency_ms) AS p95_latency_ms,
    quantile(0.99)(latency_ms) AS p99_latency_ms,
    max(latency_ms) AS max_latency_ms,

    -- Error tracking
    sumIf(1, status = 'error') AS error_count,
    sumIf(1, status = 'success') AS success_count
FROM llm_requests
GROUP BY
    workspace_id,
    provider,
    model_requested,
    status,
    hour_timestamp;

-- Daily aggregated metrics for long-term trends
CREATE MATERIALIZED VIEW IF NOT EXISTS llm_metrics_daily
ENGINE = SummingMergeTree()
PARTITION BY toYYYYMM(day_timestamp)
ORDER BY (workspace_id, provider, model_requested, day_timestamp)
AS
SELECT
    workspace_id,
    provider,
    model_requested,
    status,
    toStartOfDay(request_timestamp) AS day_timestamp,

    -- Aggregations
    count() AS request_count,
    sum(prompt_tokens) AS total_prompt_tokens,
    sum(completion_tokens) AS total_completion_tokens,
    sum(total_tokens) AS total_tokens,
    sum(cost_usd) AS total_cost_usd,

    -- Performance metrics
    avg(latency_ms) AS avg_latency_ms,
    quantile(0.50)(latency_ms) AS p50_latency_ms,
    quantile(0.95)(latency_ms) AS p95_latency_ms,
    quantile(0.99)(latency_ms) AS p99_latency_ms,

    -- Error tracking
    sumIf(1, status = 'error') AS error_count,
    sumIf(1, status = 'success') AS success_count
FROM llm_requests
GROUP BY
    workspace_id,
    provider,
    model_requested,
    status,
    day_timestamp;
