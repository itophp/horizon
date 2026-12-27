-- Rules, calendar revisions, coverage attestations and recognitions are
-- append-only. A closed period keeps its original calculation and evidence.
CREATE TABLE IF NOT EXISTS attendance_rules (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    tenant_id text NOT NULL,
    organization_id bigint NOT NULL,
    pay_type text NOT NULL CHECK (pay_type IN ('monthly','hourly')),
    effective_date date NOT NULL,
    split_time text NOT NULL,
    description text NOT NULL,
    created_by bigint NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    CHECK ((pay_type='monthly')=(split_time<>'')),
    FOREIGN KEY (tenant_id,organization_id) REFERENCES identity_organizations(tenant_id,id),
    FOREIGN KEY (tenant_id,created_by) REFERENCES iam_accounts(tenant_id,id)
);
CREATE INDEX IF NOT EXISTS attendance_rules_effective ON attendance_rules(tenant_id,organization_id,pay_type,effective_date DESC,id DESC);

CREATE TABLE IF NOT EXISTS attendance_holidays (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    tenant_id text NOT NULL,
    organization_id bigint NOT NULL,
    day date NOT NULL,
    period text NOT NULL CHECK (period IN ('am','pm','full','none')),
    label text NOT NULL,
    revision bigint NOT NULL,
    created_by bigint NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (tenant_id,organization_id,day,revision),
    FOREIGN KEY (tenant_id,organization_id) REFERENCES identity_organizations(tenant_id,id),
    FOREIGN KEY (tenant_id,created_by) REFERENCES iam_accounts(tenant_id,id)
);

CREATE TABLE IF NOT EXISTS attendance_coverage (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    tenant_id text NOT NULL,
    organization_id bigint NOT NULL,
    day date NOT NULL,
    reason text NOT NULL,
    created_by bigint NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (tenant_id,organization_id,day),
    FOREIGN KEY (tenant_id,organization_id) REFERENCES identity_organizations(tenant_id,id),
    FOREIGN KEY (tenant_id,created_by) REFERENCES iam_accounts(tenant_id,id)
);

CREATE TABLE IF NOT EXISTS attendance_recognitions (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    tenant_id text NOT NULL,
    organization_id bigint NOT NULL,
    employee_id bigint NOT NULL,
    day date NOT NULL,
    revision bigint NOT NULL,
    basis text NOT NULL,
    pay_type text NOT NULL CHECK (pay_type IN ('monthly','hourly')),
    attendance text NOT NULL CHECK (attendance IN ('am','pm','none','full')),
    holiday_work text NOT NULL CHECK (holiday_work IN ('am','pm','none','full')),
    minutes integer NOT NULL,
    holiday_minutes integer NOT NULL,
    reason text NOT NULL,
    created_by bigint NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    CHECK (minutes>=holiday_minutes AND holiday_minutes>=0),
    CHECK ((pay_type='monthly' AND minutes=0) OR (pay_type='hourly' AND attendance='none' AND holiday_work='none')),
    UNIQUE (tenant_id,organization_id,day,employee_id,revision),
    FOREIGN KEY (tenant_id,organization_id) REFERENCES identity_organizations(tenant_id,id),
    FOREIGN KEY (tenant_id,employee_id) REFERENCES hr_employees(tenant_id,id),
    FOREIGN KEY (tenant_id,created_by) REFERENCES iam_accounts(tenant_id,id)
);

CREATE TABLE IF NOT EXISTS attendance_periods (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    tenant_id text NOT NULL,
    organization_id bigint NOT NULL,
    month text NOT NULL,
    version bigint NOT NULL,
    state text NOT NULL CHECK (state IN ('calculated','closed')),
    digest text NOT NULL,
    snapshot jsonb NOT NULL CHECK (jsonb_typeof(snapshot)='object'),
    created_by bigint NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    closed_by bigint,
    closed_at timestamptz,
    UNIQUE (tenant_id,organization_id,month,version),
    CHECK ((state='closed')=(closed_by IS NOT NULL) AND (closed_by IS NULL)=(closed_at IS NULL)),
    FOREIGN KEY (tenant_id,organization_id) REFERENCES identity_organizations(tenant_id,id),
    FOREIGN KEY (tenant_id,created_by) REFERENCES iam_accounts(tenant_id,id),
    FOREIGN KEY (tenant_id,closed_by) REFERENCES iam_accounts(tenant_id,id)
);
CREATE UNIQUE INDEX IF NOT EXISTS attendance_one_close ON attendance_periods(tenant_id,organization_id,month) WHERE state='closed';
