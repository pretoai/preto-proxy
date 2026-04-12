-- Migration 015: Developer session summary materialized view
--
-- Aggregates per-turn rows from the daemon into one summary row per coding session,
-- keyed by (workspace_id, tool_name, session_id). Only populated for rows where
-- source IN ('daemon', 'api_poll') AND session_id != ''.
--
-- Uses AggregatingMergeTree so partial aggregates from concurrent inserts are merged
-- correctly in the background. Query with Merge() aggregate functions:
--
--   SELECT
--       workspace_id,
--       tool_name,
--       session_id,
--       minMerge(session_start)             AS session_start,
--       maxMerge(session_end)               AS session_end,
--       countMerge(total_turns)             AS total_turns,
--       sumMerge(total_input_tokens)        AS total_input_tokens,
--       sumMerge(total_output_tokens)       AS total_output_tokens,
--       sumMerge(total_cache_read_tokens)   AS total_cache_read_tokens,
--       sumMerge(total_cache_write_tokens)  AS total_cache_write_tokens,
--       sumMerge(total_cost_cents)          AS total_cost_cents,
--       maxMerge(peak_context_tokens)       AS peak_context_tokens,
--       groupUniqArrayMerge(models_used)    AS models_used,
--       groupUniqArrayMerge(all_files_read)    AS all_files_read,
--       groupUniqArrayMerge(all_files_written) AS all_files_written,
--       anyMerge(plan_type)                 AS plan_type,
--       anyMerge(billing_mode)              AS billing_mode
--   FROM dev_session_summary
--   WHERE workspace_id = {ws_id:UInt32}
--   GROUP BY workspace_id, tool_name, session_id
--
-- Depends on: 014_developer_columns.sql

CREATE MATERIALIZED VIEW IF NOT EXISTS dev_session_summary
ENGINE = AggregatingMergeTree()
PARTITION BY toYYYYMM(minState(timestamp))
ORDER BY (workspace_id, tool_name, session_id)
AS SELECT
    workspace_id,
    tool_name,
    session_id,

    -- Session timing
    minState(timestamp)                      AS session_start,
    maxState(timestamp)                      AS session_end,

    -- Turn count
    countState()                             AS total_turns,

    -- Token aggregates
    sumState(prompt_tokens)                  AS total_input_tokens,
    sumState(completion_tokens)              AS total_output_tokens,
    sumState(cache_read_tokens)              AS total_cache_read_tokens,
    sumState(cache_write_tokens)             AS total_cache_write_tokens,

    -- Cost
    sumState(total_cost_cents)               AS total_cost_cents,

    -- Context window
    maxState(context_tokens_at_turn)         AS peak_context_tokens,

    -- Model diversity
    groupUniqArrayState(model)               AS models_used,

    -- File activity (flatten arrays across turns)
    groupUniqArrayState(arrayJoin(if(length(files_read) > 0,    files_read,    [''])))  AS all_files_read,
    groupUniqArrayState(arrayJoin(if(length(files_written) > 0, files_written, ['']))) AS all_files_written,

    -- Billing context (stable within a session; take first non-empty value)
    anyState(plan_type)                      AS plan_type,
    anyState(billing_mode)                   AS billing_mode

FROM llm_requests
WHERE source IN ('daemon', 'api_poll')
  AND session_id != ''
GROUP BY workspace_id, tool_name, session_id;
