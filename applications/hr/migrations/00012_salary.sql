-- A request, review and confirmed salary version share a single immutable
-- input snapshot. Only stage, decision metadata and revision may change.
CREATE TABLE IF NOT EXISTS hr_salary_changes (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    tenant_id text NOT NULL,
    organization_id bigint NOT NULL,
    payer_id bigint NOT NULL,
    employee_id bigint NOT NULL,
    assignment_id bigint NOT NULL,
    plan_id bigint NOT NULL,
    pay_type_id bigint NOT NULL,
    effective_date date NOT NULL,
    source_key text NOT NULL,
    kind text NOT NULL CHECK(kind IN ('initial','adjust','keep')),
    snapshot jsonb NOT NULL CHECK(jsonb_typeof(snapshot)='object'),
    stage text NOT NULL CHECK(stage IN ('pending','approved','rejected','effective')),
    revision bigint NOT NULL DEFAULT 1,
    created_by bigint NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    reviewed_by bigint,
    reviewed_at timestamptz,
    review_note text,
    applied_by bigint,
    applied_at timestamptz,
    CHECK (reviewed_by<>created_by),
    CHECK ((stage='pending')=(reviewed_by IS NULL) AND (reviewed_by IS NULL)=(reviewed_at IS NULL)),
    CHECK ((stage='effective')=(applied_by IS NOT NULL) AND (applied_by IS NULL)=(applied_at IS NULL)),
    FOREIGN KEY (tenant_id,organization_id,payer_id,employee_id,assignment_id)
        REFERENCES hr_payer_assignments(tenant_id,organization_id,payer_id,employee_id,id),
    FOREIGN KEY (tenant_id,organization_id,payer_id,plan_id) REFERENCES hr_pay_plans(tenant_id,organization_id,payer_id,id),
    FOREIGN KEY (tenant_id,organization_id,employee_id,pay_type_id) REFERENCES hr_pay_types(tenant_id,organization_id,employee_id,id),
    FOREIGN KEY (tenant_id,created_by) REFERENCES iam_accounts(tenant_id,id),
    FOREIGN KEY (tenant_id,reviewed_by) REFERENCES iam_accounts(tenant_id,id),
    FOREIGN KEY (tenant_id,applied_by) REFERENCES iam_accounts(tenant_id,id)
);
CREATE INDEX IF NOT EXISTS hr_salary_history ON hr_salary_changes
    (tenant_id,assignment_id,effective_date DESC,id DESC);
CREATE UNIQUE INDEX IF NOT EXISTS hr_salary_task ON hr_salary_changes
    (tenant_id,assignment_id,source_key) WHERE source_key<>'' AND stage<>'rejected';
CREATE UNIQUE INDEX IF NOT EXISTS hr_salary_processing ON hr_salary_changes
    (tenant_id,assignment_id) WHERE stage IN ('pending','approved');

-- Preserve the first review if an approved request is later returned.
ALTER TABLE hr_salary_changes ADD COLUMN IF NOT EXISTS prior_review jsonb;
