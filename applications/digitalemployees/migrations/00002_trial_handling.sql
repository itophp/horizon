-- A follow-up task can be assigned to a different duty from the original item.
CREATE UNIQUE INDEX IF NOT EXISTS digital_employee_item_tenant_key
    ON digital_employee_items(tenant_id,id);

-- Approval belongs to one published duty. A new approval never reopens an old grant.
CREATE TABLE IF NOT EXISTS digital_employee_approvals (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    tenant_id text NOT NULL,
    duty_id bigint NOT NULL,
    approved_by bigint NOT NULL,
    approved_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    revoked_by bigint,
    revoked_at timestamptz,
    UNIQUE (tenant_id,duty_id,id),
    FOREIGN KEY (tenant_id,duty_id) REFERENCES digital_employee_duties(tenant_id,id),
    CHECK ((revoked_by IS NULL) = (revoked_at IS NULL))
);
CREATE UNIQUE INDEX IF NOT EXISTS digital_employee_active_approval
    ON digital_employee_approvals(tenant_id,duty_id) WHERE revoked_at IS NULL;

-- One synthetic mailbox per tenant. The same attachment can be observed by
-- several employees or versions. All of them must find the original receipt.
CREATE TABLE IF NOT EXISTS digital_employee_receipts (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    tenant_id text NOT NULL,
    item_id bigint NOT NULL,
    object_ref text NOT NULL,
    part bigint NOT NULL,
    sample text NOT NULL,
    event_key text NOT NULL,
    automatic boolean NOT NULL,
    actor_id bigint NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (tenant_id,id),
    UNIQUE (tenant_id,object_ref,part),
    FOREIGN KEY (tenant_id,item_id) REFERENCES digital_employee_items(tenant_id,id)
);

CREATE TABLE IF NOT EXISTS digital_employee_tasks (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    tenant_id text NOT NULL,
    item_id bigint NOT NULL,
    duty_id bigint NOT NULL,
    event_key text NOT NULL,
    sample text NOT NULL,
    part bigint NOT NULL,
    kind text NOT NULL CHECK (kind IN ('intake','verify','customer','order','followup')),
    state text NOT NULL CHECK (state IN ('open','held','waiting','done','declined','superseded')),
    revision bigint NOT NULL DEFAULT 1,
    owner_id bigint,
    approval_id bigint,
    parent_id bigint,
    receipt_id bigint,
    note text NOT NULL DEFAULT '',
    created_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (tenant_id,id),
    FOREIGN KEY (tenant_id,duty_id) REFERENCES digital_employee_duties(tenant_id,id),
    FOREIGN KEY (tenant_id,item_id) REFERENCES digital_employee_items(tenant_id,id),
    FOREIGN KEY (tenant_id,parent_id) REFERENCES digital_employee_tasks(tenant_id,id),
    FOREIGN KEY (tenant_id,duty_id,approval_id) REFERENCES digital_employee_approvals(tenant_id,duty_id,id),
    FOREIGN KEY (tenant_id,receipt_id) REFERENCES digital_employee_receipts(tenant_id,id)
);
CREATE UNIQUE INDEX IF NOT EXISTS digital_employee_source_task
    ON digital_employee_tasks(tenant_id,item_id,event_key,part) WHERE parent_id IS NULL;
CREATE INDEX IF NOT EXISTS digital_employee_pending_tasks
    ON digital_employee_tasks(tenant_id,state,id);
CREATE INDEX IF NOT EXISTS digital_employee_auto_tasks
    ON digital_employee_tasks(id) WHERE approval_id IS NOT NULL AND state='open';
CREATE INDEX IF NOT EXISTS digital_employee_task_receipts
    ON digital_employee_tasks(tenant_id,receipt_id) WHERE receipt_id IS NOT NULL;
