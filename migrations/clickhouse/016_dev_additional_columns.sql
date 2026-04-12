-- Migration 016: Add missing developer telemetry columns to llm_requests
-- These columns were specified in Step 3 but absent from migration 014.
-- Columns:
--   context_window_pct  — % of context window used at this turn (0-100 float)
--   tool_calls_count    — number of tool_use blocks in the assistant turn
--   git_branch          — git branch being worked on (from daemon session metadata)
--   project_hash        — SHA-256 hash of project directory (canonical spec name;
--                         the daemon sends project_path_hash which maps here)
--   is_compaction       — true if this turn is a context compaction event

ALTER TABLE llm_requests
    ADD COLUMN IF NOT EXISTS context_window_pct Float32 DEFAULT 0,
    ADD COLUMN IF NOT EXISTS tool_calls_count   UInt16  DEFAULT 0,
    ADD COLUMN IF NOT EXISTS git_branch         String  DEFAULT '',
    ADD COLUMN IF NOT EXISTS project_hash       String  DEFAULT '',
    ADD COLUMN IF NOT EXISTS is_compaction      UInt8   DEFAULT 0;

ALTER TABLE llm_requests
    ADD INDEX IF NOT EXISTS idx_project_hash project_hash TYPE set(1000) GRANULARITY 4;
