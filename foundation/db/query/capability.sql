-- name: CapCreateInvocation :one
WITH invocation AS (
INSERT INTO cap_invocations (tenant_id, account_id, invocation_id, capability, capability_version, origin, idempotency_key, status, input, input_digest, correlation_id, causation_id, trigger_depth, trace_id, identity_binding_id, machine_credential_id, agent_delegation_id)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, NULLIF(sqlc.arg(identity_binding_id)::text, '')::uuid,
        NULLIF(sqlc.arg(machine_credential_id)::text, '')::uuid, NULLIF(sqlc.arg(agent_delegation_id)::text, '')::uuid)
RETURNING id, created_at, tenant_id, invocation_id, account_id
), record AS (
INSERT INTO cap_execution_records(tenant_id,invocation_id,account_id,binding,actor_context)
SELECT tenant_id,invocation_id,account_id,COALESCE(sqlc.arg(execution_binding)::jsonb,'{}'::jsonb),
       CASE WHEN sqlc.arg(acting_organization_id)::bigint > 0
            THEN jsonb_build_object('actingOrganizationId', sqlc.arg(acting_organization_id)::bigint,
                                    'portal', sqlc.arg(actor_portal)::text)
            ELSE '{}'::jsonb END
FROM invocation
)
SELECT id,created_at FROM invocation;

-- name: CapFindIdempotent :one
SELECT id, invocation_id, capability, capability_version, status, result, error_code, approval_id, trace_id, created_at, finished_at, account_id, input_digest,
       COALESCE(identity_binding_id::text, '')::text AS identity_binding_id,
       COALESCE(machine_credential_id::text, '')::text AS machine_credential_id,
       COALESCE(agent_delegation_id::text, '')::text AS agent_delegation_id,
       EXISTS (
           SELECT 1 FROM iam_accounts placement
           LEFT JOIN iam_login_accounts login ON login.id = placement.login_account_id
           JOIN iam_tenant_memberships member ON member.tenant_id = placement.tenant_id
                AND member.principal_id = COALESCE(login.principal_id, placement.machine_principal_id)
           WHERE placement.tenant_id = cap_invocations.tenant_id AND placement.id = cap_invocations.account_id
             AND member.access_revoked_at >= cap_invocations.created_at
       ) AS membership_revoked_since_invocation
FROM cap_invocations
WHERE cap_invocations.tenant_id = $1 AND cap_invocations.capability = $2
    AND cap_invocations.idempotency_key = $3 AND cap_invocations.idempotency_key <> '';

-- name: CapFinishInvocation :one
WITH finished AS (
  UPDATE cap_invocations
  SET status = sqlc.arg(status), result = sqlc.arg(result), error_code = sqlc.arg(error_code),
      duration_ms = sqlc.arg(duration_ms), finished_at = now()
  WHERE cap_invocations.tenant_id = $1 AND cap_invocations.invocation_id = $2 AND cap_invocations.status IN ('executing','awaiting_approval')
  RETURNING cap_invocations.tenant_id, cap_invocations.invocation_id, cap_invocations.approval_id, cap_invocations.status, cap_invocations.error_code
), completed AS (
  UPDATE cap_approvals a
  SET status = CASE WHEN f.status = 'succeeded' THEN 'executed' ELSE 'failed' END,
      execution_code = f.error_code
  FROM finished f
  WHERE a.tenant_id = f.tenant_id AND a.invocation_id = f.invocation_id
    AND a.status = 'approved'
  RETURNING a.id
)
SELECT EXISTS (SELECT 1 FROM finished) AS changed;

-- name: CapSetInvocationStatus :execrows
UPDATE cap_invocations SET status = sqlc.arg(status), approval_id = sqlc.arg(approval_id)
WHERE tenant_id = $1 AND invocation_id = $2 AND status='awaiting_approval';

-- name: CapGetInvocation :one
SELECT id, invocation_id, capability, capability_version, origin, status, input, input_digest,
       result, error_code, approval_id, correlation_id, causation_id, trigger_depth,
       duration_ms, trace_id, created_at, finished_at
FROM cap_invocations
WHERE tenant_id = $1 AND account_id = $2 AND invocation_id = $3
AND identity_binding_id IS NOT DISTINCT FROM NULLIF(sqlc.arg(binding)::text, '')::uuid;

-- name: CapListInvocations :many
SELECT id, invocation_id, capability, capability_version, origin, status, input, input_digest,
       result, error_code, approval_id, correlation_id, causation_id, trigger_depth,
       duration_ms, trace_id, created_at, finished_at
FROM cap_invocations
WHERE tenant_id = $1 AND account_id = $2
AND identity_binding_id IS NOT DISTINCT FROM NULLIF(sqlc.arg(binding)::text, '')::uuid
ORDER BY id DESC
LIMIT sqlc.arg(max_rows)::int;

-- name: CapAppendOutbox :exec
INSERT INTO cap_outbox (tenant_id, event_id, event_type, aggregate_type, aggregate_id, payload, invocation_id, account_id, correlation_id, causation_id, trigger_depth, identity_binding_id)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, NULLIF(sqlc.arg(identity_binding_id)::text, '')::uuid)
ON CONFLICT (tenant_id, event_id) DO NOTHING;

-- name: CapClaimOutbox :many
WITH claimed AS (
  SELECT id FROM cap_outbox
  WHERE status = 'pending' AND available_at <= now()
  ORDER BY id
  LIMIT sqlc.arg(max_rows)::int
  FOR UPDATE SKIP LOCKED
)
UPDATE cap_outbox o SET attempts = o.attempts + 1
FROM claimed c WHERE o.id = c.id
RETURNING o.id, o.tenant_id, o.event_id, o.event_type, o.aggregate_type, o.aggregate_id, o.payload,
          o.invocation_id, o.account_id, o.correlation_id, o.causation_id, o.trigger_depth, o.attempts,
          COALESCE(o.identity_binding_id::text, '')::text AS identity_binding_id;

-- name: CapMarkOutboxPublished :execrows
UPDATE cap_outbox SET status = 'published', published_at = now()
WHERE id = $1 AND status='pending' AND attempts=$2;

-- name: CapMarkOutboxFailed :execrows
UPDATE cap_outbox SET status = 'failed'
WHERE id = $1 AND status='pending' AND attempts=$2;

-- name: CapRescheduleOutbox :execrows
UPDATE cap_outbox SET available_at = now() + make_interval(secs => sqlc.arg(delay_seconds)::int)
WHERE id = $1 AND status='pending' AND attempts=sqlc.arg(attempts);

-- name: CapAppendEvent :execrows
INSERT INTO cap_events (tenant_id, event_id, event_type, aggregate_type, aggregate_id, payload, invocation_id, account_id, correlation_id, causation_id, trigger_depth, identity_binding_id, delivery_protocol)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, NULLIF(sqlc.arg(identity_binding_id)::text, '')::uuid, sqlc.arg(delivery_protocol))
ON CONFLICT (tenant_id, event_id) DO NOTHING;

-- name: CapListEvents :many
SELECT e.id, e.event_id, e.event_type, e.aggregate_type, e.aggregate_id, e.payload, e.invocation_id,
       e.account_id, e.correlation_id, e.causation_id, e.trigger_depth, e.created_at, e.delivery_protocol,
       COALESCE((SELECT jsonb_agg(jsonb_build_object(
           'consumer',d.consumer_key,'version',d.consumer_version,'status',d.status,
           'attempts',d.attempts,'errorCode',d.last_error_code) ORDER BY d.consumer_key)
         FROM cap_event_deliveries d WHERE d.tenant_id=e.tenant_id AND d.event_id=e.event_id),'[]'::jsonb)::jsonb AS deliveries,
       COALESCE((SELECT jsonb_agg(jsonb_build_object(
           'policy',x.policy_id,'version',x.policy_version,'status',x.status,'attempts',x.attempts,
           'errorCode',x.error_code,'reviewReason',x.review_reason,'runId',COALESCE(r.id,0),'runStatus',COALESCE(r.status,''),
           'invocations',COALESCE((SELECT jsonb_agg(jsonb_build_object(
               'invocationId',i.invocation_id,'capability',i.capability,'version',i.capability_version,
               'status',i.status,'errorCode',i.error_code,
               'issueReason',CASE WHEN i.status='failed' THEN COALESCE(i.result#>>'{issue,reason}','') ELSE '' END,
               'approvalId',COALESCE(a.id,0),'approvalStatus',COALESCE(a.status,''),
               'approvalExpiresAt',a.expires_at,
               'receipts',COALESCE((SELECT jsonb_agg(o.event_type ORDER BY o.id)
                 FROM cap_outbox o WHERE o.tenant_id=i.tenant_id AND o.invocation_id=i.invocation_id
                   AND i.status='succeeded' AND o.account_id=i.account_id
                   AND o.identity_binding_id IS NOT DISTINCT FROM i.identity_binding_id),'[]'::jsonb)
             ) ORDER BY i.id)
             FROM cap_invocations i LEFT JOIN cap_approvals a ON a.tenant_id=i.tenant_id AND a.account_id=i.account_id
               AND a.id=i.approval_id AND a.invocation_id=i.invocation_id
               AND a.identity_binding_id IS NOT DISTINCT FROM i.identity_binding_id
             WHERE i.tenant_id=r.tenant_id AND i.account_id=r.account_id AND i.origin='agent'
               AND i.identity_binding_id IS NOT DISTINCT FROM r.identity_binding_id
               AND i.correlation_id=r.correlation_id AND i.causation_id='run:'||r.id::text),'[]'::jsonb)
         ) ORDER BY x.policy_id)
         FROM ai_trigger_executions x LEFT JOIN ai_runs r ON r.tenant_id=x.tenant_id AND r.id=x.run_id
           AND r.origin='event' AND r.trigger_policy=x.policy_id AND r.event_id=e.event_id
           AND r.account_id=e.account_id AND r.identity_binding_id IS NOT DISTINCT FROM e.identity_binding_id
         WHERE x.tenant_id=e.tenant_id AND x.event_id=e.event_id),'[]'::jsonb)::jsonb AS executions,
       COALESCE(triggered.ai_status, '')::text AS ai_status,
       COALESCE(triggered.policy_id, '')::text AS ai_policy,
       COALESCE(triggered.run_id, 0)::bigint AS ai_run_id
FROM cap_events e
LEFT JOIN LATERAL (
  SELECT x.policy_id, r.id AS run_id,
         CASE WHEN x.review_reason<>'' THEN 'needs_review'
              WHEN x.status='completed' AND r.status='awaiting_approval'
              THEN r.status ELSE x.status END AS ai_status
  FROM ai_trigger_executions x
  LEFT JOIN ai_runs r ON r.tenant_id=x.tenant_id AND r.id=x.run_id AND r.origin='event'
    AND r.trigger_policy=x.policy_id AND r.event_id=e.event_id AND r.account_id=e.account_id
    AND r.identity_binding_id IS NOT DISTINCT FROM e.identity_binding_id
  WHERE x.tenant_id=e.tenant_id AND x.event_id=e.event_id
  ORDER BY x.id DESC LIMIT 1
) triggered ON true
WHERE e.tenant_id = $1 AND (sqlc.arg(reviewer)::bool OR (
    e.account_id = $2
    AND e.identity_binding_id IS NOT DISTINCT FROM NULLIF(sqlc.arg(binding)::text, '')::uuid
))
ORDER BY e.id DESC
LIMIT sqlc.arg(max_rows)::int;

-- name: CapCreateApproval :one
INSERT INTO cap_approvals (tenant_id, account_id, capability, capability_version, invocation_id, risk, approval, status, arguments, arguments_digest, expires_at, action_key, identity_binding_id)
VALUES ($1, $2, $3, $4, $5, $6, $7, 'pending', $8, $9, now() + make_interval(mins => sqlc.arg(expires_minutes)::int), sqlc.arg(action_key), NULLIF(sqlc.arg(identity_binding_id)::text, '')::uuid)
ON CONFLICT (tenant_id, capability, account_id, arguments_digest, action_key, identity_binding_id) WHERE status = 'pending'
DO NOTHING
RETURNING id;

-- name: CapGetApproval :one
SELECT id, tenant_id, account_id, capability, capability_version, invocation_id, risk, approval,
       arguments, arguments_digest, status, requested_at, expires_at, decided_by, decided_at,
       decision_note, execution_code, action_key, identity_binding_id
FROM cap_approvals
WHERE tenant_id = $1 AND id = $2;

-- name: CapListApprovals :many
SELECT id, tenant_id, account_id, capability, capability_version, invocation_id, risk, approval,
       arguments, arguments_digest, status, requested_at, expires_at, decided_by, decided_at,
       decision_note, execution_code, action_key, identity_binding_id
FROM cap_approvals
WHERE tenant_id = $1 AND status = 'pending' AND (
    (sqlc.arg(reviewer)::bool AND account_id <> $2) OR (
        account_id = $2
        AND identity_binding_id IS NOT DISTINCT FROM NULLIF(sqlc.arg(binding)::text, '')::uuid
    )
)
ORDER BY id DESC
LIMIT 100;

-- name: CapDecideApproval :one
WITH decision AS (
  UPDATE cap_approvals
  SET status = sqlc.arg(status), decided_by = sqlc.arg(decided_by), decided_at = now(),
      decision_note = sqlc.arg(decision_note),
      execution_code = CASE WHEN sqlc.arg(status)::text = 'rejected' THEN 'rejected' ELSE '' END
  WHERE cap_approvals.tenant_id = $1 AND cap_approvals.id = $2 AND cap_approvals.status = 'pending' AND cap_approvals.expires_at > now()
  RETURNING cap_approvals.tenant_id, cap_approvals.invocation_id, cap_approvals.id, cap_approvals.status
), cancelled AS (
  UPDATE cap_invocations i SET status='cancelled', error_code='rejected', finished_at=now()
  FROM decision d WHERE d.status='rejected' AND i.tenant_id=d.tenant_id AND (i.invocation_id=d.invocation_id OR i.approval_id=d.id)
    AND i.status='awaiting_approval'
)
SELECT EXISTS (SELECT 1 FROM decision) AS decided;

-- name: CapCompleteApproval :execrows
UPDATE cap_approvals SET status = sqlc.arg(status), execution_code = sqlc.arg(execution_code)
WHERE tenant_id = $1 AND id = $2 AND status = 'approved';

-- name: CapExpireApprovals :exec
WITH expired AS (
  UPDATE cap_approvals SET status='expired', execution_code='expired'
  WHERE cap_approvals.tenant_id=$1 AND cap_approvals.status='pending' AND cap_approvals.expires_at <= now()
  RETURNING cap_approvals.tenant_id, cap_approvals.invocation_id, cap_approvals.id
)
UPDATE cap_invocations i SET status='cancelled', error_code='expired', finished_at=now()
FROM expired a WHERE i.tenant_id=a.tenant_id AND (i.invocation_id=a.invocation_id OR i.approval_id=a.id) AND i.status='awaiting_approval';

-- name: AITriggerPoliciesForEvent :many
SELECT id, tenant_id, policy_id, version, enabled, event_type, agent, mode, instruction, max_depth
FROM ai_trigger_policies
WHERE event_type = $2 AND enabled AND (tenant_id = $1 OR tenant_id = '*')
ORDER BY (tenant_id = $1) DESC, version DESC;

-- name: AITriggerExecutionCreate :one
INSERT INTO ai_trigger_executions (tenant_id, policy_id, policy_version, event_id, status)
VALUES ($1, $2, $3, $4, 'queued')
ON CONFLICT (tenant_id, policy_id, event_id) DO NOTHING
RETURNING id;

-- name: AITriggerExecutionStart :execrows
UPDATE ai_trigger_executions SET status='running', started_at=now(), run_id=sqlc.arg(run_id)
WHERE tenant_id=$1 AND id=$2 AND policy_id=sqlc.arg(policy_id)
  AND event_id=sqlc.arg(event_id) AND status='queued' AND run_id IS NULL AND delivery_protocol=1;

-- name: AITriggerExecutionFinish :execrows
UPDATE ai_trigger_executions
SET status=sqlc.arg(status), error_code=sqlc.arg(error_code), finished_at=now()
WHERE tenant_id=$1 AND id=$2 AND status IN ('queued','running')
  AND delivery_protocol=1 AND run_id IS NOT DISTINCT FROM sqlc.narg(run_id)::bigint;

-- name: AITriggerReconcileRuns :execrows
-- Only a matching durable task outcome proves that an interrupted trigger
-- finished. Never re-run the model or infer a result for an unlinked claim.
UPDATE ai_trigger_executions x
SET status=CASE WHEN r.status IN ('completed','awaiting_approval') THEN 'completed' ELSE 'failed' END,
    error_code=r.error_code, finished_at=r.finished_at
FROM ai_runs r
WHERE x.delivery_protocol=1 AND x.status='running' AND x.started_at < now()-make_interval(secs => sqlc.arg(age_seconds)::int)
  AND x.tenant_id=r.tenant_id AND x.run_id=r.id AND x.event_id=r.event_id
  AND x.policy_id=r.trigger_policy AND r.origin='event' AND r.finished_at IS NOT NULL
  AND r.status IN ('completed','awaiting_approval','failed','cancelled');

-- name: AITriggerExecutionList :many
SELECT id, tenant_id, policy_id, policy_version, event_id, run_id, status, error_code, created_at, started_at, finished_at
FROM ai_trigger_executions
WHERE tenant_id = $1
ORDER BY id DESC
LIMIT sqlc.arg(max_rows)::int;

-- name: ExampleRecordCreate :one
INSERT INTO example_records (tenant_id, title, created_by) VALUES ($1, $2, $3)
RETURNING id, tenant_id, title, status, created_by, created_at, updated_at;

-- name: ExampleRecordGet :one
SELECT id, tenant_id, title, status, created_by, created_at, updated_at
FROM example_records WHERE tenant_id = $1 AND id = $2 AND created_by = $3;

-- name: ExampleRecordList :many
SELECT id, tenant_id, title, status, created_by, created_at, updated_at
FROM example_records WHERE tenant_id = $1
ORDER BY id DESC
LIMIT sqlc.arg(max_rows)::int;

-- name: ExampleRecordArchive :one
UPDATE example_records SET status = 'archived', updated_at = now()
WHERE tenant_id = $1 AND id = $2 AND status <> 'archived'
RETURNING id, tenant_id, title, status, created_by, created_at, updated_at;

-- name: CapInvocationTrace :one
SELECT idempotency_key, trace_id, correlation_id, causation_id, trigger_depth, capability, capability_version, origin,
       COALESCE(machine_credential_id::text, '')::text AS machine_credential_id,
       COALESCE(agent_delegation_id::text, '')::text AS agent_delegation_id
FROM cap_invocations
WHERE tenant_id = $1 AND invocation_id = $2;

-- name: CapResumeInvocation :execrows
UPDATE cap_invocations SET status = 'executing' WHERE tenant_id = $1 AND invocation_id = $2 AND status = 'awaiting_approval';

-- name: CapListInvocationsByCorrelation :many
SELECT id, invocation_id, capability, capability_version, origin, status, input, input_digest,
       result, error_code, approval_id, correlation_id, causation_id, trigger_depth,
       duration_ms, trace_id, created_at, finished_at
FROM cap_invocations
WHERE tenant_id = $1 AND correlation_id = $2
ORDER BY id ASC
LIMIT 100;

-- name: CapPendingApprovalFor :one
SELECT a.id, a.invocation_id, i.trace_id
FROM cap_approvals a
JOIN cap_invocations i ON i.tenant_id = a.tenant_id AND i.invocation_id = a.invocation_id
WHERE a.tenant_id = $1 AND a.capability = $2 AND a.account_id = $3 AND a.arguments_digest = $4 AND a.action_key = $5 AND a.status = 'pending' AND a.expires_at > now()
AND a.capability_version = sqlc.arg(capability_version) AND i.status = 'awaiting_approval' AND i.approval_id = a.id
AND a.identity_binding_id IS NOT DISTINCT FROM NULLIF(sqlc.arg(identity_binding_id)::text, '')::uuid
AND i.machine_credential_id IS NOT DISTINCT FROM NULLIF(sqlc.arg(machine_credential_id)::text, '')::uuid
AND i.agent_delegation_id IS NOT DISTINCT FROM NULLIF(sqlc.arg(agent_delegation_id)::text, '')::uuid
LIMIT 1;
