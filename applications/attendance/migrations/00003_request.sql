-- The approval center owns receipts. A request only owns the applicant's
-- reviewed data and the one submission it reserved against that preview.
CREATE TABLE IF NOT EXISTS attendance_requests (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    tenant_id text NOT NULL,
    organization_id bigint NOT NULL,
    employee_id bigint NOT NULL,
    applicant_id bigint NOT NULL,
    day date NOT NULL,
    kind text NOT NULL CHECK (kind IN ('correction','leave','field','travel','overtime')),
    period text NOT NULL CHECK (period IN ('am','pm','full')),
    direction text NOT NULL,
    punch_time text NOT NULL,
    exempt boolean NOT NULL,
    reason text NOT NULL,
    approval jsonb NOT NULL CHECK (jsonb_typeof(approval)='object'),
    stage text NOT NULL CHECK (stage IN ('preview','submitted')),
    revision bigint NOT NULL,
    submission_key text,
    created_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (tenant_id, submission_key),
    CHECK ((stage='submitted') = (submission_key IS NOT NULL)),
    CHECK ((kind='correction' AND direction IN ('in','out') AND punch_time ~ '^([01][0-9]|2[0-3]):[0-5][0-9]$')
        OR (kind<>'correction' AND direction='' AND punch_time='')),
    CHECK (NOT exempt OR kind IN ('leave','field','travel')),
    FOREIGN KEY (tenant_id, organization_id) REFERENCES identity_organizations(tenant_id, id),
    FOREIGN KEY (tenant_id, employee_id) REFERENCES hr_employees(tenant_id, id),
    FOREIGN KEY (tenant_id, applicant_id) REFERENCES iam_accounts(tenant_id, id)
);
CREATE UNIQUE INDEX IF NOT EXISTS attendance_requests_preview ON attendance_requests(tenant_id, (approval->>'previewId'));
CREATE INDEX IF NOT EXISTS attendance_requests_applicant ON attendance_requests(tenant_id, organization_id, applicant_id, id);
CREATE INDEX IF NOT EXISTS attendance_requests_period ON attendance_requests(tenant_id, organization_id, day, employee_id) WHERE stage='submitted';
