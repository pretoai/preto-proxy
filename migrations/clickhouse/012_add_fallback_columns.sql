-- Gap 4: Fallback routing tracking columns.
--
-- Adds fallback_applied, fallback_model, and fallback_attempts to llm_requests.
-- fallback_used and fallback_provider already exist from Phase 1 (routing columns).
-- These additional columns capture per-attempt details for the analytics UI.
--
-- All columns are additive with DEFAULT values — safe for zero-downtime deployment.

ALTER TABLE llm_requests
    ADD COLUMN IF NOT EXISTS fallback_model LowCardinality(String) DEFAULT '',
    ADD COLUMN IF NOT EXISTS fallback_attempts UInt8 DEFAULT 0;

-- Note: fallback_used (UInt8) and fallback_provider (LowCardinality(String))
-- already exist from migration 003_add_routing_columns.sql
