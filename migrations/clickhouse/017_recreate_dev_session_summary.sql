-- Migration 017: Recreate dev_session_summary with additional aggregate columns
--
-- Migration 015 created the MV without peak_context_pct, total_tool_calls, git_branch,
-- and project_hash (added in migration 016). ClickHouse does not support ALTER COLUMN
-- on materialized views — the view must be dropped and recreated.
--
-- This migration:
--   1. DROPs the existing dev_session_summary view (and its backing .inner table)
--   2. Recreates it with all required columns
--   3. Uses POPULATE to backfill from existing llm_requests rows
--
-- NOTE: POPULATE locks the source table briefly during backfill. Run during low-traffic
-- window. The backfill only covers rows already in llm_requests; new rows are
-- captured automatically after the view is recreated.
--
-- Depends on: 014_developer_columns.sql, 016_dev_additional_columns.sql
--
-- Updated query template (use Merge() functions):
--   SELECT
--       workspace_id, tool_name, session_id, project_hash,
--       minMerge(session_start)              AS session_start,
--       maxMerge(session_end)                AS session_end,
--       countMerge(total_turns)              AS total_turns,
--       sumMerge(total_input_tokens)         AS total_input_tokens,
--       sumMerge(total_output_tokens)        AS total_output_tokens,
--       sumMerge(total_cache_read_tokens)    AS total_cache_read_tokens,
--       sumMerge(total_cache_write_tokens)   AS total_cache_write_tokens,
--       sumMerge(total_cost_cents)           AS total_cost_cents,
--       maxMerge(peak_context_pct)           AS peak_context_pct,
--       maxMerge(peak_context_tokens)        AS peak_context_tokens,
--       countMerge(compaction_count)         AS compaction_count,
--       sumMerge(total_tool_calls)           AS total_tool_calls,
--       groupUniqArrayMerge(models_used)     AS models_used,
--       groupUniqArrayMerge(all_files_read)  AS all_files_read,
--       anyMerge(git_branch)                 AS git_branch,
--       anyMerge(plan_type)                  AS plan_type,
--       anyMerge(billing_mode)               AS billing_mode
--   FROM dev_session_summary
--   WHERE workspace_id = {ws_id:UInt32}
--   GROUP BY workspace_id, tool_name, session_id, project_hash

DROP TABLE IF EXISTS dev_session_summary;

CREATE MATERIALIZED VIEW dev_session_summary
ENGINE = AggregatingMergeTree()
PARTITION BY toYYYYMM(minState(timestamp))
ORDER BY (workspace_id, tool_name, session_id)
POPULATE
AS SELECT
    workspace_id,
    tool_name,
    session_id,
    project_hash,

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

    -- Context: both absolute tokens and percentage
    maxState(context_tokens_at_turn)         AS peak_context_tokens,
    maxState(context_window_pct)             AS peak_context_pct,

    -- Compaction events
    countIfState(is_compaction = 1)          AS compaction_count,

    -- Tool calls count
    sumState(tool_calls_count)               AS total_tool_calls,

    -- Model diversity
    groupUniqArrayState(model)               AS models_used,

    -- File activity (flatten arrays across turns)
    groupUniqArrayState(arrayJoin(if(length(files_read) > 0, files_read, [''])))    AS all_files_read,
    groupUniqArrayState(arrayJoin(if(length(files_written) > 0, files_written, ['']))) AS all_files_written,

    -- Git context (take any non-empty value for the session)
    anyState(git_branch)                     AS git_branch,

    -- Billing context
    anyState(plan_type)                      AS plan_type,
    anyState(billing_mode)                   AS billing_mode

FROM llm_requests
WHERE source IN ('daemon', 'api_poll')
  AND session_id != ''
GROUP BY workspace_id, tool_name, session_id, project_hash;
