-- name: AICreateRun :one
-- Lock the conversation through run creation, so deletion can neither miss
-- a concurrently inserted run nor allow a deleted session to be reopened.
WITH conversation AS (
    INSERT INTO ai_conversations (tenant_id, account_id, session_id, title)
    SELECT sqlc.arg(tenant_id)::text, sqlc.arg(account_id)::bigint, sqlc.arg(session_id)::text, left(sqlc.arg(conversation_title)::text, 200)
    WHERE sqlc.arg(session_id)::text <> ''
    ON CONFLICT (tenant_id, account_id, session_id)
    DO UPDATE SET title = ai_conversations.title WHERE ai_conversations.deleted_at IS NULL
    RETURNING id
), created AS (
INSERT INTO ai_runs (tenant_id, account_id, department_id, session_id, agent, model, instruction_version, question, trace_id, context, origin, correlation_id, causation_id, trigger_depth, trigger_policy, event_id, identity_binding_id)
SELECT sqlc.arg(tenant_id), sqlc.arg(account_id), sqlc.arg(department_id), sqlc.arg(session_id), sqlc.arg(agent), sqlc.arg(model), sqlc.arg(instruction_version), sqlc.arg(question), sqlc.arg(trace_id), sqlc.arg(context), sqlc.arg(origin), sqlc.arg(correlation_id), sqlc.arg(causation_id), sqlc.arg(trigger_depth), sqlc.arg(trigger_policy), sqlc.arg(event_id), NULLIF(sqlc.arg(identity_binding_id)::text, '')::uuid
WHERE sqlc.arg(session_id)::text = '' OR EXISTS (SELECT 1 FROM conversation)
RETURNING id, tenant_id, origin, created_at
), tracked AS (
    INSERT INTO ai_task_turns(tenant_id,run_id,root_run_id,parent_run_id,subject_id,organization_id,portal)
    SELECT tenant_id,id,COALESCE(NULLIF(sqlc.arg(root_run_id)::bigint,0),id),
           NULLIF(sqlc.arg(parent_run_id)::bigint,0),sqlc.arg(subject_id)::text,
           sqlc.arg(organization_id)::bigint,sqlc.arg(portal)::text
    FROM created WHERE origin='human-ui' AND sqlc.arg(subject_id)::text <> ''
)
SELECT id,created_at FROM created;

-- name: AIFinishRun :execrows
WITH tracked AS (
    UPDATE ai_task_turns t
    SET status = CASE
           WHEN sqlc.arg(stalled)::boolean AND t.parent_run_id IS NOT NULL THEN 'needs_review'
           WHEN sqlc.arg(status)::text IN ('failed','cancelled') THEN 'blocked'
           WHEN EXISTS (SELECT 1 FROM ai_task_waits w WHERE w.tenant_id=t.tenant_id AND w.run_id=t.run_id)
             OR EXISTS (SELECT 1 FROM ai_task_approvals a WHERE a.tenant_id=t.tenant_id AND a.run_id=t.run_id)
             OR EXISTS (SELECT 1 FROM ai_task_workflows f WHERE f.tenant_id=t.tenant_id AND f.run_id=t.run_id
                  AND f.status IN ('running','awaiting_approval'))
             THEN 'waiting'
           ELSE 'settled' END,
        error_code=CASE WHEN sqlc.arg(stalled)::boolean THEN sqlc.arg(error_code)::text ELSE t.error_code END,
        revision=revision+1
    WHERE t.tenant_id=$1 AND t.run_id=$2 AND t.status='running'
)
UPDATE ai_runs
SET status = sqlc.arg(status), answer = sqlc.arg(answer), error_code = sqlc.arg(error_code),
    tool_calls = sqlc.arg(tool_calls), prompt_tokens = sqlc.arg(prompt_tokens),
    completion_tokens = sqlc.arg(completion_tokens), duration_ms = sqlc.arg(duration_ms),
    finished_at = now()
WHERE ai_runs.tenant_id = $1 AND ai_runs.id = $2 AND ai_runs.status IN ('running', 'awaiting_approval');

-- A status transition creates the terminal event in a database trigger. Record
-- its public issue in the same transaction, before any reader can see the run.
-- name: AISetRunFailureIssue :execrows
UPDATE ai_run_events AS terminal SET payload = jsonb_set(terminal.payload, '{issue}', sqlc.arg(issue)::jsonb)
WHERE terminal.tenant_id = sqlc.arg(tenant_id) AND terminal.run_id = sqlc.arg(run_id) AND terminal.sequence = (
    SELECT e.sequence FROM ai_run_events e WHERE e.tenant_id = terminal.tenant_id AND e.run_id = terminal.run_id AND e.event_type = 'RUN_ERROR'
    ORDER BY e.sequence DESC LIMIT 1
);

-- name: AISetRunStatus :exec
UPDATE ai_runs SET status = sqlc.arg(status) WHERE tenant_id = $1 AND id = $2 AND status IN ('running', 'awaiting_approval');

-- name: AIGetRun :one
SELECT id, account_id, department_id, session_id, agent, model, instruction_version, question,
       answer, status, error_code, tool_calls, prompt_tokens, completion_tokens, duration_ms,
       COALESCE((SELECT e.payload -> 'issue' FROM ai_run_events e
                 WHERE ai_runs.status IN ('failed', 'cancelled') AND e.tenant_id = ai_runs.tenant_id
                 AND e.run_id = ai_runs.id AND e.event_type = 'RUN_ERROR'
                 ORDER BY e.sequence DESC LIMIT 1), 'null'::jsonb)::jsonb AS issue,
       trace_id, context, origin, correlation_id, causation_id, trigger_depth, trigger_policy, event_id,
       created_at, finished_at, COALESCE(identity_binding_id::text, '')::text AS identity_binding_id
FROM ai_runs
WHERE ai_runs.tenant_id = $1 AND ai_runs.account_id = $2 AND ai_runs.id = $3
  AND NOT EXISTS (SELECT 1 FROM ai_conversations c WHERE c.tenant_id = ai_runs.tenant_id
    AND c.account_id = ai_runs.account_id AND c.session_id = ai_runs.session_id AND c.deleted_at IS NOT NULL);

-- name: AILockApprovalParent :one
SELECT id FROM ai_runs WHERE tenant_id = $1 AND account_id = $2 AND id = $3
FOR UPDATE;

-- name: AIFindApprovalContinuation :one
SELECT id FROM ai_runs
WHERE tenant_id = $1 AND account_id = $2 AND session_id = $3 AND causation_id = $4
ORDER BY id LIMIT 1;

-- name: AIListRuns :many
SELECT id, account_id, department_id, session_id, agent, model, instruction_version, question,
       answer, status, error_code, tool_calls, prompt_tokens, completion_tokens, duration_ms,
       COALESCE((SELECT e.payload -> 'issue' FROM ai_run_events e
                 WHERE ai_runs.status IN ('failed', 'cancelled') AND e.tenant_id = ai_runs.tenant_id
                 AND e.run_id = ai_runs.id AND e.event_type = 'RUN_ERROR'
                 ORDER BY e.sequence DESC LIMIT 1), 'null'::jsonb)::jsonb AS issue,
       trace_id, context, origin, correlation_id, causation_id, trigger_depth, trigger_policy, event_id,
       created_at, finished_at
FROM ai_runs
WHERE ai_runs.tenant_id = $1 AND ai_runs.account_id = $2
  AND NOT EXISTS (SELECT 1 FROM ai_conversations c WHERE c.tenant_id = ai_runs.tenant_id
    AND c.account_id = ai_runs.account_id AND c.session_id = ai_runs.session_id AND c.deleted_at IS NOT NULL)
ORDER BY id DESC
LIMIT sqlc.arg(max_rows)::int;

-- name: AIEvaluation :one
SELECT count(*)::bigint AS total,
       count(*) FILTER (WHERE status = 'completed')::bigint AS completed,
       count(*) FILTER (WHERE status = 'failed')::bigint AS failed,
       COALESCE(sum(prompt_tokens), 0)::bigint AS prompt_tokens,
       COALESCE(sum(completion_tokens), 0)::bigint AS completion_tokens,
       COALESCE(avg(duration_ms), 0)::bigint AS average_duration_ms
FROM ai_runs
WHERE tenant_id = $1;

-- One row per conversation: the workbench groups tasks by the session they
-- belong to, so a task list can be reopened and continued. A renamed title wins
-- over the derived first question; an archived session stays in the result so
-- the owner can still find and restore it.
-- name: AIListConversations :many
-- A handoff question may also be the stored conversation title. With mixed
-- bindings, list only visible turns and derive the title from those turns.
-- Whole-session operations require access to every handoff in the session.
WITH hidden AS (
    SELECT o.run_id,o.session_id FROM ai_workbench_scopes o
    WHERE o.tenant_id=sqlc.arg(tenant_id)::text AND o.account_id=sqlc.arg(account_id)::bigint
      AND (sqlc.arg(session_id)::text='' OR o.session_id=sqlc.arg(session_id))
      AND (o.department_id<>sqlc.arg(department_id)::bigint
        OR o.identity_binding_id IS DISTINCT FROM NULLIF(sqlc.arg(binding_id)::text,'')::uuid
        OR o.subject_id<>sqlc.arg(subject_id)::text OR o.organization_id<>sqlc.arg(organization_id)::bigint
        OR o.portal<>sqlc.arg(portal)::text)
)
SELECT r.session_id,
       COALESCE(CASE WHEN NOT EXISTS (SELECT 1 FROM hidden h WHERE h.session_id=r.session_id)
                     THEN NULLIF(c.title, '') END, (array_agg(r.question ORDER BY r.id))[1])::text AS title,
       max(r.created_at)::timestamptz AS updated_at,
       count(*)::int AS message_count,
       min(r.created_at) FILTER (WHERE r.origin = 'automation' AND r.causation_id NOT LIKE 'job:%')::timestamptz AS automation_at,
       (c.archived_at IS NOT NULL)::boolean AS archived
FROM ai_runs r
LEFT JOIN ai_conversations c
       ON c.tenant_id = r.tenant_id
      AND c.account_id = r.account_id
      AND c.session_id = r.session_id
WHERE r.tenant_id=sqlc.arg(tenant_id) AND r.account_id=sqlc.arg(account_id) AND r.session_id<>'' AND c.deleted_at IS NULL
  AND NOT EXISTS (SELECT 1 FROM hidden h WHERE h.run_id=r.id)
  AND (sqlc.arg(session_id)::text='' OR (r.session_id=sqlc.arg(session_id)::text
      AND NOT EXISTS (SELECT 1 FROM hidden h WHERE h.session_id=r.session_id)))
GROUP BY r.session_id, c.title, c.archived_at
ORDER BY max(r.created_at) DESC
LIMIT sqlc.arg(max_rows)::int;

-- name: AIRenameConversation :exec
INSERT INTO ai_conversations (tenant_id, account_id, session_id, title)
VALUES ($1, $2, $3, sqlc.arg(title))
ON CONFLICT (tenant_id, account_id, session_id)
DO UPDATE SET title = EXCLUDED.title, updated_at = now() WHERE ai_conversations.deleted_at IS NULL;

-- name: AISetConversationArchived :exec
INSERT INTO ai_conversations (tenant_id, account_id, session_id, archived_at)
VALUES ($1, $2, $3, CASE WHEN sqlc.arg(archived)::boolean THEN now() ELSE NULL END)
ON CONFLICT (tenant_id, account_id, session_id)
DO UPDATE SET archived_at = EXCLUDED.archived_at, updated_at = now() WHERE ai_conversations.deleted_at IS NULL;

-- name: AILockConversationForDeletion :one
SELECT id FROM ai_conversations
WHERE tenant_id = $1 AND account_id = $2 AND session_id = $3 AND archived_at IS NOT NULL AND deleted_at IS NULL
FOR UPDATE;

-- name: AIDeleteConversation :execrows
UPDATE ai_conversations c SET deleted_at = now(), updated_at = now()
WHERE c.tenant_id = $1 AND c.account_id = $2 AND c.id = $3
  AND c.archived_at IS NOT NULL AND c.deleted_at IS NULL
  AND NOT EXISTS (
    SELECT 1 FROM ai_jobs j JOIN ai_runs r ON r.tenant_id=j.tenant_id AND r.id=j.run_id
    WHERE j.tenant_id=c.tenant_id AND j.account_id=c.account_id AND r.session_id=c.session_id
      AND j.status IN ('queued','running')
  )
  AND NOT EXISTS (
    SELECT 1 FROM ai_runs r
    WHERE r.tenant_id = c.tenant_id AND r.account_id = c.account_id AND r.session_id = c.session_id
      AND (r.status = 'running' OR EXISTS (
          SELECT 1 FROM ai_task_turns t WHERE t.tenant_id=r.tenant_id AND t.run_id=r.id
          AND t.status='waiting' AND EXISTS (
              SELECT 1 FROM ai_task_waits w WHERE w.tenant_id=t.tenant_id AND w.run_id=t.run_id
                AND w.status='waiting' AND w.expires_at > now()
          )
      ) OR (r.status = 'awaiting_approval' AND EXISTS (
        SELECT 1 FROM cap_invocations i
        WHERE i.tenant_id = r.tenant_id AND i.account_id = r.account_id
          AND i.correlation_id = COALESCE(NULLIF(r.correlation_id, ''), r.trace_id)
          AND (i.status = 'executing' OR (i.status = 'awaiting_approval' AND EXISTS (
            SELECT 1 FROM cap_approvals a
            WHERE a.tenant_id = i.tenant_id AND a.id = i.approval_id
              AND (a.status = 'approved' OR (a.status = 'pending' AND a.expires_at > now()))
          )))
      )))
  );

-- name: AIListSessionRuns :many
SELECT id, account_id, department_id, session_id, agent, model, instruction_version, question,
       answer, status, error_code, tool_calls, prompt_tokens, completion_tokens, duration_ms,
       COALESCE((SELECT e.payload -> 'issue' FROM ai_run_events e
                 WHERE ai_runs.status IN ('failed', 'cancelled') AND e.tenant_id = ai_runs.tenant_id
                 AND e.run_id = ai_runs.id AND e.event_type = 'RUN_ERROR'
                 ORDER BY e.sequence DESC LIMIT 1), 'null'::jsonb)::jsonb AS issue,
       trace_id, context, origin, correlation_id, causation_id, trigger_depth, trigger_policy, event_id,
       created_at, finished_at, COALESCE(identity_binding_id::text, '')::text AS identity_binding_id,
       EXISTS (SELECT 1 FROM orch_checkpoints c WHERE c.tenant_id = ai_runs.tenant_id
               AND c.run_id = ai_runs.id AND c.checkpoint_key = 'workbench:attachment')::boolean AS has_attachment
FROM ai_runs
WHERE ai_runs.tenant_id = $1 AND ai_runs.account_id = $2 AND ai_runs.session_id = $3
  AND NOT EXISTS (SELECT 1 FROM ai_conversations c WHERE c.tenant_id = ai_runs.tenant_id
    AND c.account_id = ai_runs.account_id AND c.session_id = ai_runs.session_id AND c.deleted_at IS NOT NULL)
  AND (sqlc.arg(through_id)::bigint = 0 OR ai_runs.id <= sqlc.arg(through_id)::bigint)
ORDER BY ai_runs.id DESC
LIMIT sqlc.arg(max_rows)::int;

-- name: AIGetRunAttachment :one
SELECT c.payload
FROM orch_checkpoints c
JOIN ai_runs r ON r.tenant_id = c.tenant_id AND r.id = c.run_id
WHERE r.tenant_id = sqlc.arg(tenant_id) AND r.account_id = sqlc.arg(account_id)
  AND r.department_id = sqlc.arg(department_id)
  AND r.identity_binding_id IS NOT DISTINCT FROM NULLIF(sqlc.arg(identity_binding_id)::text, '')::uuid
  AND r.id = sqlc.arg(run_id) AND c.checkpoint_key = 'workbench:attachment'
  AND NOT EXISTS (SELECT 1 FROM ai_conversations conversation WHERE conversation.tenant_id = r.tenant_id
    AND conversation.account_id = r.account_id AND conversation.session_id = r.session_id AND conversation.deleted_at IS NOT NULL);

-- name: AIWaitForPageTool :execrows
INSERT INTO orch_checkpoints(tenant_id, run_id, checkpoint_key, payload, lease_token, lease_until)
SELECT r.tenant_id, r.id, 'embedded:manifest', sqlc.arg(payload)::text, sqlc.arg(token)::text, now() + interval '15 minutes'
FROM ai_runs r WHERE r.tenant_id = $1 AND r.account_id = $2 AND r.department_id = $3
AND r.id = $4 AND r.agent = sqlc.arg(agent) AND r.instruction_version = sqlc.arg(instruction_version) AND r.status = 'running'
ON CONFLICT (tenant_id, run_id, checkpoint_key) DO UPDATE
SET payload = EXCLUDED.payload, lease_token = EXCLUDED.lease_token, lease_until = EXCLUDED.lease_until, updated_at = now();

-- name: AIClaimPageTool :one
UPDATE orch_checkpoints c SET lease_token = 'claimed', lease_until = now() + interval '2 minutes'
FROM ai_runs r WHERE c.tenant_id = $1 AND c.run_id = $4 AND c.checkpoint_key = 'embedded:manifest'
AND c.lease_token = sqlc.arg(token)::text AND c.lease_token <> 'claimed' AND c.lease_until > now()
AND r.tenant_id = c.tenant_id AND r.id = c.run_id AND r.account_id = $2 AND r.department_id = $3
AND r.agent = sqlc.arg(agent) AND r.instruction_version = sqlc.arg(instruction_version) AND r.status = 'running'
RETURNING c.payload;

-- name: AIExpirePageTools :exec
UPDATE ai_runs r SET status = 'failed', error_code = 'timeout', finished_at = now()
FROM orch_checkpoints c WHERE r.tenant_id = $1 AND r.account_id = $2
AND c.tenant_id = r.tenant_id AND c.run_id = r.id AND c.checkpoint_key = 'embedded:manifest'
AND c.lease_until < now() AND c.lease_token <> '' AND r.status = 'running';
