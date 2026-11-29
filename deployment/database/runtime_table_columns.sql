CREATE TABLE IF NOT EXISTS runtime_table_column_revisions (
    tenant_id text NOT NULL,
    application_id text NOT NULL,
    page_id text NOT NULL,
    component_id text NOT NULL,
    owner_id bigint NOT NULL CHECK (owner_id >= 0),
    revision bigint NOT NULL CHECK (revision > 0),
    configuration jsonb NOT NULL CHECK (jsonb_typeof(configuration) = 'object'),
    updated_by bigint NOT NULL,
    updated_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (tenant_id, application_id, page_id, component_id, owner_id, revision)
);

-- Update provisioning for future workspaces. Existing installations retain
-- their published version and follow the Runtime upgrade lifecycle.
UPDATE runtime_installation_templates
SET version = '2.0.4'
WHERE plugin_id = 'com.horizon.projects' AND version = '2.0.0';
