-- This migration references the existing preto-api schema
-- We're documenting the expected schema for stored_provider_keys table

-- The preto-api should have already created this table
-- This file documents the expected schema for reference

/*
CREATE TABLE IF NOT EXISTS stored_provider_keys (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    workspace_id UUID NOT NULL,
    provider VARCHAR(50) NOT NULL,
    encrypted_key TEXT NOT NULL,
    is_active BOOLEAN NOT NULL DEFAULT true,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),

    CONSTRAINT fk_workspace
        FOREIGN KEY (workspace_id)
        REFERENCES workspaces(id)
        ON DELETE CASCADE,

    CONSTRAINT unique_workspace_provider
        UNIQUE(workspace_id, provider)
);

CREATE INDEX IF NOT EXISTS idx_stored_provider_keys_workspace_id ON stored_provider_keys(workspace_id);
CREATE INDEX IF NOT EXISTS idx_stored_provider_keys_provider ON stored_provider_keys(provider);
*/

-- Verify the table exists
DO $$
BEGIN
    IF NOT EXISTS (SELECT 1 FROM information_schema.tables WHERE table_name = 'stored_provider_keys') THEN
        RAISE EXCEPTION 'Table stored_provider_keys does not exist. Please run preto-api migrations first.';
    END IF;
END $$;
