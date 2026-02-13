#!/bin/bash

set -e

# Load environment variables
if [ -f .env ]; then
    export $(cat .env | grep -v '^#' | xargs)
fi

POSTGRES_HOST=${POSTGRES_HOST:-localhost}
POSTGRES_PORT=${POSTGRES_PORT:-5432}
POSTGRES_USER=${POSTGRES_USER:-postgres}
POSTGRES_PASSWORD=${POSTGRES_PASSWORD:-postgres}
POSTGRES_DB=${POSTGRES_DB:-preto}

echo "🌱 Seeding Test Data"
echo "===================="

# Note: This assumes preto-api has already created the necessary tables
# We're just inserting test data for development

echo ""
echo "Seeding test workspace and API key..."

# Create a test workspace and API key for development
# This is a placeholder - in production, these would be created by preto-api

cat <<EOF | PGPASSWORD=$POSTGRES_PASSWORD psql -h $POSTGRES_HOST -p $POSTGRES_PORT -U $POSTGRES_USER -d $POSTGRES_DB
-- This seed script assumes preto-api has created the schema

-- Insert test data if tables exist
DO \$\$
DECLARE
    test_workspace_id integer;
BEGIN
    -- Check if workspaces table exists
    IF EXISTS (SELECT 1 FROM information_schema.tables WHERE table_name = 'workspaces') THEN
        -- Insert test workspace (if not exists)
        INSERT INTO workspaces (
            id,
            name,
            slug,
            plan,
            timezone,
            log_prompts,
            log_completions,
            is_active
        )
        VALUES (
            1,
            'Test Workspace',
            'test-workspace',
            'free',
            'UTC',
            true,
            true,
            true
        )
        ON CONFLICT (id) DO NOTHING;

        test_workspace_id := 1;
        RAISE NOTICE 'Test workspace created/exists (ID: %)', test_workspace_id;
    ELSE
        RAISE NOTICE 'Workspaces table does not exist - skipping workspace seed';
    END IF;

    -- Check if preto_api_keys table exists
    IF EXISTS (SELECT 1 FROM information_schema.tables WHERE table_name = 'preto_api_keys') THEN
        -- Insert test API key (if not exists)
        -- Key: pk_test_dev1234567890abcdefghijklmno
        -- Hash: SHA-256 of the key
        INSERT INTO preto_api_keys (
            id,
            workspace_id,
            key_hash,
            key_prefix,
            hint,
            name,
            is_active
        )
        VALUES (
            1,
            1,
            encode(sha256('pk_test_dev1234567890abcdefghijklmno'::bytea), 'hex'),
            'pk_test_',
            '...klmno',
            'Development Test Key',
            true
        )
        ON CONFLICT (key_hash) DO NOTHING;

        RAISE NOTICE 'Test API key created/exists (ID: 1)';
    ELSE
        RAISE NOTICE 'preto_api_keys table does not exist - skipping API key seed';
    END IF;

    -- Check if stored_provider_keys table exists
    IF EXISTS (SELECT 1 FROM information_schema.tables WHERE table_name = 'stored_provider_keys') THEN
        -- Note: In real usage, you would encrypt the OpenAI key with AES-256
        -- For development, we'll skip this as it requires the actual OpenAI key
        RAISE NOTICE 'stored_provider_keys table exists - add provider keys via preto-api if needed';
    ELSE
        RAISE NOTICE 'stored_provider_keys table does not exist - skipping provider key seed';
    END IF;
END \$\$;
EOF

echo ""
echo "✅ Test data seeded successfully"
echo ""
echo "Test API Key: pk_test_dev1234567890abcdefghijklmno"
echo "Workspace ID: 1"
echo ""
echo "Use this API key in the X-Preto-Key header for testing:"
echo "  curl -H 'X-Preto-Key: pk_test_dev1234567890abcdefghijklmno' http://localhost:8080/health"
echo ""
