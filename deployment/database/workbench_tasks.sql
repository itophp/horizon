-- Recovery metadata only. The AI run and the existing Gateway receipt remain
-- the sources of the execution plan, owner, binding, arguments and outcome.
CREATE TABLE IF NOT EXISTS ai_task_turns (
    tenant_id text NOT NULL,
    run_id bigint NOT NULL,
    root_run_id bigint NOT NULL,
    parent_run_id bigint,
    subject_id text NOT NULL CHECK (subject_id <> ''),
    organization_id bigint NOT NULL,
    portal text NOT NULL,
    status text NOT NULL DEFAULT 'running' CHECK (status IN
        ('running','waiting','resumed','settled','cancelled','expired','blocked','needs_review')),
    revision bigint NOT NULL DEFAULT 1 CHECK (revision > 0),
    lease_until timestamptz,
    attempts integer NOT NULL DEFAULT 0 CHECK (attempts >= 0),
    error_code text NOT NULL DEFAULT '',
    PRIMARY KEY (tenant_id, run_id),
    UNIQUE (tenant_id, parent_run_id),
    FOREIGN KEY (tenant_id, run_id) REFERENCES ai_runs(tenant_id,id) ON DELETE CASCADE,
    FOREIGN KEY (tenant_id, root_run_id) REFERENCES ai_runs(tenant_id,id) ON DELETE CASCADE,
    FOREIGN KEY (tenant_id, parent_run_id) REFERENCES ai_runs(tenant_id,id) ON DELETE CASCADE,
    CHECK (root_run_id <= run_id AND (parent_run_id IS NULL OR parent_run_id < run_id))
);
CREATE INDEX IF NOT EXISTS ai_task_turns_ready ON ai_task_turns(lease_until,run_id) WHERE status='waiting';
CREATE INDEX IF NOT EXISTS ai_task_turns_root ON ai_task_turns(tenant_id,root_run_id,run_id);

CREATE TABLE IF NOT EXISTS ai_task_waits (
    tenant_id text NOT NULL,
    ref uuid NOT NULL DEFAULT gen_random_uuid(),
    run_id bigint NOT NULL,
    kind text NOT NULL CHECK (kind IN ('clarification','device_sign_out','access_review')),
    source_invocation text NOT NULL,
    resource_ref text NOT NULL,
    capability text NOT NULL,
    capability_version text NOT NULL,
    status text NOT NULL DEFAULT 'waiting' CHECK (status IN ('waiting','resolved','expired','cancelled')),
    revision bigint NOT NULL DEFAULT 1 CHECK (revision > 0),
    choice_id bigint,
    proof_invocation text,
    expires_at timestamptz NOT NULL DEFAULT (now() + interval '24 hours'),
    PRIMARY KEY (tenant_id,ref),
    UNIQUE (tenant_id,run_id,kind,resource_ref),
    FOREIGN KEY (tenant_id,run_id) REFERENCES ai_task_turns(tenant_id,run_id) ON DELETE CASCADE,
    FOREIGN KEY (tenant_id,source_invocation) REFERENCES cap_invocations(tenant_id,invocation_id),
    FOREIGN KEY (tenant_id,proof_invocation) REFERENCES cap_invocations(tenant_id,invocation_id),
    UNIQUE (tenant_id,proof_invocation),
    CHECK ((status='resolved') = (proof_invocation IS NOT NULL)),
    CHECK ((kind='clarification' AND status='resolved') = (choice_id IS NOT NULL))
);
CREATE INDEX IF NOT EXISTS ai_task_waits_expiry ON ai_task_waits(expires_at) WHERE status='waiting';

CREATE OR REPLACE VIEW ai_task_owners AS
SELECT t.tenant_id,t.run_id,t.root_run_id,t.parent_run_id,t.subject_id,t.organization_id,t.portal,
       t.status,t.revision,t.error_code,r.account_id,r.department_id,r.identity_binding_id,r.session_id,
       r.correlation_id,r.created_at,r.status AS run_status
FROM ai_task_turns t JOIN ai_runs r ON r.tenant_id=t.tenant_id AND r.id=t.run_id
WHERE r.origin='human-ui' AND NOT EXISTS (
    SELECT 1 FROM ai_conversations c WHERE c.tenant_id=r.tenant_id AND c.account_id=r.account_id
    AND c.session_id=r.session_id AND c.deleted_at IS NOT NULL
);

-- One source per original invocation, including cards settled while the model
-- was still responding. No approval payload, result, session key or note.
CREATE OR REPLACE VIEW ai_task_approvals AS
SELECT r.tenant_id,r.id AS run_id,i.invocation_id,i.capability,i.capability_version,i.approval_id,
       i.status,i.error_code,a.expires_at,a.status AS approval_status,a.approval,
       (a.arguments ? 'secureSession') AS protected
FROM ai_runs r JOIN cap_invocations i ON i.tenant_id=r.tenant_id AND i.account_id=r.account_id
    AND i.correlation_id=r.correlation_id AND i.causation_id=('run:' || r.id::text)
    AND i.identity_binding_id IS NOT DISTINCT FROM r.identity_binding_id AND i.origin='agent'
JOIN cap_approvals a ON a.tenant_id=i.tenant_id AND a.account_id=i.account_id AND a.id=i.approval_id
    AND a.identity_binding_id IS NOT DISTINCT FROM i.identity_binding_id
WHERE r.origin='human-ui' AND i.approval_id>0;

-- The durable workflow owns its checkpoint, lease, version and recovery.
-- Enqueueing that workflow is not a successful business completion.
CREATE OR REPLACE VIEW ai_task_workflows AS
SELECT r.tenant_id,r.id AS run_id,w.id AS workflow_run_id,i.invocation_id,w.status,w.error_code
FROM ai_runs r JOIN cap_invocations i ON i.tenant_id=r.tenant_id AND i.account_id=r.account_id
    AND i.correlation_id=r.correlation_id AND i.causation_id=('run:' || r.id::text)
    AND i.identity_binding_id IS NOT DISTINCT FROM r.identity_binding_id AND i.origin='agent'
JOIN ai_runs w ON w.tenant_id=i.tenant_id AND w.account_id=i.account_id AND w.causation_id=i.invocation_id
    AND w.identity_binding_id IS NOT DISTINCT FROM i.identity_binding_id AND w.correlation_id=i.correlation_id
WHERE r.origin='human-ui' AND w.origin='workflow' AND w.agent='orchestration';

-- A normal chat turn is not a handoff. Use the very same set for the
-- inbox and for checking which run history requires the original context.
CREATE OR REPLACE VIEW ai_task_inbox AS
SELECT o.*,page.lease_until AS page_expiry,(COALESCE(page.lease_token,'')='claimed') AS page_claimed
FROM ai_task_owners o
LEFT JOIN orch_checkpoints page ON page.tenant_id=o.tenant_id AND page.run_id=o.run_id
    AND page.checkpoint_key='embedded:manifest' AND page.lease_token<>'' AND o.run_status='running'
WHERE (o.status IN ('waiting','resumed','cancelled','expired','needs_review') OR o.parent_run_id IS NOT NULL
    OR page.run_id IS NOT NULL
    OR EXISTS (SELECT 1 FROM ai_task_workflows f WHERE f.tenant_id=o.tenant_id AND f.run_id=o.run_id)
    OR EXISTS (SELECT 1 FROM ai_task_waits w WHERE w.tenant_id=o.tenant_id AND w.run_id=o.run_id)
    OR EXISTS (SELECT 1 FROM ai_task_approvals a WHERE a.tenant_id=o.tenant_id AND a.run_id=o.run_id));
