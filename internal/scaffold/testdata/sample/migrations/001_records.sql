CREATE TABLE IF NOT EXISTS scaffold_records (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    tenant_id text NOT NULL,
    owner_id bigint NOT NULL,
    title text NOT NULL CHECK (length(title) BETWEEN 1 AND 120),
    UNIQUE (tenant_id, id)
);
CREATE INDEX IF NOT EXISTS scaffold_records_owner ON scaffold_records(tenant_id, owner_id, id);
