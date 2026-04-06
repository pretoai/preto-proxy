-- Migration 013: Phase 3.1 PII masking columns + metrics aggregation
--
-- Adds per-request PII entity columns to llm_requests (written by the proxy
-- after a successful piiClient.ScanAndMask call), creates the pii_masking_audit
-- audit trail table, and extends llm_metrics_hourly with PII aggregation columns.
--
-- Depends on:
--   008_phase31_pii_audit.sql  — guardrail columns already on llm_requests
--   011_add_cache_hit.sql      — current llm_metrics_hourly schema
--
-- All column additions use IF NOT EXISTS — safe to re-run.

-- ============================================================
-- 1. Per-request PII summary columns on llm_requests
-- ============================================================

ALTER TABLE llm_requests
    ADD COLUMN IF NOT EXISTS pii_entities_detected  Array(String) DEFAULT [],
    ADD COLUMN IF NOT EXISTS pii_entities_masked    Array(String) DEFAULT [],
    ADD COLUMN IF NOT EXISTS pii_entity_count       UInt16        DEFAULT 0,
    ADD COLUMN IF NOT EXISTS document_type          Nullable(String),
    ADD COLUMN IF NOT EXISTS document_ocr_performed UInt8         DEFAULT 0;

-- ============================================================
-- 2. PII masking audit table
-- One row per detected PII entity per request.
-- TTL: 730 days (2 years) for DPDP Act compliance.
-- ============================================================

CREATE TABLE IF NOT EXISTS pii_masking_audit (
    audit_id                UUID            DEFAULT generateUUIDv4(),
    preto_request_id        String,
    workspace_id            UInt32,
    timestamp               DateTime64(3)   DEFAULT now(),
    entity_type             LowCardinality(String),
    entity_value_masked     String,
    entity_value_encrypted  String          DEFAULT '',
    confidence_score        Float32,
    masking_action          LowCardinality(String),
    rule_level              LowCardinality(String),
    masking_strategy        LowCardinality(String),
    document_type           LowCardinality(String) DEFAULT '',
    feature_tag             String          DEFAULT '',
    ocr_performed           UInt8           DEFAULT 0,
    created_at              DateTime64(3)   DEFAULT now()
)
ENGINE = MergeTree()
PARTITION BY toYYYYMM(timestamp)
ORDER BY (workspace_id, timestamp, audit_id)
TTL toDateTime(timestamp) + INTERVAL 730 DAY;

-- ============================================================
-- 3. Extend llm_metrics_hourly with PII agg columns
--
-- Migrations 010/011 replaced the SummingMergeTree MV with a
-- backing table (llm_metrics_hourly) + separate MV (llm_metrics_hourly_mv).
-- We need to add PII agg columns to the backing table and update the MV.
-- ============================================================

ALTER TABLE llm_metrics_hourly
    ADD COLUMN IF NOT EXISTS pii_detected_count         UInt64  DEFAULT 0,
    ADD COLUMN IF NOT EXISTS pii_masked_request_count   UInt64  DEFAULT 0,
    ADD COLUMN IF NOT EXISTS total_pii_entities_masked  UInt64  DEFAULT 0,
    ADD COLUMN IF NOT EXISTS ocr_request_count          UInt64  DEFAULT 0;

-- Drop and recreate the MV so future rows include PII agg columns.
-- Historical data in the backing table is untouched; new rows get the columns.

DROP VIEW IF EXISTS llm_metrics_hourly_mv;

CREATE MATERIALIZED VIEW IF NOT EXISTS llm_metrics_hourly_mv
TO llm_metrics_hourly
AS SELECT
    workspace_id,
    toStartOfHour(timestamp)                                AS hour_timestamp,
    provider,
    model,
    count()                                                 AS request_count,
    countIf(status != 200)                                  AS error_count,
    sum(prompt_tokens)                                      AS total_prompt_tokens,
    sum(completion_tokens)                                  AS total_completion_tokens,
    sum(total_cost_cents)                                   AS total_cost_cents,
    sum(latency_ms)                                         AS sum_latency_ms,
    countIf(cache_hit = 1)                                  AS cache_hit_count,
    countIf(long_context_pricing_applied = 1)               AS long_context_request_count,
    -- Phase 3.1: PII masking aggregations
    countIf(guardrail_pii_detected = 1)                     AS pii_detected_count,
    countIf(pii_entity_count > 0)                           AS pii_masked_request_count,
    sum(toUInt64(pii_entity_count))                         AS total_pii_entities_masked,
    countIf(document_ocr_performed = 1)                     AS ocr_request_count
FROM llm_requests
GROUP BY workspace_id, hour_timestamp, provider, model;
