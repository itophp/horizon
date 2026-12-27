-- Contact edits never rewrite the approved hiring snapshot or IAM.
ALTER TABLE hr_employees
    ADD COLUMN IF NOT EXISTS contact_profile jsonb NOT NULL DEFAULT '{}',
    ADD COLUMN IF NOT EXISTS contact_revision bigint NOT NULL DEFAULT 1;

CREATE TABLE IF NOT EXISTS hr_service_requests (
    id text PRIMARY KEY DEFAULT gen_random_uuid()::text,
    tenant_id text NOT NULL,
    employee_id bigint NOT NULL,
    applicant_id bigint NOT NULL,
    revision bigint NOT NULL DEFAULT 1,
    contact_revision bigint NOT NULL,
    kind text NOT NULL CHECK (kind IN ('profile','certificate','departure')),
    status text NOT NULL DEFAULT 'pending' CHECK (status IN ('pending','approved','rejected','forwarded')),
    details jsonb NOT NULL,
    decision jsonb NOT NULL DEFAULT '{}',
    change_id text,
    reviewed_by bigint,
    reviewed_at timestamptz,
    created_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE(tenant_id,id),
    FOREIGN KEY (tenant_id,employee_id) REFERENCES hr_employees(tenant_id,id),
    FOREIGN KEY (tenant_id,applicant_id) REFERENCES iam_accounts(tenant_id,id),
    FOREIGN KEY (tenant_id,reviewed_by) REFERENCES iam_accounts(tenant_id,id),
    FOREIGN KEY (tenant_id,change_id) REFERENCES hr_changes(tenant_id,id),
    CHECK ((status='forwarded')=(change_id IS NOT NULL)),
    CHECK ((status='pending')=(reviewed_by IS NULL) AND (reviewed_by IS NULL)=(reviewed_at IS NULL))
);
CREATE INDEX IF NOT EXISTS hr_service_by_employee ON hr_service_requests(tenant_id,employee_id,created_at DESC);
CREATE INDEX IF NOT EXISTS hr_service_queue ON hr_service_requests(tenant_id,status,created_at DESC);
