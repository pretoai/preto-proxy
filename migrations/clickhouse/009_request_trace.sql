-- Migration 009: Request Trace View — per-stage timestamp columns
-- Adds per-pipeline-stage timestamps, header capture, and encrypted original prompt
-- to llm_requests to power the Request Trace View feature.
--
-- All new columns use IF NOT EXISTS and safe defaults so this is re-runnable.
-- The llm_metrics_hourly materialized view does NOT need changes — trace data
-- is queried per-request only, never aggregated.

-- ============================================================
-- Per-stage timestamps (milliseconds relative to request start)
-- 0.0 = stage was skipped (e.g. PII masking when disabled)
-- ============================================================

ALTER TABLE llm_requests
    ADD COLUMN IF NOT EXISTS ts_auth_completed_ms        Float64 DEFAULT 0.0,
    ADD COLUMN IF NOT EXISTS ts_pii_masking_started_ms   Float64 DEFAULT 0.0,
    ADD COLUMN IF NOT EXISTS ts_pii_masking_completed_ms Float64 DEFAULT 0.0,
    ADD COLUMN IF NOT EXISTS ts_upstream_sent_ms         Float64 DEFAULT 0.0,
    ADD COLUMN IF NOT EXISTS ts_upstream_received_ms     Float64 DEFAULT 0.0,
    ADD COLUMN IF NOT EXISTS ts_response_forwarded_ms    Float64 DEFAULT 0.0;

-- ============================================================
-- Full request/response headers as JSON strings
-- Auth headers are redacted before storage: Authorization → [REDACTED]
-- ============================================================

ALTER TABLE llm_requests
    ADD COLUMN IF NOT EXISTS request_headers_json  Nullable(String),
    ADD COLUMN IF NOT EXISTS response_headers_json Nullable(String);

-- ============================================================
-- Pre-masking original prompt (AES-256 encrypted)
-- Only populated when PII masking is in "enforce" mode AND
-- prompt_logging_enabled is true for the workspace.
-- Decryption requires Owner role API call.
-- ============================================================

ALTER TABLE llm_requests
    ADD COLUMN IF NOT EXISTS prompt_content_original_encrypted Nullable(String);
