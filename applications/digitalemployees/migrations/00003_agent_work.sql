CREATE TABLE IF NOT EXISTS digital_employee_posts (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    tenant_id text NOT NULL,
    revision bigint NOT NULL DEFAULT 1,
    config jsonb NOT NULL,
    agents jsonb NOT NULL,
    enabled boolean NOT NULL DEFAULT false,
    actor_id bigint NOT NULL DEFAULT 0,
    binding_id text NOT NULL DEFAULT '',
    UNIQUE (tenant_id,id)
);

-- Each event is its own snapshot. Schedules point to the latest event for
-- each object, never a global last observation shared by unrelated objects.
CREATE TABLE IF NOT EXISTS digital_employee_runs (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    tenant_id text NOT NULL,
    post_id bigint NOT NULL,
    revision bigint NOT NULL,
    config jsonb NOT NULL,
    agents jsonb NOT NULL,
    actor_id bigint NOT NULL,
    binding_id text NOT NULL,
    trigger_kind text NOT NULL,
    reason text NOT NULL,
    sample text NOT NULL,
    event_key text NOT NULL DEFAULT '',
    object_ref text NOT NULL DEFAULT '',
    observed_at timestamptz,
    next_scan_at timestamptz,
    review_at timestamptz,
    state text NOT NULL,
    steps jsonb NOT NULL DEFAULT '[]',
    failure text NOT NULL DEFAULT '',
    created_at timestamptz NOT NULL DEFAULT now(),
    started_at timestamptz,
    updated_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (tenant_id,id),
    FOREIGN KEY (tenant_id,post_id) REFERENCES digital_employee_posts(tenant_id,id)
);
CREATE UNIQUE INDEX IF NOT EXISTS digital_employee_events_unique ON digital_employee_runs(tenant_id,post_id,event_key)
    WHERE trigger_kind='event';
CREATE INDEX IF NOT EXISTS digital_employee_object_history ON digital_employee_runs(tenant_id,post_id,revision,object_ref,observed_at DESC,id DESC)
    WHERE trigger_kind='event';
CREATE INDEX IF NOT EXISTS digital_employee_run_queue ON digital_employee_runs(state,updated_at,id)
    WHERE state IN ('queued','running');
CREATE INDEX IF NOT EXISTS digital_employee_due_scans ON digital_employee_runs(next_scan_at) WHERE next_scan_at IS NOT NULL;
CREATE INDEX IF NOT EXISTS digital_employee_due_reviews ON digital_employee_runs(review_at) WHERE review_at IS NOT NULL;
CREATE TABLE IF NOT EXISTS digital_employee_drafts (
    run_id bigint NOT NULL,
    tenant_id text NOT NULL,
    content text NOT NULL,
    review text NOT NULL DEFAULT 'pending',
    note text NOT NULL DEFAULT '',
    reviewed_by bigint,
    reviewed_at timestamptz,
    created_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (tenant_id,run_id),
    FOREIGN KEY (tenant_id,run_id) REFERENCES digital_employee_runs(tenant_id,id)
);
