-- The approved departure is the draft's identity. Reading a new case needs no
-- write, and repeated approval synchronization cannot create additional bills.
CREATE TABLE IF NOT EXISTS hr_departure_settlements (
    change_id text PRIMARY KEY,
    tenant_id text NOT NULL,
    stage text NOT NULL CHECK(stage IN ('draft','pending','returned','approved')),
    revision bigint NOT NULL CHECK (revision > 0),
    prepared_by bigint NOT NULL,
    basis text NOT NULL,
    sheet jsonb NOT NULL CHECK(jsonb_typeof(sheet)='object'),
    history jsonb NOT NULL CHECK(jsonb_typeof(history)='array'),
    payments jsonb NOT NULL CHECK(jsonb_typeof(payments)='array'),
    updated_at timestamptz NOT NULL DEFAULT now(),
    FOREIGN KEY (tenant_id,change_id) REFERENCES hr_changes(tenant_id,id),
    FOREIGN KEY (tenant_id,prepared_by) REFERENCES iam_accounts(tenant_id,id)
);
