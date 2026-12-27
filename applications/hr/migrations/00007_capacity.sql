-- Each adjustment is an immutable version. A correction within a month
-- supersedes that month's earlier entry, but never a later month's plan.
CREATE TABLE IF NOT EXISTS hr_capacity_adjustments (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    tenant_id text NOT NULL,
    organization_id bigint NOT NULL,
    department_id bigint NOT NULL,
    job_id bigint NOT NULL,
    effective_month date NOT NULL CHECK (extract(day FROM effective_month) = 1),
    headcount bigint NOT NULL CHECK (headcount >= 0),
    created_by bigint NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    FOREIGN KEY (tenant_id,organization_id) REFERENCES identity_organizations(tenant_id,id),
    FOREIGN KEY (tenant_id,department_id,organization_id) REFERENCES identity_departments(tenant_id,id,organization_id),
    FOREIGN KEY (tenant_id,organization_id,job_id) REFERENCES hr_catalog_entries(tenant_id,organization_id,id),
    FOREIGN KEY (tenant_id,created_by) REFERENCES iam_accounts(tenant_id,id)
);
CREATE INDEX IF NOT EXISTS hr_capacity_history ON hr_capacity_adjustments
    (tenant_id,organization_id,department_id,job_id,effective_month DESC,id DESC);
