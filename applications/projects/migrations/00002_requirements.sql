-- Each save appends an immutable manifest. The newest revision is the
-- draft. Confirmation pins an existing manifest without copying its text.
CREATE TABLE IF NOT EXISTS project_requirement_manifests (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    tenant_id text NOT NULL,
    project_id bigint NOT NULL,
    plan_id bigint NOT NULL,
    workspace_revision bigint NOT NULL CHECK (workspace_revision > 0),
    schema_version integer NOT NULL CHECK (schema_version = 1),
    created_by bigint NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (tenant_id,project_id,plan_id,workspace_revision),
    FOREIGN KEY (tenant_id,project_id) REFERENCES projects(tenant_id,id),
    FOREIGN KEY (tenant_id,plan_id) REFERENCES project_plans(tenant_id,id),
    FOREIGN KEY (tenant_id,created_by) REFERENCES gov_identity_refs(tenant_id,account_id)
);

-- A typed short code identifies a row within a project. Outgoing relationships
-- belong to the source revision, including branch identities and conditions.
CREATE TABLE IF NOT EXISTS project_requirement_item_revisions (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    tenant_id text NOT NULL,
    project_id bigint NOT NULL,
    plan_id bigint NOT NULL,
    revision bigint NOT NULL,
    kind text NOT NULL,
    item_code text NOT NULL,
    title text NOT NULL,
    display_version text NOT NULL,
    description_md text NOT NULL,
    attributes jsonb NOT NULL,
    UNIQUE (tenant_id,project_id,plan_id,kind,item_code,revision),
    FOREIGN KEY (tenant_id,project_id,plan_id,revision)
        REFERENCES project_requirement_manifests(tenant_id,project_id,plan_id,workspace_revision)
);

CREATE TABLE IF NOT EXISTS project_requirement_manifest_items (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    tenant_id text NOT NULL,
    project_id bigint NOT NULL,
    plan_id bigint NOT NULL,
    revision bigint NOT NULL,
    kind text NOT NULL,
    item_code text NOT NULL,
    item_revision bigint NOT NULL CHECK (item_revision <= revision),
    position bigint NOT NULL,
    UNIQUE (tenant_id,project_id,plan_id,revision,kind,item_code),
    FOREIGN KEY (tenant_id,project_id,plan_id,revision)
        REFERENCES project_requirement_manifests(tenant_id,project_id,plan_id,workspace_revision),
    FOREIGN KEY (tenant_id,project_id,plan_id,kind,item_code,item_revision)
        REFERENCES project_requirement_item_revisions(tenant_id,project_id,plan_id,kind,item_code,revision)
);

CREATE TABLE IF NOT EXISTS project_requirement_baselines (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    tenant_id text NOT NULL,
    project_id bigint NOT NULL,
    plan_id bigint NOT NULL,
    revision bigint NOT NULL,
    confirmed_by bigint NOT NULL,
    confirmed_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (tenant_id,project_id,plan_id,revision),
    FOREIGN KEY (tenant_id,project_id,plan_id,revision)
        REFERENCES project_requirement_manifests(tenant_id,project_id,plan_id,workspace_revision),
    FOREIGN KEY (tenant_id,confirmed_by) REFERENCES gov_identity_refs(tenant_id,account_id)
);
