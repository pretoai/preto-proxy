-- Table for storing LLM request logs
CREATE TABLE IF NOT EXISTS llm_requests (
    request_id UUID,
    workspace_id UUID NOT NULL,

    -- Timestamps
    request_timestamp DateTime64(3) NOT NULL,
    response_timestamp DateTime64(3),

    -- Request metadata
    provider String NOT NULL,
    endpoint String NOT NULL,
    method String NOT NULL,
    http_status UInt16,

    -- Model information
    model_requested String NOT NULL,
    model_used String,

    -- Token usage
    prompt_tokens UInt32 DEFAULT 0,
    completion_tokens UInt32 DEFAULT 0,
    total_tokens UInt32 DEFAULT 0,

    -- Cost
    cost_usd Float64 DEFAULT 0.0,

    -- Request/Response details
    prompt_hash String,
    is_streaming Boolean DEFAULT false,
    stream_options String DEFAULT '',

    -- Error tracking
    status String NOT NULL,  -- 'success' or 'error'
    error_type String DEFAULT '',
    error_message String DEFAULT '',

    -- Performance metrics
    latency_ms UInt32,

    -- Headers (selected)
    user_agent String DEFAULT '',

    -- Prompts (optional, controlled by workspace settings)
    prompt_text String DEFAULT '',
    completion_text String DEFAULT '',

    -- Metadata
    created_at DateTime64(3) DEFAULT now64(3)
) ENGINE = MergeTree()
PARTITION BY toYYYYMM(request_timestamp)
ORDER BY (workspace_id, request_timestamp, request_id)
TTL request_timestamp + INTERVAL 90 DAY
SETTINGS index_granularity = 8192;

-- Index for workspace queries
CREATE INDEX IF NOT EXISTS idx_workspace_id ON llm_requests (workspace_id) TYPE bloom_filter GRANULARITY 1;

-- Index for model queries
CREATE INDEX IF NOT EXISTS idx_model ON llm_requests (model_requested) TYPE bloom_filter GRANULARITY 1;

-- Index for status queries
CREATE INDEX IF NOT EXISTS idx_status ON llm_requests (status) TYPE bloom_filter GRANULARITY 1;

-- Index for prompt hash (cache hit detection)
CREATE INDEX IF NOT EXISTS idx_prompt_hash ON llm_requests (prompt_hash) TYPE bloom_filter GRANULARITY 1;
