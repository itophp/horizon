CREATE TABLE IF NOT EXISTS ai_model_usage (
    id uuid PRIMARY KEY,
    tenant_id text NOT NULL,
    account_id bigint NOT NULL,
    department_id bigint NOT NULL,
    identity_binding_id text NOT NULL,
    organization_id bigint NOT NULL,
    portal text NOT NULL,
    agent text NOT NULL,
    agent_version text NOT NULL,
    origin text NOT NULL,
    scene text NOT NULL,
    run_ref text NOT NULL,
    session_ref text NOT NULL,
    invocation_id text NOT NULL,
    provider text NOT NULL,
    model text NOT NULL,
    model_configuration text NOT NULL,
    started_at timestamptz NOT NULL,
    finished_at timestamptz,
    status text NOT NULL CHECK (status IN ('running','succeeded','failed','cancelled','incomplete')),
    input_tokens bigint CHECK (input_tokens >= 0),
    output_tokens bigint CHECK (output_tokens >= 0),
    total_tokens bigint CHECK (total_tokens >= 0),
    cached_tokens bigint CHECK (cached_tokens >= 0),
    reasoning_tokens bigint CHECK (reasoning_tokens >= 0),
    http_status integer
);
CREATE INDEX IF NOT EXISTS ai_model_usage_tenant_time ON ai_model_usage (tenant_id, started_at DESC, id DESC);
CREATE INDEX IF NOT EXISTS ai_model_usage_owner_time ON ai_model_usage (tenant_id, account_id, identity_binding_id, started_at DESC, id DESC);
CREATE INDEX IF NOT EXISTS ai_model_usage_agent_time ON ai_model_usage (tenant_id, agent, agent_version, started_at DESC);
CREATE INDEX IF NOT EXISTS ai_model_usage_run ON ai_model_usage (tenant_id, run_ref, started_at, id);
