-- A job is a scheduling record. Each attempt owns a distinct ai_runs row in
-- the original conversation; the question and answer are never copied here.
CREATE TABLE IF NOT EXISTS ai_jobs (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    tenant_id text NOT NULL,
    account_id bigint NOT NULL,
    subject_id text NOT NULL,
    department_id bigint NOT NULL,
    identity_binding_id uuid,
    organization_id bigint NOT NULL,
    portal text NOT NULL,
    causation_id text NOT NULL,
    agent_name text NOT NULL,
    run_id bigint NOT NULL,
    status text NOT NULL DEFAULT 'queued' CHECK (status IN ('queued','running','completed','failed','cancelled')),
    revision bigint NOT NULL DEFAULT 1 CHECK (revision > 0),
    attempts integer NOT NULL DEFAULT 0 CHECK (attempts >= 0),
    lease_until timestamptz,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (tenant_id, causation_id),
    UNIQUE (tenant_id, run_id),
    FOREIGN KEY (tenant_id, run_id) REFERENCES ai_runs(tenant_id, id) ON DELETE CASCADE,
    CHECK ((status = 'running') = (lease_until IS NOT NULL))
);
CREATE INDEX IF NOT EXISTS ai_jobs_ready ON ai_jobs(lease_until, id) WHERE status IN ('queued','running');
CREATE INDEX IF NOT EXISTS ai_jobs_owner ON ai_jobs(tenant_id, account_id, id DESC);

-- Include every attempt, even after a retry replaced the job's current run.
CREATE OR REPLACE VIEW ai_job_scopes AS
SELECT j.tenant_id,j.account_id,j.subject_id,j.department_id,j.identity_binding_id,j.organization_id,j.portal,
       r.session_id,r.id AS run_id
FROM ai_jobs j JOIN ai_runs r ON r.tenant_id=j.tenant_id AND r.account_id=j.account_id
    AND r.origin='automation' AND r.causation_id=j.causation_id;

CREATE OR REPLACE VIEW ai_team_scopes AS
SELECT t.tenant_id,t.account_id,t.subject_id,t.department_id,t.identity_binding_id,t.organization_id,t.portal,t.session_id,t.run_id
FROM ai_task_owners t JOIN ai_runs r ON r.tenant_id=t.tenant_id AND r.id=t.run_id
WHERE r.context->>'collaboration' IN ('dynamic','workflow')
UNION ALL
SELECT tenant_id,account_id,subject_id,department_id,identity_binding_id,organization_id,portal,session_id,run_id
FROM ai_job_scopes;

-- The workbench filters whole-session operations, turn history and run detail
-- on the same trusted identity. A team may also be a handoff.
CREATE OR REPLACE VIEW ai_workbench_scopes AS
SELECT tenant_id,account_id,subject_id,department_id,identity_binding_id,organization_id,portal,session_id,run_id
FROM ai_task_inbox
UNION ALL
SELECT tenant_id,account_id,subject_id,department_id,identity_binding_id,organization_id,portal,session_id,run_id
FROM ai_team_scopes;
