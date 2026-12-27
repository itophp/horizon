-- A template refers to immutable indicator versions. Publishing is a new
-- version so a later draft cannot replace the last published definition.
CREATE TABLE IF NOT EXISTS hr_performance_versions (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    tenant_id text NOT NULL,
    organization_id bigint NOT NULL,
    kind text NOT NULL CHECK (kind IN ('indicator', 'performanceTemplate')),
    record_id text NOT NULL DEFAULT gen_random_uuid()::text,
    revision bigint NOT NULL CHECK (revision > 0),
    released boolean NOT NULL,
    definition jsonb NOT NULL CHECK (jsonb_typeof(definition) = 'object'),
    created_by bigint NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (tenant_id,organization_id,kind,record_id,revision),
    FOREIGN KEY (tenant_id,organization_id) REFERENCES identity_organizations(tenant_id,id),
    FOREIGN KEY (tenant_id,created_by) REFERENCES iam_accounts(tenant_id,id)
);
