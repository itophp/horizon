-- Existing publishers keep their original protocol and do not generate work.
ALTER TABLE cap_events ADD COLUMN IF NOT EXISTS delivery_protocol integer NOT NULL DEFAULT 1 CHECK (delivery_protocol BETWEEN 1 AND 2);

CREATE TABLE IF NOT EXISTS cap_event_deliveries (
    tenant_id text NOT NULL,
    event_id text NOT NULL,
    consumer_key text NOT NULL,
    consumer_version integer NOT NULL CHECK (consumer_version > 0),
    status text NOT NULL CHECK (status IN ('pending','leased','retry','completed','quarantined')),
    attempts integer NOT NULL DEFAULT 0 CHECK (attempts >= 0),
    available_at timestamptz NOT NULL DEFAULT now(),
    lease_until timestamptz,
    lease_epoch bigint NOT NULL DEFAULT 0 CHECK (lease_epoch >= 0),
    last_error_code text NOT NULL DEFAULT '',
    finished_at timestamptz,
    PRIMARY KEY (tenant_id,event_id,consumer_key),
    FOREIGN KEY (tenant_id,event_id) REFERENCES cap_events(tenant_id,event_id),
    CHECK ((status='leased') = (lease_until IS NOT NULL)),
    CHECK ((status IN ('completed','quarantined')) = (finished_at IS NOT NULL))
);
CREATE INDEX IF NOT EXISTS cap_deliveries_ready ON cap_event_deliveries(available_at,tenant_id,event_id) WHERE status IN ('pending','retry');
CREATE INDEX IF NOT EXISTS cap_deliveries_expired ON cap_event_deliveries(lease_until,tenant_id) WHERE status='leased';

-- Do not infer protocol from missing rows, nor change the legacy status enum.
ALTER TABLE ai_trigger_executions ADD COLUMN IF NOT EXISTS delivery_protocol integer NOT NULL DEFAULT 1 CHECK (delivery_protocol BETWEEN 1 AND 2);
ALTER TABLE ai_trigger_executions ADD COLUMN IF NOT EXISTS policy_tenant text NOT NULL DEFAULT '';
ALTER TABLE ai_trigger_executions ADD COLUMN IF NOT EXISTS policy_digest text NOT NULL DEFAULT '';
ALTER TABLE ai_trigger_executions ADD COLUMN IF NOT EXISTS agent_mode text NOT NULL DEFAULT 'unclaimed' CHECK (agent_mode IN ('unclaimed','native','managed'));
ALTER TABLE ai_trigger_executions ADD COLUMN IF NOT EXISTS agent_ref text NOT NULL DEFAULT '';
ALTER TABLE ai_trigger_executions ADD COLUMN IF NOT EXISTS agent_digest text NOT NULL DEFAULT '';
ALTER TABLE ai_trigger_executions ADD COLUMN IF NOT EXISTS lease_epoch bigint NOT NULL DEFAULT 0 CHECK (lease_epoch >= 0);
ALTER TABLE ai_trigger_executions ADD COLUMN IF NOT EXISTS lease_until timestamptz;
ALTER TABLE ai_trigger_executions ADD COLUMN IF NOT EXISTS available_at timestamptz NOT NULL DEFAULT now();
ALTER TABLE ai_trigger_executions ADD COLUMN IF NOT EXISTS attempts integer NOT NULL DEFAULT 0 CHECK (attempts >= 0);
ALTER TABLE ai_trigger_executions ADD COLUMN IF NOT EXISTS disposition_revision bigint NOT NULL DEFAULT 0 CHECK (disposition_revision >= 0);
ALTER TABLE ai_trigger_executions ADD COLUMN IF NOT EXISTS review_reason text NOT NULL DEFAULT '';
CREATE INDEX IF NOT EXISTS ai_trigger_ready ON ai_trigger_executions(available_at,tenant_id,event_id)
    WHERE delivery_protocol=2 AND status='queued' AND run_id IS NULL AND review_reason='' AND lease_until IS NULL;
CREATE INDEX IF NOT EXISTS ai_trigger_expired ON ai_trigger_executions(lease_until,tenant_id)
    WHERE delivery_protocol=2 AND status='queued' AND run_id IS NULL AND review_reason='' AND lease_until IS NOT NULL;
CREATE INDEX IF NOT EXISTS ai_trigger_running ON ai_trigger_executions(started_at,tenant_id)
    WHERE delivery_protocol=2 AND status='running';
CREATE INDEX IF NOT EXISTS ai_trigger_event ON ai_trigger_executions(tenant_id,event_id,id);
CREATE INDEX IF NOT EXISTS cap_outbox_receipts ON cap_outbox(tenant_id,invocation_id) WHERE invocation_id<>'';
CREATE INDEX IF NOT EXISTS cap_agent_source ON cap_invocations(tenant_id,correlation_id,causation_id) WHERE origin='agent';
