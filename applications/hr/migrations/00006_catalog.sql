-- Codes identify distinct entries even when their display names coincide.
CREATE TABLE IF NOT EXISTS hr_catalog_entries (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    tenant_id text NOT NULL,
    organization_id bigint NOT NULL,
    kind text NOT NULL CHECK (kind IN ('job','grade')),
    code text NOT NULL,
    name text NOT NULL,
    active boolean NOT NULL DEFAULT true,
    revision bigint NOT NULL DEFAULT 1,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (tenant_id,organization_id,id),
    UNIQUE (tenant_id,organization_id,kind,code),
    FOREIGN KEY (tenant_id,organization_id) REFERENCES identity_organizations(tenant_id,id)
);
CREATE INDEX IF NOT EXISTS hr_catalog_name ON hr_catalog_entries(tenant_id,organization_id,kind,name);
CREATE INDEX IF NOT EXISTS hr_changes_asof ON hr_changes(tenant_id,employee_id,kind,employee_revision DESC)
    WHERE stage='applied';
