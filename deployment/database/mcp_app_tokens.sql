-- NULL preserves personal credentials' live account catalog. Application
-- credentials carry a nonempty set of pinned capability references.
ALTER TABLE mcp_tokens
    ADD COLUMN IF NOT EXISTS allowed_capabilities text[]
    CHECK (cardinality(allowed_capabilities) > 0);

-- A tool call may fail before the Gateway creates an invocation.
ALTER TABLE mcp_call_audits
    ADD COLUMN IF NOT EXISTS invocation_id text;

CREATE INDEX IF NOT EXISTS mcp_call_audits_token_invocation
    ON mcp_call_audits (tenant_id, token_id, invocation_id)
    WHERE invocation_id IS NOT NULL;

UPDATE runtime_installation_templates
SET version = '1.0.6'
WHERE plugin_id = 'builtin:agent-collaboration' AND version = '1.0.5';
