CREATE TABLE IF NOT EXISTS digital_employees (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    tenant_id text NOT NULL,
    name text NOT NULL,
    role text NOT NULL,
    owner text NOT NULL,
    scope text NOT NULL,
    revision bigint NOT NULL DEFAULT 1,
    created_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (tenant_id,id)
);

-- The trigger belongs to a published version. Publishing never starts it.
CREATE TABLE IF NOT EXISTS digital_employee_duties (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    tenant_id text NOT NULL,
    employee_id bigint NOT NULL,
    source text NOT NULL CHECK (source IN ('mail','order')),
    version bigint NOT NULL,
    goal text NOT NULL,
    criteria text NOT NULL,
    agent_ref text NOT NULL,
    enabled boolean NOT NULL DEFAULT false,
    created_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (tenant_id,id),
    UNIQUE (tenant_id,employee_id,source,version),
    FOREIGN KEY (tenant_id,employee_id) REFERENCES digital_employees(tenant_id,id)
);
CREATE UNIQUE INDEX IF NOT EXISTS digital_employee_one_trigger
    ON digital_employee_duties(tenant_id,employee_id,source) WHERE enabled;

CREATE TABLE IF NOT EXISTS digital_employee_items (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    tenant_id text NOT NULL,
    duty_id bigint NOT NULL,
    object_ref text NOT NULL,
    event_key text NOT NULL,
    sample text NOT NULL,
    observed_at timestamptz NOT NULL,
    review_at timestamptz,
    reviewed boolean NOT NULL DEFAULT false,
    action text NOT NULL,
    reason text NOT NULL,
    gap bigint CHECK (gap >= 0),
    created_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (tenant_id,duty_id,object_ref),
    UNIQUE (tenant_id,duty_id,id),
    FOREIGN KEY (tenant_id,duty_id) REFERENCES digital_employee_duties(tenant_id,id)
);
CREATE INDEX IF NOT EXISTS digital_employee_due
    ON digital_employee_items(review_at,id) WHERE NOT reviewed AND review_at IS NOT NULL;

-- One original observation and at most one no-progress check per event.
CREATE TABLE IF NOT EXISTS digital_employee_records (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    tenant_id text NOT NULL,
    duty_id bigint NOT NULL,
    item_id bigint NOT NULL,
    kind text NOT NULL CHECK (kind IN ('signal','review')),
    object_ref text NOT NULL,
    event_key text NOT NULL,
    sample text NOT NULL,
    observed_at timestamptz NOT NULL,
    review_at timestamptz,
    action text NOT NULL,
    reason text NOT NULL,
    gap bigint CHECK (gap >= 0),
    created_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (tenant_id,duty_id,kind,event_key),
    FOREIGN KEY (tenant_id,duty_id,item_id) REFERENCES digital_employee_items(tenant_id,duty_id,id)
);
CREATE INDEX IF NOT EXISTS digital_employee_item_history ON digital_employee_records(tenant_id,item_id,id);
