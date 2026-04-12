-- Migration 014: Developer AI Credit Intelligence — daemon telemetry columns
--
-- Adds columns to llm_requests that support data originating from the preto daemon
-- (Claude Code, Codex, Aider log parsing) rather than from the proxy.
--
-- Key design: all daemon telemetry flows into the SAME llm_requests table. The new
-- `source` column distinguishes proxy traffic ('proxy', default) from daemon-parsed
-- traffic ('daemon') and future provider API polling ('api_poll').
--
-- All additions use IF NOT EXISTS — safe to re-run.
--
-- Depends on: 013_pii_metrics.sql

-- ============================================================
-- 1. Source and tool identification
-- ============================================================

ALTER TABLE llm_requests
    ADD COLUMN IF NOT EXISTS source    LowCardinality(String) DEFAULT 'proxy',
    ADD COLUMN IF NOT EXISTS tool_name LowCardinality(String) DEFAULT '';

-- source values: 'proxy' (existing, default), 'daemon' (preto CLI), 'api_poll' (future)
-- tool_name values: 'claude_code', 'codex', 'aider', 'cursor', 'copilot', 'cline', 'openclaw', ''

-- ============================================================
-- 2. Session-level context (daemon only; proxied requests leave these at 0/'')
-- ============================================================

ALTER TABLE llm_requests
    ADD COLUMN IF NOT EXISTS session_id          String DEFAULT '',
    ADD COLUMN IF NOT EXISTS session_turn_number UInt16 DEFAULT 0,
    ADD COLUMN IF NOT EXISTS session_total_turns UInt16 DEFAULT 0;

-- session_id: Claude Code sessionId UUID, or daemon-generated UUID per session
-- session_turn_number: 1-based position of this request within the session
-- session_total_turns: total turns; 0 while session is in progress, set on session end

-- ============================================================
-- 3. Context window utilization per turn
-- ============================================================

ALTER TABLE llm_requests
    ADD COLUMN IF NOT EXISTS context_tokens_at_turn UInt32 DEFAULT 0;

-- Cumulative context (prompt) tokens at this turn, including cached prefixes.
-- Enables context-growth analysis: peak context, context reset detection.

-- ============================================================
-- 4. Prompt cache tokens (Claude Code reports these separately)
-- ============================================================

ALTER TABLE llm_requests
    ADD COLUMN IF NOT EXISTS cache_read_tokens  UInt32 DEFAULT 0,
    ADD COLUMN IF NOT EXISTS cache_write_tokens UInt32 DEFAULT 0;

-- cache_read_tokens:  tokens served from Anthropic prompt cache (cache_read_input_tokens)
-- cache_write_tokens: tokens written to cache this turn (cache_creation_input_tokens)
-- For proxy requests these remain 0; proxy's existing cache_hit Bool is coarser.

-- ============================================================
-- 5. File and command activity (extracted from tool calls)
-- ============================================================

ALTER TABLE llm_requests
    ADD COLUMN IF NOT EXISTS files_read    Array(String) DEFAULT [],
    ADD COLUMN IF NOT EXISTS files_written Array(String) DEFAULT [],
    ADD COLUMN IF NOT EXISTS commands_run  Array(String) DEFAULT [];

-- Relative file paths only (e.g. 'src/auth/jwt.ts'). Never absolute paths.
-- commands_run: Bash tool commands executed in this turn (not output — just command strings).

-- ============================================================
-- 6. Billing context (for developer plan-aware analytics)
-- ============================================================

ALTER TABLE llm_requests
    ADD COLUMN IF NOT EXISTS plan_type    LowCardinality(String) DEFAULT '',
    ADD COLUMN IF NOT EXISTS billing_mode LowCardinality(String) DEFAULT '';

-- plan_type:    'pro', 'max5', 'max20', 'api', 'free', 'copilot_pro', 'cursor_pro', ''
-- billing_mode: 'subscription', 'api_key', 'extra_usage', 'included', ''

-- ============================================================
-- 7. Skip indexes for efficient per-source / per-tool queries
-- ============================================================

ALTER TABLE llm_requests
    ADD INDEX IF NOT EXISTS idx_source    source    TYPE set(10) GRANULARITY 4,
    ADD INDEX IF NOT EXISTS idx_tool_name tool_name TYPE set(20) GRANULARITY 4,
    ADD INDEX IF NOT EXISTS idx_session_id session_id TYPE bloom_filter(0.01) GRANULARITY 4;
