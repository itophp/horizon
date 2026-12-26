-- The hiring decision, arrival and external access are separate facts.
CREATE TABLE IF NOT EXISTS hr_onboardings (
    id text PRIMARY KEY DEFAULT gen_random_uuid()::text,
    tenant_id text NOT NULL,
    organization_id bigint NOT NULL,
    owner_id bigint NOT NULL,
    department_id bigint,
    revision bigint NOT NULL DEFAULT 1,
    stage text NOT NULL DEFAULT 'draft' CHECK (stage IN ('draft','preview','submitted','cancelled','confirmed')),
    profile jsonb NOT NULL,
    approval jsonb NOT NULL DEFAULT '{}',
    appointments jsonb NOT NULL DEFAULT '[]',
    history jsonb NOT NULL DEFAULT '[]',
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (tenant_id, id),
    FOREIGN KEY (tenant_id, owner_id) REFERENCES iam_accounts (tenant_id, id),
    FOREIGN KEY (tenant_id, organization_id) REFERENCES identity_organizations (tenant_id, id),
    FOREIGN KEY (tenant_id, department_id) REFERENCES identity_departments (tenant_id, id)
);
CREATE INDEX IF NOT EXISTS hr_onboarding_by_owner ON hr_onboardings(tenant_id,owner_id,updated_at DESC);
CREATE UNIQUE INDEX IF NOT EXISTS hr_approval_submission ON hr_onboardings(tenant_id,(approval->>'submissionKey'))
    WHERE approval ? 'submissionKey';

CREATE TABLE IF NOT EXISTS hr_employees (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    tenant_id text NOT NULL,
    onboarding_id text NOT NULL,
    employee_no text NOT NULL,
    actual_date date NOT NULL,
    confirmed_by bigint NOT NULL,
    confirmed_at timestamptz NOT NULL DEFAULT now(),
    account_id bigint,
    provision jsonb NOT NULL,
    UNIQUE (tenant_id, id),
    UNIQUE (tenant_id, onboarding_id),
    UNIQUE (tenant_id, account_id),
    FOREIGN KEY (tenant_id, onboarding_id) REFERENCES hr_onboardings (tenant_id, id),
    FOREIGN KEY (tenant_id, confirmed_by) REFERENCES iam_accounts (tenant_id, id),
    FOREIGN KEY (tenant_id, account_id) REFERENCES iam_accounts (tenant_id, id)
);
CREATE UNIQUE INDEX IF NOT EXISTS hr_employee_number ON hr_employees(tenant_id,lower(employee_no));

CREATE TABLE IF NOT EXISTS hr_documents (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    tenant_id text NOT NULL,
    onboarding_id text NOT NULL,
    file_id bigint NOT NULL,
    category text NOT NULL,
    verification text NOT NULL DEFAULT 'pending' CHECK (verification IN ('pending','verified','replace')),
    verified_by bigint,
    verified_at timestamptz,
    created_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (tenant_id, id),
    UNIQUE (tenant_id, file_id),
    FOREIGN KEY (tenant_id, verified_by) REFERENCES iam_accounts (tenant_id, id),
    FOREIGN KEY (tenant_id, onboarding_id) REFERENCES hr_onboardings (tenant_id, id),
    FOREIGN KEY (tenant_id, file_id) REFERENCES gov_files (tenant_id, id)
);
CREATE INDEX IF NOT EXISTS hr_documents_by_case ON hr_documents(tenant_id, onboarding_id);
