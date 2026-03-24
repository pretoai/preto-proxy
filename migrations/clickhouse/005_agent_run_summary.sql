-- Migration 005: Agent run summary materialized view (ICP Gap 4)
--
-- Aggregates per-request rows into one summary row per agent run, keyed by
-- (workspace_id, agent_run_id). Populated only for requests where
-- agent_run_id != '' (set via the X-Preto-Agent-Run-Id header).
--
-- Uses AggregatingMergeTree so that partial aggregates from concurrent inserts
-- are merged correctly in the background. Query the view with Merge() functions:
--
--   SELECT
--       workspace_id,
--       agent_run_id,
--       minMerge(started_at)           AS started_at,
--       maxMerge(ended_at)             AS ended_at,
--       countMerge(request_count)      AS request_count,
--       sumMerge(total_cost_cents)     AS total_cost_cents,
--       sumMerge(total_prompt_tokens)  AS total_prompt_tokens,
--       groupUniqArrayMerge(models_used)   AS models_used,
--       anyMerge(feature_tag)          AS feature_tag
--   FROM agent_run_summary
--   WHERE workspace_id = {ws_id:UInt32}
--   GROUP BY workspace_id, agent_run_id
--
-- Depends on: 003_add_routing_columns.sql

CREATE MATERIALIZED VIEW IF NOT EXISTS agent_run_summary
ENGINE = AggregatingMergeTree()
PARTITION BY toYYYYMM(minState(timestamp))
ORDER BY (workspace_id, agent_run_id)
AS SELECT
    workspace_id,
    agent_run_id,
    minState(timestamp)             AS started_at,
    maxState(timestamp)             AS ended_at,
    countState()                    AS request_count,
    sumState(total_cost_cents)      AS total_cost_cents,
    sumState(prompt_tokens)         AS total_prompt_tokens,
    sumState(completion_tokens)     AS total_completion_tokens,
    groupUniqArrayState(model)      AS models_used,
    groupUniqArrayState(provider)   AS providers_used,
    anyState(feature)               AS feature_tag
FROM llm_requests
WHERE agent_run_id != ''
GROUP BY workspace_id, agent_run_id;
