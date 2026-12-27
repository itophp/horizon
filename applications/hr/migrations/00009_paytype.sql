-- Job defaults are append-only. Corrections take precedence on the same
-- effective day without changing the version saved by a previous arrival.
CREATE TABLE IF NOT EXISTS hr_job_pay_types (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    tenant_id text NOT NULL,
    organization_id bigint NOT NULL,
    job_id bigint NOT NULL,
    effective_date date NOT NULL,
    pay_type text NOT NULL CHECK (pay_type IN ('monthly','hourly')),
    created_by bigint NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (tenant_id, organization_id, job_id, id),
    FOREIGN KEY (tenant_id, organization_id, job_id) REFERENCES hr_catalog_entries(tenant_id, organization_id, id),
    FOREIGN KEY (tenant_id, created_by) REFERENCES iam_accounts(tenant_id, id)
);
CREATE INDEX IF NOT EXISTS hr_job_pay_type_history ON hr_job_pay_types
    (tenant_id, organization_id, job_id, effective_date DESC, id DESC);

-- A posting starts at arrival (revision 0) or at a change of job. The next
-- version in that posting or a new posting closes an interval. No backfill
-- from a matching job name, the current job or a subsequently added default.
CREATE TABLE IF NOT EXISTS hr_pay_types (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    tenant_id text NOT NULL,
    organization_id bigint NOT NULL,
    employee_id bigint NOT NULL,
    posting_revision bigint NOT NULL CHECK (posting_revision >= 0),
    job_id bigint,
    effective_date date NOT NULL,
    pay_type text NOT NULL CHECK (pay_type IN ('monthly','hourly','pending')),
    source text NOT NULL CHECK (source IN ('default','personal','retained','decision')),
    default_id bigint,
    prior_id bigint,
    created_by bigint NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (tenant_id, organization_id, employee_id, id),
    CHECK ((source = 'default') = (default_id IS NOT NULL)),
    CHECK (default_id IS NULL OR job_id IS NOT NULL),
    CHECK ((source IN ('decision','retained')) = (prior_id IS NOT NULL)),
    CHECK ((source = 'decision') = (pay_type = 'pending')),
    FOREIGN KEY (tenant_id, employee_id) REFERENCES hr_employees(tenant_id, id),
    FOREIGN KEY (tenant_id, organization_id) REFERENCES identity_organizations(tenant_id, id),
    FOREIGN KEY (tenant_id, organization_id, job_id) REFERENCES hr_catalog_entries(tenant_id, organization_id, id),
    FOREIGN KEY (tenant_id, organization_id, job_id, default_id) REFERENCES hr_job_pay_types(tenant_id, organization_id, job_id, id),
    FOREIGN KEY (tenant_id, organization_id, employee_id, prior_id) REFERENCES hr_pay_types(tenant_id, organization_id, employee_id, id),
    FOREIGN KEY (tenant_id, created_by) REFERENCES iam_accounts(tenant_id, id)
);
CREATE INDEX IF NOT EXISTS hr_pay_type_history ON hr_pay_types
    (tenant_id, organization_id, employee_id, posting_revision, effective_date DESC, id DESC);

-- A prospective choice is independent of the approval and cannot govern
-- payroll until the corresponding transfer is actually applied.
CREATE TABLE IF NOT EXISTS hr_pay_type_decisions (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    tenant_id text NOT NULL,
    organization_id bigint NOT NULL,
    employee_id bigint NOT NULL,
    change_id text NOT NULL,
    prior_id bigint NOT NULL,
    job_id bigint,
    default_id bigint,
    choice text NOT NULL CHECK (choice IN ('default','retain')),
    created_by bigint NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    CHECK (choice <> 'default' OR default_id IS NOT NULL),
    CHECK (default_id IS NULL OR job_id IS NOT NULL),
    FOREIGN KEY (tenant_id, change_id) REFERENCES hr_changes(tenant_id, id),
    FOREIGN KEY (tenant_id, organization_id, employee_id, prior_id) REFERENCES hr_pay_types(tenant_id, organization_id, employee_id, id),
    FOREIGN KEY (tenant_id, organization_id, job_id) REFERENCES hr_catalog_entries(tenant_id, organization_id, id),
    FOREIGN KEY (tenant_id, organization_id, job_id, default_id) REFERENCES hr_job_pay_types(tenant_id, organization_id, job_id, id),
    FOREIGN KEY (tenant_id, created_by) REFERENCES iam_accounts(tenant_id, id)
);
CREATE INDEX IF NOT EXISTS hr_pay_type_decision_history ON hr_pay_type_decisions
    (tenant_id, organization_id, employee_id, change_id, id DESC);
