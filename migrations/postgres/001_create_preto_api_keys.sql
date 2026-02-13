-- This migration references the existing preto-api schema
-- We're documenting the expected schema for preto_api_keys table

-- The preto-api should have already created this table
-- This file documents the expected schema for reference

/*
CREATE TABLE IF NOT EXISTS preto_api_keys (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    workspace_id UUID NOT NULL,
    key_hash VARCHAR(64) NOT NULL UNIQUE,
    key_prefix VARCHAR(16) NOT NULL,
    name VARCHAR(255) NOT NULL,
    is_active BOOLEAN NOT NULL DEFAULT true,
    last_used_at TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),

    CONSTRAINT fk_workspace
        FOREIGN KEY (workspace_id)
        REFERENCES workspaces(id)
        ON DELETE CASCADE
);

CREATE INDEX IF NOT EXISTS idx_preto_api_keys_workspace_id ON preto_api_keys(workspace_id);
CREATE INDEX IF NOT EXISTS idx_preto_api_keys_key_hash ON preto_api_keys(key_hash);
CREATE INDEX IF NOT EXISTS idx_preto_api_keys_is_active ON preto_api_keys(is_active);
*/

-- Verify the table exists
DO $$
BEGIN
    IF NOT EXISTS (SELECT 1 FROM information_schema.tables WHERE table_name = 'preto_api_keys') THEN
        RAISE EXCEPTION 'Table preto_api_keys does not exist. Please run preto-api migrations first.';
    END IF;
END $$;
