-- name: AITaskList :many
-- List and detail share the entire identity predicate. A reference selects
-- an item but never supplies its authority.
SELECT o.run_id,o.root_run_id,COALESCE(o.parent_run_id,0)::bigint AS parent_id,
       COALESCE(child.run_id,0)::bigint AS child_id, o.revision,o.status,o.error_code,o.run_status,
       o.session_id,o.created_at,o.correlation_id,
       o.page_expiry,o.page_claimed::boolean AS page_claimed
FROM ai_task_inbox o
LEFT JOIN ai_task_turns child ON child.tenant_id=o.tenant_id AND child.parent_run_id=o.run_id
WHERE o.tenant_id=sqlc.arg(tenant_id)::text AND o.account_id=sqlc.arg(account_id)::bigint
  AND o.department_id=sqlc.arg(department_id)::bigint AND o.subject_id=sqlc.arg(subject_id)::text
  AND o.organization_id=sqlc.arg(organization_id)::bigint AND o.portal=sqlc.arg(portal)::text
  AND o.identity_binding_id IS NOT DISTINCT FROM NULLIF(sqlc.arg(binding_id)::text,'')::uuid
  AND (sqlc.arg(run_id)::bigint=0 OR o.run_id=sqlc.arg(run_id))
  AND (sqlc.arg(before_id)::bigint=0 OR o.run_id<sqlc.arg(before_id))
  AND (sqlc.arg(wait_ref)::text='' OR EXISTS (
      SELECT 1 FROM ai_task_waits w WHERE w.tenant_id=o.tenant_id AND w.run_id=o.run_id AND w.ref::text=sqlc.arg(wait_ref)
  ))
ORDER BY o.run_id DESC LIMIT sqlc.arg(max_rows)::int;

-- name: AITaskApprovals :many
SELECT a.run_id,a.approval_id,a.approval,a.protected::boolean AS protected,a.approval_status,a.expires_at,
       a.invocation_id,a.capability,a.capability_version,a.status,a.error_code
FROM ai_task_approvals a WHERE a.tenant_id=sqlc.arg(tenant_id)::text AND a.run_id=ANY(sqlc.arg(run_ids)::bigint[])
ORDER BY a.approval_id;

-- name: AITaskWaits :many
SELECT w.run_id,w.ref,w.kind,w.source_invocation,w.resource_ref,w.capability,w.capability_version,
       w.status,w.revision,w.choice_id,w.expires_at,w.proof_invocation,
       COALESCE(i.status,'')::text AS proof_status,
       CASE WHEN w.kind='access_review' AND i.result->'data'->>'status' IN ('retained','revoked','superseded')
            THEN i.result->'data'->>'status' ELSE '' END::text AS review_outcome
FROM ai_task_waits w LEFT JOIN cap_invocations i ON i.tenant_id=w.tenant_id AND i.invocation_id=w.proof_invocation
WHERE w.tenant_id=$1 AND w.run_id=ANY(sqlc.arg(run_ids)::bigint[]) ORDER BY w.expires_at,w.ref;

-- name: AITaskSource :one
SELECT i.capability,i.capability_version,i.input,i.input_digest
FROM ai_task_owners o JOIN cap_invocations i ON i.tenant_id=o.tenant_id AND i.account_id=o.account_id
    AND i.identity_binding_id IS NOT DISTINCT FROM o.identity_binding_id
    AND i.origin='agent' AND i.correlation_id=o.correlation_id AND i.causation_id=('run:' || o.run_id::text)
WHERE o.tenant_id=sqlc.arg(tenant_id)::text AND o.account_id=sqlc.arg(account_id)::bigint
    AND o.run_id=sqlc.arg(run_id)::bigint AND i.invocation_id=sqlc.arg(invocation_id)::text AND i.status='succeeded';

-- name: AILockTask :one
SELECT t.status,t.revision,t.root_run_id,t.attempts,o.run_status
FROM ai_task_turns t JOIN ai_task_owners o ON o.tenant_id=t.tenant_id AND o.run_id=t.run_id
WHERE t.tenant_id=sqlc.arg(tenant_id) AND t.run_id=sqlc.arg(run_id)
  AND o.account_id=sqlc.arg(account_id)::bigint AND o.department_id=sqlc.arg(department_id)::bigint
  AND o.subject_id=sqlc.arg(subject_id)::text AND o.organization_id=sqlc.arg(organization_id)::bigint
  AND o.portal=sqlc.arg(portal)::text
  AND o.identity_binding_id IS NOT DISTINCT FROM NULLIF(sqlc.arg(binding_id)::text,'')::uuid
FOR UPDATE OF t;

-- name: AICreateTaskWait :one
INSERT INTO ai_task_waits(tenant_id,run_id,kind,source_invocation,resource_ref,capability,capability_version)
VALUES ($1,$2,$3,$4,$5,$6,$7)
ON CONFLICT (tenant_id,run_id,kind,resource_ref) DO NOTHING
RETURNING ref,revision,expires_at;

-- name: AIResolveTaskWait :execrows
UPDATE ai_task_waits w SET status='resolved',revision=w.revision+1,
    choice_id=NULLIF(sqlc.arg(choice_id)::bigint,0),proof_invocation=sqlc.arg(invocation_id)::text
WHERE w.tenant_id=sqlc.arg(tenant_id) AND w.run_id=sqlc.arg(run_id)
  AND w.ref::text=sqlc.arg(ref)::text AND w.revision=sqlc.arg(revision)
  AND w.kind=sqlc.arg(kind) AND w.resource_ref=sqlc.arg(resource_ref)
  AND w.capability=sqlc.arg(capability) AND w.capability_version=sqlc.arg(capability_version)
  AND w.status='waiting' AND w.expires_at>statement_timestamp()
  AND NOT EXISTS (SELECT 1 FROM ai_task_waits sibling
    WHERE sibling.tenant_id=w.tenant_id AND sibling.run_id=w.run_id AND sibling.status='waiting'
      AND sibling.expires_at<=statement_timestamp());

-- name: AIUpdateTask :execrows
UPDATE ai_task_turns t SET status=sqlc.arg(next_status),revision=t.revision+1,lease_until=NULL,error_code=sqlc.arg(error_code)
WHERE t.tenant_id=sqlc.arg(tenant_id) AND t.run_id=sqlc.arg(run_id) AND t.revision=sqlc.arg(revision) AND t.status='waiting'
  AND (sqlc.arg(next_status)::text <> 'cancelled' OR NOT EXISTS (
      SELECT 1 FROM ai_task_waits w WHERE w.tenant_id=t.tenant_id AND w.run_id=t.run_id
        AND w.status='waiting' AND w.expires_at<=statement_timestamp()
  ));

-- name: AIStopTaskWaits :exec
UPDATE ai_task_waits SET status=sqlc.arg(status),revision=revision+1
WHERE tenant_id=sqlc.arg(tenant_id) AND run_id=sqlc.arg(run_id) AND status='waiting';

-- name: AIWithdrawPendingApprovals :exec
-- Only the original unprocessed requests of the locked turn may be withdrawn.
WITH withdrawn AS (
    UPDATE cap_approvals a SET status='rejected',execution_code='cancelled',decided_at=now(),decided_by=sqlc.arg(account_id)::bigint
    FROM ai_task_approvals s
    WHERE a.tenant_id=sqlc.arg(tenant_id) AND s.tenant_id=a.tenant_id AND s.run_id=sqlc.arg(run_id)::bigint
      AND a.account_id=sqlc.arg(account_id) AND a.id=s.approval_id AND a.invocation_id=s.invocation_id
      AND a.status='pending' AND a.expires_at>now()
    RETURNING a.tenant_id,a.invocation_id
)
UPDATE cap_invocations i SET status='cancelled',error_code='cancelled',finished_at=now()
FROM withdrawn w WHERE i.tenant_id=w.tenant_id AND i.invocation_id=w.invocation_id AND i.status='awaiting_approval';

-- name: AITaskState :one
SELECT status,revision,root_run_id,attempts,subject_id,organization_id,portal
FROM ai_task_turns WHERE tenant_id=$1 AND run_id=$2;

-- name: AIClaimReadyTask :one
-- Recovery polls the source facts even when no event was delivered. The
-- attempt counter fences a worker that resumes after losing its lease.
WITH candidate AS (
    SELECT t.tenant_id,t.run_id,o.account_id,o.department_id,o.identity_binding_id
    FROM ai_task_turns t JOIN ai_task_owners o ON o.tenant_id=t.tenant_id AND o.run_id=t.run_id
    WHERE t.status='waiting' AND (t.lease_until IS NULL OR t.lease_until<=now())
      AND (sqlc.arg(all_tenants)::boolean OR t.tenant_id=ANY(sqlc.arg(tenants)::text[]))
      AND (EXISTS (SELECT 1 FROM ai_task_waits w WHERE w.tenant_id=t.tenant_id AND w.run_id=t.run_id
                       AND w.status='waiting' AND w.expires_at<=now())
        OR (NOT EXISTS (SELECT 1 FROM ai_task_waits w WHERE w.tenant_id=t.tenant_id AND w.run_id=t.run_id AND w.status='waiting')
          AND NOT EXISTS (SELECT 1 FROM ai_task_workflows f WHERE f.tenant_id=t.tenant_id AND f.run_id=t.run_id
               AND f.status IN ('running','awaiting_approval'))
          AND NOT EXISTS (SELECT 1 FROM ai_task_approvals a WHERE a.tenant_id=t.tenant_id AND a.run_id=t.run_id
               AND a.status NOT IN ('succeeded','failed','cancelled') AND (a.approval_status<>'pending' OR a.expires_at>now()))))
    ORDER BY t.lease_until NULLS FIRST,t.run_id LIMIT 1 FOR UPDATE OF t SKIP LOCKED
)
UPDATE ai_task_turns t SET attempts=t.attempts+1,lease_until=now()+interval '2 minutes'
FROM candidate c WHERE t.tenant_id=c.tenant_id AND t.run_id=c.run_id
RETURNING t.tenant_id,t.run_id,t.revision,t.attempts,t.subject_id,t.organization_id,t.portal,
          c.account_id,c.department_id,COALESCE(c.identity_binding_id::text,'')::text AS binding_id;

-- name: AIBlockClaimedTask :execrows
UPDATE ai_task_turns SET status=sqlc.arg(status),revision=revision+1,lease_until=NULL,error_code=sqlc.arg(error_code)
WHERE tenant_id=sqlc.arg(tenant_id) AND run_id=sqlc.arg(run_id) AND attempts=sqlc.arg(attempts) AND status='waiting';

-- name: AIStalledTaskChildren :many
SELECT t.tenant_id,t.run_id,o.account_id
FROM ai_task_turns t JOIN ai_task_owners o ON o.tenant_id=t.tenant_id AND o.run_id=t.run_id
WHERE t.status='running' AND t.parent_run_id IS NOT NULL AND o.run_status='running'
  AND o.created_at<now()-interval '3 minutes'
  AND (sqlc.arg(all_tenants)::boolean OR t.tenant_id=ANY(sqlc.arg(tenants)::text[]))
ORDER BY t.run_id LIMIT 20;

-- name: AITaskHiddenRuns :many
SELECT o.run_id FROM ai_workbench_scopes o
WHERE o.tenant_id=sqlc.arg(tenant_id)::text AND o.run_id=ANY(sqlc.arg(run_ids)::bigint[])
  AND (o.account_id<>sqlc.arg(account_id)::bigint OR o.department_id<>sqlc.arg(department_id)::bigint
    OR o.identity_binding_id IS DISTINCT FROM NULLIF(sqlc.arg(binding_id)::text,'')::uuid
    OR o.subject_id<>sqlc.arg(subject_id)::text OR o.organization_id<>sqlc.arg(organization_id)::bigint
    OR o.portal<>sqlc.arg(portal)::text);

-- name: AITaskPreviousCalls :many
SELECT i.capability,i.capability_version,i.input_digest,i.status,i.approval_id
FROM ai_task_owners o JOIN cap_invocations i ON i.tenant_id=o.tenant_id AND i.account_id=o.account_id
    AND i.identity_binding_id IS NOT DISTINCT FROM o.identity_binding_id AND i.origin='agent'
    AND i.correlation_id=o.correlation_id AND i.causation_id=('run:' || o.run_id::text)
WHERE o.tenant_id=sqlc.arg(tenant_id)::text AND o.root_run_id=sqlc.arg(root_run_id)::bigint AND o.account_id=sqlc.arg(account_id)::bigint;

-- name: AIExpireTaskWaits :many
-- Expiry applies even if a tenant has disabled automatic continuation.
SELECT t.tenant_id,t.run_id,t.revision,r.account_id FROM ai_task_turns t JOIN ai_runs r
    ON r.tenant_id=t.tenant_id AND r.id=t.run_id
WHERE t.status='waiting' AND EXISTS (SELECT 1 FROM ai_task_waits w WHERE w.tenant_id=t.tenant_id AND w.run_id=t.run_id
    AND w.status='waiting' AND w.expires_at<=now())
ORDER BY t.run_id LIMIT 50 FOR UPDATE OF t SKIP LOCKED;

-- name: AITaskWorkflows :many
SELECT w.run_id,w.workflow_run_id,w.invocation_id,w.status,w.error_code FROM ai_task_workflows w
WHERE w.tenant_id=sqlc.arg(tenant_id)::text AND w.run_id=ANY(sqlc.arg(run_ids)::bigint[])
ORDER BY w.workflow_run_id;
