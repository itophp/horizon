-- name: AIStartBranch :one
WITH owner AS (
    SELECT r.tenant_id,r.id FROM ai_runs r
    WHERE r.tenant_id=sqlc.arg(tenant_id) AND r.account_id=sqlc.arg(account_id)
      AND r.id=sqlc.arg(run_id) AND r.status='running'
      AND r.identity_binding_id IS NOT DISTINCT FROM NULLIF(sqlc.arg(binding_id)::text,'')::uuid
      AND NOT EXISTS (SELECT 1 FROM ai_conversations c WHERE c.tenant_id=r.tenant_id
          AND c.account_id=r.account_id AND c.session_id=r.session_id AND c.deleted_at IS NOT NULL)
    FOR UPDATE OF r
)
INSERT INTO ai_agent_branches(tenant_id,run_id,agent_ref,model,status)
SELECT owner.tenant_id,owner.id,sqlc.arg(agent_ref),sqlc.arg(model),'running' FROM owner RETURNING id;

-- name: AIActiveBranch :one
SELECT EXISTS (
    SELECT 1 FROM ai_agent_branches b JOIN ai_runs r ON r.tenant_id=b.tenant_id AND r.id=b.run_id
    WHERE b.tenant_id=$1 AND b.id=$2 AND b.status='running' AND r.status='running'
      AND NOT EXISTS (SELECT 1 FROM ai_conversations c WHERE c.tenant_id=r.tenant_id
          AND c.account_id=r.account_id AND c.session_id=r.session_id AND c.deleted_at IS NOT NULL)
)::boolean;

-- name: AIBeginBranchWrite :execrows
-- Serialize the first handoff to Gateway against an owner stopping the branch.
UPDATE ai_agent_branches SET write_started=true
WHERE tenant_id=$1 AND id=$2 AND status='running';

-- name: AIReleaseBranchWrite :exec
UPDATE ai_agent_branches SET write_started=false
WHERE tenant_id=$1 AND id=$2 AND status='running';

-- name: AIFinishBranch :one
-- Keep the recorded usage if cancellation won the race. A late model result
-- must not replace the cancelled state, timestamp or discarded report.
UPDATE ai_agent_branches SET
    status=CASE WHEN status='cancelled' THEN status ELSE sqlc.arg(status)::text END,
    summary=CASE WHEN status='cancelled' THEN '' ELSE sqlc.arg(summary)::text END,
    error_code=CASE WHEN status='cancelled' THEN '' ELSE sqlc.arg(error_code)::text END,
    limitations=CASE WHEN status='cancelled' THEN '[]'::jsonb ELSE sqlc.arg(limitations)::jsonb END,
    prompt_tokens=sqlc.arg(prompt_tokens),completion_tokens=sqlc.arg(completion_tokens),
    tool_calls=sqlc.arg(tool_calls),invocation_ids=sqlc.arg(invocation_ids),
    finished_at=COALESCE(finished_at,clock_timestamp())
WHERE tenant_id=sqlc.arg(tenant_id) AND id=sqlc.arg(id) AND status IN ('running','cancelled')
RETURNING status;

-- name: AICancelTeam :exec
UPDATE ai_agent_branches SET status='cancelled',finished_at=clock_timestamp()
WHERE tenant_id=$1 AND run_id=$2 AND status='running';

-- name: AIStopBranch :execrows
UPDATE ai_agent_branches b SET status='cancelled',finished_at=clock_timestamp()
FROM ai_runs r WHERE b.tenant_id=sqlc.arg(tenant_id) AND b.id=sqlc.arg(id) AND b.run_id=sqlc.arg(run_id)
  AND b.status='running' AND NOT b.write_started AND r.id=b.run_id AND r.tenant_id=b.tenant_id
  AND EXISTS (SELECT 1 FROM ai_team_scopes o WHERE o.tenant_id=r.tenant_id AND o.run_id=r.id
      AND o.subject_id=sqlc.arg(subject_id) AND o.organization_id=sqlc.arg(organization_id) AND o.portal=sqlc.arg(portal))
  AND r.account_id=sqlc.arg(account_id) AND r.department_id=sqlc.arg(department_id)
  AND r.identity_binding_id IS NOT DISTINCT FROM NULLIF(sqlc.arg(binding_id)::text,'')::uuid
  AND NOT EXISTS (SELECT 1 FROM ai_conversations c WHERE c.tenant_id=r.tenant_id
      AND c.account_id=r.account_id AND c.session_id=r.session_id AND c.deleted_at IS NOT NULL);

-- name: AIListBranches :many
SELECT b.id,b.run_id,b.agent_ref,b.model,b.status,b.summary,b.error_code,b.prompt_tokens,b.completion_tokens,
    b.tool_calls,b.created_at,b.write_started,b.invocation_ids,b.limitations,
    GREATEST(0,EXTRACT(epoch FROM COALESCE(b.finished_at,clock_timestamp())-b.created_at)*1000)::bigint AS duration_ms,
    COALESCE(a.error_code,'')::text AS approval_error,
    EXISTS (SELECT 1 FROM ai_task_turns turn
        LEFT JOIN ai_task_turns child ON child.tenant_id=turn.tenant_id AND child.parent_run_id=turn.run_id
        LEFT JOIN ai_runs next ON next.tenant_id=child.tenant_id AND next.id=child.run_id
        WHERE turn.tenant_id=b.tenant_id AND turn.run_id=b.run_id
          AND (turn.status IN ('blocked','cancelled','expired','needs_review')
            OR (turn.status='resumed' AND (next.context->>'collaboration' IS DISTINCT FROM 'workflow'
                OR next.status IN ('failed','cancelled')))))::boolean AS stopped,
    COALESCE(a.status,'')::text AS approval_status, COALESCE(a.invocation_id,'')::text AS approved_call
FROM ai_agent_branches b JOIN ai_runs r ON r.tenant_id=b.tenant_id AND r.id=b.run_id
LEFT JOIN ai_task_approvals a ON a.tenant_id=b.tenant_id AND a.run_id=b.run_id
    AND b.status='awaiting_approval' AND b.invocation_ids ? a.invocation_id
WHERE b.tenant_id=sqlc.arg(tenant_id) AND (b.run_id=sqlc.arg(run_id) OR
    (sqlc.arg(workflow)::boolean AND b.run_id IN (
        SELECT peer.run_id FROM ai_task_owners base JOIN ai_task_owners peer
          ON peer.tenant_id=base.tenant_id AND peer.root_run_id=base.root_run_id
        WHERE base.tenant_id=sqlc.arg(tenant_id) AND base.run_id=sqlc.arg(run_id)
          AND peer.session_id=base.session_id AND peer.account_id=base.account_id)))
  AND EXISTS (SELECT 1 FROM ai_team_scopes o WHERE o.tenant_id=r.tenant_id AND o.run_id=r.id
      AND o.subject_id=sqlc.arg(subject_id) AND o.organization_id=sqlc.arg(organization_id) AND o.portal=sqlc.arg(portal))
  AND r.account_id=sqlc.arg(account_id) AND r.department_id=sqlc.arg(department_id)
  AND r.identity_binding_id IS NOT DISTINCT FROM NULLIF(sqlc.arg(binding_id)::text,'')::uuid
  AND NOT EXISTS (SELECT 1 FROM ai_conversations c WHERE c.tenant_id=r.tenant_id
      AND c.account_id=r.account_id AND c.session_id=r.session_id AND c.deleted_at IS NOT NULL)
ORDER BY b.id;

-- name: AITeamUsage :many
-- Include requests whose response reached the provider meter but was later
-- discarded by a budget check or cancellation. References are server-derived
-- from the visible run and its authorized branches.
SELECT u.run_ref,COALESCE(sum(u.input_tokens),0)::bigint AS prompt_tokens,
       COALESCE(sum(u.output_tokens),0)::bigint AS completion_tokens
FROM ai_model_usage u
WHERE u.tenant_id=sqlc.arg(tenant_id) AND u.account_id=sqlc.arg(account_id)
  AND u.department_id=sqlc.arg(department_id) AND u.identity_binding_id=sqlc.arg(binding_id)
  AND u.organization_id=sqlc.arg(organization_id) AND u.portal=sqlc.arg(portal)
  AND u.run_ref=ANY(sqlc.arg(refs)::text[])
GROUP BY u.run_ref;
