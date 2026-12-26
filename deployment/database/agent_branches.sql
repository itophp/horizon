-- Branches are scoped to the parent run. They never create independent
-- conversations, handoff turns or identities.
CREATE TABLE IF NOT EXISTS ai_agent_branches (
    tenant_id text NOT NULL,
    id bigint GENERATED ALWAYS AS IDENTITY,
    run_id bigint NOT NULL,
    agent_ref text NOT NULL,
    model text NOT NULL,
    status text NOT NULL CHECK (status IN ('running','completed','awaiting_approval','failed','cancelled')),
    summary text NOT NULL DEFAULT '',
    limitations jsonb NOT NULL DEFAULT '[]' CHECK (jsonb_typeof(limitations) = 'array'),
    error_code text NOT NULL DEFAULT '',
    prompt_tokens integer NOT NULL DEFAULT 0 CHECK (prompt_tokens >= 0),
    completion_tokens integer NOT NULL DEFAULT 0 CHECK (completion_tokens >= 0),
    tool_calls integer NOT NULL DEFAULT 0 CHECK (tool_calls >= 0),
    write_started boolean NOT NULL DEFAULT false,
    invocation_ids jsonb NOT NULL DEFAULT '[]' CHECK (jsonb_typeof(invocation_ids) = 'array'),
    created_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    finished_at timestamptz,
    PRIMARY KEY (tenant_id,id),
    FOREIGN KEY (tenant_id,run_id) REFERENCES ai_runs(tenant_id,id) ON DELETE CASCADE
);
CREATE INDEX IF NOT EXISTS ai_agent_branches_by_run ON ai_agent_branches(tenant_id,run_id,id);
