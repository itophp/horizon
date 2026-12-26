-- name: AIJobStart :one
INSERT INTO ai_jobs(tenant_id, account_id, subject_id, department_id, identity_binding_id,
    organization_id, portal, causation_id, agent_name, run_id)
VALUES(sqlc.arg(tenant_id),sqlc.arg(account_id),sqlc.arg(subject_id),sqlc.arg(department_id),
    NULLIF(sqlc.arg(binding_id)::text,'')::uuid,sqlc.arg(organization_id),sqlc.arg(portal),
    sqlc.arg(causation_id),sqlc.arg(agent_name),sqlc.arg(run_id))
RETURNING id,status,revision;

-- name: AIJobList :many
-- A list never reads question/answer text. The very same predicate is used
-- for detail and before any user mutation of a particular job.
SELECT j.id,j.status,j.revision,j.attempts,j.agent_name,j.created_at,j.updated_at,j.run_id,
       r.session_id,r.error_code,(r.agent || '@' || r.instruction_version)::text AS agent_ref,
       CASE WHEN sqlc.arg(job_id)::bigint>0 THEN r.question ELSE '' END::text AS question,
       CASE WHEN sqlc.arg(job_id)::bigint>0 AND j.status='completed' THEN r.answer ELSE '' END::text AS answer
FROM ai_jobs j JOIN ai_runs r ON r.tenant_id=j.tenant_id AND r.id=j.run_id AND r.account_id=j.account_id
JOIN ai_conversations c ON c.tenant_id=r.tenant_id AND c.account_id=r.account_id AND c.session_id=r.session_id
WHERE j.tenant_id=sqlc.arg(tenant_id) AND j.account_id=sqlc.arg(account_id)
    AND j.subject_id=sqlc.arg(subject_id) AND j.department_id=sqlc.arg(department_id)
    AND j.organization_id=sqlc.arg(organization_id) AND j.portal=sqlc.arg(portal)
    AND j.identity_binding_id IS NOT DISTINCT FROM NULLIF(sqlc.arg(binding_id)::text,'')::uuid
    AND c.deleted_at IS NULL AND (sqlc.arg(job_id)::bigint=0 OR j.id=sqlc.arg(job_id))
    AND (sqlc.arg(before_id)::bigint=0 OR j.id<sqlc.arg(before_id))
ORDER BY j.id DESC LIMIT sqlc.arg(max_rows)::int;

-- name: AIJobClaim :one
-- Only one worker can replace a lost lease. The previous attempt's run is
-- checked in a fresh statement after locking this row.
SELECT j.id,j.tenant_id,j.account_id,j.subject_id,j.department_id,j.organization_id,j.portal,
       COALESCE(j.identity_binding_id::text,'')::text AS binding_id,j.run_id,j.revision,j.status
FROM ai_jobs j
WHERE j.status='queued' OR (j.status='running' AND j.lease_until<=now())
ORDER BY j.updated_at,j.id LIMIT 1 FOR UPDATE OF j SKIP LOCKED;

-- name: AIJobTransition :one
-- The revision is a fencing token. A stale worker or browser cannot settle a
-- retried job. Successful cancellation and run closure share one transaction.
UPDATE ai_jobs j SET status=sqlc.arg(next_status),revision=j.revision+1,updated_at=now(),
       attempts=j.attempts+CASE WHEN sqlc.arg(next_status)::text='running' THEN 1 ELSE 0 END,
       lease_until=CASE WHEN sqlc.arg(next_status)::text='running' THEN now()+interval '30 seconds' END,
       run_id=sqlc.arg(next_run_id)
WHERE j.tenant_id=sqlc.arg(tenant_id) AND j.id=sqlc.arg(id)
  AND j.revision=sqlc.arg(revision) AND j.run_id=sqlc.arg(run_id)
  AND j.status=sqlc.arg(prior_status)
RETURNING j.id,j.status,j.revision;

-- name: AIJobActive :one
-- Check the same attempt before each model call, including final synthesis.
SELECT EXISTS (
    SELECT 1 FROM ai_jobs j JOIN ai_runs r ON r.tenant_id=j.tenant_id AND r.id=j.run_id
    WHERE j.tenant_id=$1 AND j.id=$2 AND j.revision=$3 AND j.run_id=$4
      AND j.status='running' AND j.lease_until>now() AND r.status='running'
)::boolean;

-- name: AIJobHeartbeat :one
-- IAM revocation can terminate the root independently of the job. The worker
-- still owns its lease while cancelling in-flight requests and reconciling it.
UPDATE ai_jobs j SET lease_until=now()+interval '30 seconds'
WHERE j.tenant_id=$1 AND j.id=$2 AND j.revision=$3 AND j.status='running' AND j.lease_until>now()
RETURNING EXISTS (SELECT 1 FROM ai_runs r WHERE r.tenant_id=j.tenant_id AND r.id=j.run_id AND r.status='running')::boolean;

-- name: AIJobLockResult :one
-- Lock job then run in the same order as cancellation and lease recovery.
WITH active AS (
    SELECT a.tenant_id,a.run_id FROM ai_jobs a
    WHERE a.tenant_id=$1 AND a.id=$2 AND a.revision=$3 AND a.run_id=$4 AND a.status='running'
    FOR UPDATE
)
SELECT r.status,r.error_code FROM active j JOIN ai_runs r ON r.tenant_id=j.tenant_id AND r.id=j.run_id
FOR UPDATE OF r;

-- name: AIJobRelease :exec
UPDATE ai_jobs SET lease_until=now()
WHERE tenant_id=$1 AND id=$2 AND revision=$3 AND status='running';
