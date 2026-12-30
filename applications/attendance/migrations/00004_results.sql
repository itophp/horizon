-- A calendar exception has one final classification. Older day projections
-- expose a make-up day as an ordinary day, not a second holiday.
DO $$
BEGIN
    IF NOT EXISTS (SELECT 1 FROM pg_constraint WHERE conrelid='attendance_holidays'::regclass AND conname='attendance_holidays_day_kind') THEN
        ALTER TABLE attendance_holidays DROP CONSTRAINT IF EXISTS attendance_holidays_period_check;
        ALTER TABLE attendance_holidays ADD CONSTRAINT attendance_holidays_day_kind CHECK (period IN ('am','pm','full','none','makeup'));
    END IF;
END $$;

CREATE TABLE IF NOT EXISTS attendance_policies (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    tenant_id text NOT NULL,
    organization_id bigint NOT NULL,
    pay_type text NOT NULL CHECK (pay_type IN ('monthly','hourly')),
    scope_key text NOT NULL,
    effective_date date NOT NULL,
    disabled boolean NOT NULL,
    config jsonb NOT NULL CHECK(jsonb_typeof(config)='object'),
    created_by bigint NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    FOREIGN KEY(tenant_id,organization_id) REFERENCES identity_organizations(tenant_id,id),
    FOREIGN KEY(tenant_id,created_by) REFERENCES iam_accounts(tenant_id,id)
);
CREATE INDEX IF NOT EXISTS attendance_policy_effective ON attendance_policies(tenant_id,organization_id,pay_type,scope_key,effective_date DESC,id DESC);

CREATE TABLE IF NOT EXISTS attendance_confirmations (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    tenant_id text NOT NULL,
    organization_id bigint NOT NULL,
    employee_id bigint NOT NULL,
    month text NOT NULL,
    basis text NOT NULL,
    result jsonb NOT NULL CHECK(jsonb_typeof(result)='object'),
    created_by bigint NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    FOREIGN KEY (tenant_id,organization_id) REFERENCES identity_organizations(tenant_id,id),
    FOREIGN KEY (tenant_id,employee_id) REFERENCES hr_employees(tenant_id,id),
    FOREIGN KEY (tenant_id,created_by) REFERENCES iam_accounts(tenant_id,id)
);
CREATE INDEX IF NOT EXISTS attendance_confirmed_version ON attendance_confirmations(tenant_id,organization_id,month,employee_id,id DESC);
CREATE TABLE IF NOT EXISTS attendance_feedback (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    tenant_id text NOT NULL,
    organization_id bigint NOT NULL,
    employee_id bigint NOT NULL,
    day date NOT NULL,
    basis text NOT NULL,
    revision bigint NOT NULL CHECK(revision>0),
    reason text NOT NULL,
    reply text NOT NULL,
    answered_by bigint,
    answered_at timestamptz,
    created_by bigint NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    CHECK((answered_at IS NULL)=(answered_by IS NULL) AND (reply='')=(answered_at IS NULL)),
    FOREIGN KEY (tenant_id,organization_id) REFERENCES identity_organizations(tenant_id,id),
    FOREIGN KEY (tenant_id,employee_id) REFERENCES hr_employees(tenant_id,id),
    FOREIGN KEY (tenant_id,created_by) REFERENCES iam_accounts(tenant_id,id),
    FOREIGN KEY (tenant_id,answered_by) REFERENCES iam_accounts(tenant_id,id)
);
CREATE INDEX IF NOT EXISTS attendance_feedback_day ON attendance_feedback(tenant_id,organization_id,day,employee_id);
CREATE TABLE IF NOT EXISTS attendance_leave_returns (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    tenant_id text NOT NULL,
    organization_id bigint NOT NULL,
    employee_id bigint NOT NULL,
    day date NOT NULL,
    source_key text NOT NULL,
    end_time timestamptz NOT NULL,
    created_by bigint NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    FOREIGN KEY (tenant_id,organization_id) REFERENCES identity_organizations(tenant_id,id),
    FOREIGN KEY (tenant_id,employee_id) REFERENCES hr_employees(tenant_id,id),
    FOREIGN KEY (tenant_id,created_by) REFERENCES iam_accounts(tenant_id,id)
);
CREATE INDEX IF NOT EXISTS attendance_return_key ON attendance_leave_returns(tenant_id,organization_id,employee_id,source_key,id DESC);
