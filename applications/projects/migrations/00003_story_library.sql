-- A project can collect stories before its first plan exists.
CREATE TABLE IF NOT EXISTS project_requirement_libraries (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    tenant_id text NOT NULL,
    project_id bigint NOT NULL,
    revision bigint NOT NULL CHECK (revision > 0),
    document jsonb NOT NULL,
    created_by bigint NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (tenant_id,project_id,revision),
    FOREIGN KEY (tenant_id,project_id) REFERENCES projects(tenant_id,id),
    FOREIGN KEY (tenant_id,created_by) REFERENCES gov_identity_refs(tenant_id,account_id)
);
