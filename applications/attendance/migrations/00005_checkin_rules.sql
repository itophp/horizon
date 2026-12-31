-- Configuration only. Inserting even a disabled row in attendance_policies
-- would change the selection of the monthly settlement engine.
CREATE TABLE IF NOT EXISTS attendance_checkin_rules (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    tenant_id text NOT NULL,
    organization_id bigint NOT NULL,
    revision bigint NOT NULL CHECK (revision > 0),
    created_by bigint NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (tenant_id, organization_id, id),
    FOREIGN KEY (tenant_id, organization_id) REFERENCES identity_organizations(tenant_id,id),
    FOREIGN KEY (tenant_id, created_by) REFERENCES iam_accounts(tenant_id,id)
);

-- Each version contains the whole multi-month roster and its corresponding
-- shift definitions. A historical read never resolves them against newer data.
CREATE TABLE IF NOT EXISTS attendance_checkin_rule_revisions (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    tenant_id text NOT NULL,
    organization_id bigint NOT NULL,
    rule_id bigint NOT NULL,
    revision bigint NOT NULL CHECK (revision > 0),
    schema_version bigint NOT NULL CHECK (schema_version > 0),
    config jsonb NOT NULL CHECK (jsonb_typeof(config)='object'),
    created_by bigint NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (tenant_id, organization_id, rule_id, revision),
    FOREIGN KEY (tenant_id, organization_id, rule_id) REFERENCES attendance_checkin_rules(tenant_id,organization_id,id),
    FOREIGN KEY (tenant_id, organization_id) REFERENCES identity_organizations(tenant_id,id),
    FOREIGN KEY (tenant_id, created_by) REFERENCES iam_accounts(tenant_id,id)
);

-- The head and its first revision are created together, in one transaction.
DO $$
BEGIN
    IF NOT EXISTS (SELECT 1 FROM pg_constraint WHERE conrelid='attendance_checkin_rules'::regclass AND conname='attendance_checkin_rule_current') THEN
        ALTER TABLE attendance_checkin_rules ADD CONSTRAINT attendance_checkin_rule_current
            FOREIGN KEY (tenant_id, organization_id, id, revision)
            REFERENCES attendance_checkin_rule_revisions(tenant_id, organization_id, rule_id, revision)
            DEFERRABLE INITIALLY DEFERRED;
    END IF;
END $$;
