-- Migration 008: Phase 3.1 PII Masking audit trail
-- Adds pii_masking_audit table for DPDP Act compliance, and extends llm_requests
-- with per-request PII detection metadata.
--
-- Safe to run on existing tables: IF NOT EXISTS / ADD COLUMN IF NOT EXISTS
-- prevents errors on re-run.

-- ============================================================
-- New table: pii_masking_audit
-- Stores one row per detected+masked entity per request.
-- TTL: 730 days (2 years) for DPDP Act compliance.
-- ============================================================

CREATE TABLE IF NOT EXISTS pii_masking_audit (
    audit_id            UUID            DEFAULT generateUUIDv4(),
    preto_request_id    String,
    workspace_id        UInt32,
    timestamp           DateTime64(3)   DEFAULT now(),

    -- Entity detection
    entity_type         LowCardinality(String),  -- e.g. "PAN", "AADHAAR", "EMAIL_ADDRESS"
    entity_value_masked String,                   -- masked value e.g. "[PAN_REDACTED]"
    entity_value_encrypted String DEFAULT '',     -- AES-256 encrypted original (empty if detect_only)
    confidence_score    Float32,

    -- Masking decision
    masking_action      LowCardinality(String),  -- "redact" | "hash" | "partial_mask" | "detect_only"
    rule_level          LowCardinality(String),  -- "workspace" | "document_type" | "feature_tag"
    masking_strategy    LowCardinality(String),  -- "redact" | "hash" | "partial_mask"

    -- Context
    document_type       LowCardinality(String) DEFAULT '',  -- e.g. "pan_card", "passport"
    feature_tag         String DEFAULT '',                   -- X-Preto-Feature value
    ocr_performed       UInt8 DEFAULT 0,                     -- 1 if this came from document OCR

    created_at          DateTime64(3)   DEFAULT now()
)
ENGINE = MergeTree()
PARTITION BY toYYYYMM(timestamp)
ORDER BY (workspace_id, timestamp, audit_id)
TTL toDateTime(timestamp) + INTERVAL 730 DAY;

-- ============================================================
-- Extend llm_requests with per-request PII summary columns
-- ============================================================

ALTER TABLE llm_requests
    ADD COLUMN IF NOT EXISTS pii_entities_detected Array(String) DEFAULT [],
    ADD COLUMN IF NOT EXISTS pii_entities_masked   Array(String) DEFAULT [],
    ADD COLUMN IF NOT EXISTS pii_entity_count      UInt16        DEFAULT 0,
    ADD COLUMN IF NOT EXISTS document_type         Nullable(String),
    ADD COLUMN IF NOT EXISTS document_ocr_performed UInt8        DEFAULT 0;

-- ============================================================
-- Rebuild llm_metrics_hourly to include PII agg columns
-- ============================================================

DROP VIEW IF EXISTS llm_metrics_hourly;

CREATE MATERIALIZED VIEW llm_metrics_hourly
ENGINE = SummingMergeTree()
ORDER BY (workspace_id, provider, model, hour)
POPULATE AS
SELECT
    workspace_id,
    provider,
    model,
    toStartOfHour(timestamp)                            AS hour,
    count()                                             AS request_count,
    countIf(status = 200)                               AS success_count,
    countIf(status != 200)                              AS error_count,
    countIf(status = 429)                               AS rate_limit_count,
    sum(prompt_tokens)                                  AS total_prompt_tokens,
    sum(completion_tokens)                              AS total_completion_tokens,
    sum(total_tokens)                                   AS total_tokens,
    sum(total_cost_cents)                               AS total_cost_cents,
    sum(prompt_cost_cents)                              AS total_prompt_cost_cents,
    sum(completion_cost_cents)                          AS total_completion_cost_cents,
    sum(thinking_tokens)                                AS total_thinking_tokens,
    countIf(routing_applied = true)                     AS routed_requests,
    sumIf(r.total_cost_cents, r.routing_applied = 1)    AS routed_cost_cents,
    countIf(cache_hit = true)                           AS cache_hit_count,
    countIf(is_streaming = true)                        AS streaming_count,
    sum(latency_ms)                                     AS sum_latency_ms,
    max(latency_ms)                                     AS max_latency_ms,
    sum(ttfb_ms)                                        AS sum_ttfb_ms,
    countIf(guardrail_status = 'flagged')               AS guardrail_flagged_count,
    countIf(guardrail_status = 'blocked')               AS guardrail_blocked_count,
    countIf(guardrail_pii_detected = 1)                 AS pii_detected_count,
    countIf(pii_entity_count > 0)                       AS pii_masked_request_count,
    sum(pii_entity_count)                               AS total_pii_entities_masked,
    countIf(document_ocr_performed = 1)                 AS ocr_request_count
FROM llm_requests AS r
GROUP BY r.workspace_id, r.provider, r.model, hour;
