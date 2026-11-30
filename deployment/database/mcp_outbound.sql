CREATE TABLE IF NOT EXISTS mcp_connections (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    tenant_id text REFERENCES iam_tenants(id),
    owner_id bigint,
    scope text NOT NULL CHECK (scope IN ('personal', 'organization', 'global', 'template')),
    name text NOT NULL CHECK (length(name) BETWEEN 1 AND 100),
    template_id bigint REFERENCES mcp_connections(id),
    published_revision integer,
    draft_revision integer NOT NULL DEFAULT 1,
    generation integer NOT NULL DEFAULT 1,
    enabled boolean NOT NULL DEFAULT false,
    credential text NOT NULL DEFAULT '',
    credential_origin text NOT NULL DEFAULT '',
    credential_version integer NOT NULL DEFAULT 0,
    UNIQUE (tenant_id, id),
    FOREIGN KEY (tenant_id, owner_id) REFERENCES iam_accounts(tenant_id, id),
    CHECK ((scope = 'template') = (tenant_id IS NULL)),
    CHECK ((scope = 'personal') = (owner_id IS NOT NULL)),
    CHECK ((scope = 'global') = (template_id IS NOT NULL)),
    CHECK (NOT enabled OR published_revision IS NOT NULL)
);

CREATE TABLE IF NOT EXISTS mcp_connection_revisions (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    connection_id bigint NOT NULL REFERENCES mcp_connections(id),
    revision integer NOT NULL,
    endpoint text NOT NULL,
    transport text NOT NULL CHECK (transport IN ('streamable_http', 'sse')),
    protocol_policy text NOT NULL CHECK (protocol_policy IN ('auto', 'modern', 'legacy')),
    protocol_version text NOT NULL DEFAULT '',
    session_mode text NOT NULL DEFAULT 'unprobed' CHECK (session_mode IN ('unprobed', 'stateful', 'stateless')),
    manifest jsonb NOT NULL DEFAULT '[]' CHECK (jsonb_typeof(manifest) = 'array'),
    approved jsonb NOT NULL DEFAULT '[]' CHECK (jsonb_typeof(approved) = 'array'),
    probe_digest text NOT NULL DEFAULT '',
    probe_credential_version integer NOT NULL DEFAULT 0,
    released boolean NOT NULL DEFAULT false,
    template_revision integer,
    UNIQUE (connection_id, revision)
);

CREATE TABLE IF NOT EXISTS mcp_connection_grants (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    tenant_id text NOT NULL,
    connection_id bigint NOT NULL,
    account_id bigint NOT NULL,
    UNIQUE (tenant_id, connection_id, account_id),
    FOREIGN KEY (tenant_id, connection_id) REFERENCES mcp_connections(tenant_id, id),
    FOREIGN KEY (tenant_id, account_id) REFERENCES iam_accounts(tenant_id, id)
);

CREATE INDEX IF NOT EXISTS mcp_connection_grants_account_idx ON mcp_connection_grants (tenant_id, account_id);

UPDATE runtime_installation_templates
SET version = '1.0.4'
WHERE plugin_id = 'builtin:agent-collaboration' AND version = '1.0.3';
