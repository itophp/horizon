-- Imported employees have no hiring decision. Never create a synthetic approval.
ALTER TABLE hr_employees
    ALTER COLUMN onboarding_id DROP NOT NULL,
    ADD COLUMN IF NOT EXISTS organization_id bigint REFERENCES identity_organizations(id),
    ADD COLUMN IF NOT EXISTS owner_id bigint REFERENCES iam_accounts(id),
    ADD COLUMN IF NOT EXISTS assignment jsonb,
    ADD COLUMN IF NOT EXISTS revision bigint NOT NULL DEFAULT 1,
    ADD COLUMN IF NOT EXISTS assignment_revision bigint NOT NULL DEFAULT 1,
    ADD COLUMN IF NOT EXISTS status text NOT NULL DEFAULT 'active' CHECK (status IN ('active','probation','regular','departed')),
    ADD COLUMN IF NOT EXISTS probation_due date,
    ADD COLUMN IF NOT EXISTS probation jsonb NOT NULL DEFAULT '{}',
    ADD COLUMN IF NOT EXISTS history jsonb NOT NULL DEFAULT '[]';

-- Old probation and contract strings are not unambiguous calendar dates.
-- Only initialize rows from before this migration. A restart must not undo a transfer.
UPDATE hr_employees e SET organization_id=h.organization_id,owner_id=h.owner_id,
    assignment=jsonb_strip_nulls(jsonb_build_object(
        'name',h.profile->'name','departmentId',h.profile->'departmentId',
        'job',h.profile->'job','supervisorId',h.profile->'supervisorId',
        'workplace',h.profile->'workplace','employer',h.profile->'employer',
        'employment',h.profile->'employment','category',h.profile->'category'))
FROM hr_onboardings h
WHERE e.tenant_id=h.tenant_id AND e.onboarding_id=h.id AND e.assignment IS NULL;

ALTER TABLE hr_employees
    ALTER COLUMN organization_id SET NOT NULL,
    ALTER COLUMN owner_id SET NOT NULL,
    ALTER COLUMN assignment SET NOT NULL;
CREATE INDEX IF NOT EXISTS hr_staff_scope ON hr_employees(tenant_id,organization_id,owner_id,status);
CREATE INDEX IF NOT EXISTS hr_staff_review ON hr_employees(tenant_id,probation_due) WHERE status='probation';

CREATE TABLE IF NOT EXISTS hr_changes (
    id text PRIMARY KEY DEFAULT gen_random_uuid()::text,
    tenant_id text NOT NULL,
    employee_id bigint NOT NULL,
    employee_revision bigint NOT NULL,
    owner_id bigint NOT NULL,
    revision bigint NOT NULL DEFAULT 1,
    kind text NOT NULL CHECK (kind IN ('regularization','transfer','departure')),
    effective_date date NOT NULL,
    stage text NOT NULL DEFAULT 'draft' CHECK (stage IN ('draft','preview','submitted','applied','cancelled')),
    previous_assignment jsonb NOT NULL,
    proposed_assignment jsonb NOT NULL,
    details jsonb NOT NULL,
    approval jsonb NOT NULL DEFAULT '{}',
    tasks jsonb NOT NULL DEFAULT '{}',
    history jsonb NOT NULL DEFAULT '[]',
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (tenant_id,id),
    FOREIGN KEY (tenant_id,employee_id) REFERENCES hr_employees(tenant_id,id),
    FOREIGN KEY (tenant_id,owner_id) REFERENCES iam_accounts(tenant_id,id)
);
CREATE INDEX IF NOT EXISTS hr_changes_by_employee ON hr_changes(tenant_id,employee_id,created_at DESC);
CREATE UNIQUE INDEX IF NOT EXISTS hr_change_submission ON hr_changes(tenant_id,(approval->>'submissionKey'))
    WHERE approval ? 'submissionKey';
