CREATE TABLE IF NOT EXISTS identity_wecom_snapshots (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    tenant_id text NOT NULL REFERENCES iam_tenants(id),
    corp_key text NOT NULL,
    connection_key text NOT NULL,
    revision bigint NOT NULL CHECK (revision > 0),
    directory jsonb NOT NULL CHECK (jsonb_typeof(directory) = 'object'),
    synced_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (tenant_id, corp_key)
);

UPDATE runtime_installation_templates SET version = '2.3.8'
WHERE plugin_id = 'system.identity' AND version = '2.3.7';
