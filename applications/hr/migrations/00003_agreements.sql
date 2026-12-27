-- One immutable proposal per version. Only an applied successor supersedes a
-- signed version. Unconfirmed proposals cannot change the effective contract.
CREATE TABLE IF NOT EXISTS hr_agreements (
    id text PRIMARY KEY DEFAULT gen_random_uuid()::text,
    tenant_id text NOT NULL,
    employee_id bigint NOT NULL,
    previous_id text,
    owner_id bigint NOT NULL,
    assignment_revision bigint NOT NULL,
    revision bigint NOT NULL DEFAULT 1,
    kind text NOT NULL CHECK (kind IN ('sign','renew','amend','terminate')),
    stage text NOT NULL DEFAULT 'draft' CHECK (stage IN ('draft','preview','submitted','applied','cancelled')),
    agreement_no text NOT NULL,
    category text NOT NULL,
    employer text NOT NULL,
    start_date date NOT NULL,
    end_date date,
    effective_date date NOT NULL,
    signed_date date,
    terminated_on date,
    note text NOT NULL,
    assignment jsonb NOT NULL,
    approval jsonb NOT NULL DEFAULT '{}',
    history jsonb NOT NULL DEFAULT '[]',
    created_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (tenant_id,id),
    FOREIGN KEY (tenant_id,employee_id) REFERENCES hr_employees(tenant_id,id),
    FOREIGN KEY (tenant_id,owner_id) REFERENCES iam_accounts(tenant_id,id),
    FOREIGN KEY (tenant_id,previous_id) REFERENCES hr_agreements(tenant_id,id),
    CHECK ((kind='sign')=(previous_id IS NULL)),
    CHECK (end_date IS NULL OR end_date>=start_date),
    CHECK ((stage='applied')=(signed_date IS NOT NULL)),
    CHECK ((stage='applied' AND kind='terminate')=(terminated_on IS NOT NULL))
);
CREATE INDEX IF NOT EXISTS hr_agreements_staff ON hr_agreements(tenant_id,employee_id,created_at DESC);
CREATE INDEX IF NOT EXISTS hr_agreements_due ON hr_agreements(tenant_id,end_date) WHERE stage='applied';
CREATE UNIQUE INDEX IF NOT EXISTS hr_agreements_successor ON hr_agreements(tenant_id,previous_id) WHERE stage='applied';
CREATE UNIQUE INDEX IF NOT EXISTS hr_agreements_submission ON hr_agreements(tenant_id,(approval->>'submissionKey')) WHERE approval ? 'submissionKey';

CREATE TABLE IF NOT EXISTS hr_agreement_documents (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    tenant_id text NOT NULL,
    agreement_id text NOT NULL,
    file_id bigint NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (tenant_id,file_id),
    FOREIGN KEY (tenant_id,agreement_id) REFERENCES hr_agreements(tenant_id,id),
    FOREIGN KEY (tenant_id,file_id) REFERENCES gov_files(tenant_id,id)
);
