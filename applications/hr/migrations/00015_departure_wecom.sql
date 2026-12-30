-- Create on new departures only. Historical manual receipts never authorize deletion.
CREATE TABLE IF NOT EXISTS hr_departure_wecom (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    tenant_id text NOT NULL,
    change_id text NOT NULL,
    target text NOT NULL,
    state text NOT NULL CHECK (state IN ('pending','sending','failed','unknown','removed','verified','notApplicable')),
    issue text NOT NULL,
    code integer NOT NULL,
    updated_at timestamptz NOT NULL,
    UNIQUE (tenant_id,change_id),
    FOREIGN KEY (tenant_id,change_id) REFERENCES hr_changes(tenant_id,id),
    CHECK (state NOT IN ('sending','removed') OR target <> '')
);
