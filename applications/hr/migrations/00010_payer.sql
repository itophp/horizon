CREATE TABLE IF NOT EXISTS hr_payers (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    tenant_id text NOT NULL,
    organization_id bigint NOT NULL,
    code text NOT NULL,
    name text NOT NULL,
    created_by bigint NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (tenant_id,organization_id,id),
    UNIQUE (tenant_id,organization_id,code),
    FOREIGN KEY (tenant_id,organization_id) REFERENCES identity_organizations(tenant_id,id),
    FOREIGN KEY (tenant_id,created_by) REFERENCES iam_accounts(tenant_id,id)
);

CREATE TABLE IF NOT EXISTS hr_payer_grants (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    tenant_id text NOT NULL,
    organization_id bigint NOT NULL,
    payer_id bigint NOT NULL,
    account_id bigint NOT NULL,
    granted boolean NOT NULL,
    revision bigint NOT NULL DEFAULT 1,
    changed_by bigint NOT NULL,
    changed_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (tenant_id,organization_id,account_id,payer_id),
    FOREIGN KEY (tenant_id,organization_id,payer_id) REFERENCES hr_payers(tenant_id,organization_id,id),
    FOREIGN KEY (tenant_id,account_id) REFERENCES iam_accounts(tenant_id,id),
    FOREIGN KEY (tenant_id,changed_by) REFERENCES iam_accounts(tenant_id,id)
);

-- Each dated link owns its own salary history. A change of payer never
-- transfers an existing compensation record to another operator group.
CREATE TABLE IF NOT EXISTS hr_payer_assignments (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    tenant_id text NOT NULL,
    organization_id bigint NOT NULL,
    employee_id bigint NOT NULL,
    payer_id bigint NOT NULL,
    effective_date date NOT NULL,
    created_by bigint NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (tenant_id,organization_id,employee_id,effective_date),
    UNIQUE (tenant_id,organization_id,payer_id,employee_id,id),
    FOREIGN KEY (tenant_id,employee_id) REFERENCES hr_employees(tenant_id,id),
    FOREIGN KEY (tenant_id,organization_id,payer_id) REFERENCES hr_payers(tenant_id,organization_id,id),
    FOREIGN KEY (tenant_id,created_by) REFERENCES iam_accounts(tenant_id,id)
);
