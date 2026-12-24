-- name: AICreateRun :one
-- Lock the conversation through run creation, so deletion can neither miss
-- a concurrently inserted run nor allow a deleted session to be reopened.
WITH conversation AS (
    INSERT INTO ai_conversations (tenant_id, account_id, session_id, title)
    SELECT $1::text, $2::bigint, $4::text, left(sqlc.arg(conversation_title)::text, 200)
    WHERE $4::text <> ''
    ON CONFLICT (tenant_id, account_id, session_id)
    DO UPDATE SET title = ai_conversations.title WHERE ai_conversations.deleted_at IS NULL
    RETURNING id
)
INSERT INTO ai_runs (tenant_id, account_id, department_id, session_id, agent, model, instruction_version, question, trace_id, context, origin, correlation_id, causation_id, trigger_depth, trigger_policy, event_id, identity_binding_id)
SELECT $1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16, NULLIF(sqlc.arg(identity_binding_id)::text, '')::uuid
WHERE $4::text = '' OR EXISTS (SELECT 1 FROM conversation)
RETURNING id, created_at;

-- name: AIFinishRun :execrows
UPDATE ai_runs
SET status = sqlc.arg(status), answer = sqlc.arg(answer), error_code = sqlc.arg(error_code),
    tool_calls = sqlc.arg(tool_calls), prompt_tokens = sqlc.arg(prompt_tokens),
    completion_tokens = sqlc.arg(completion_tokens), duration_ms = sqlc.arg(duration_ms),
    finished_at = now()
WHERE tenant_id = $1 AND id = $2 AND status IN ('running', 'awaiting_approval');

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
SELECT r.session_id,
       COALESCE(NULLIF(c.title, ''), (array_agg(r.question ORDER BY r.id))[1])::text AS title,
       max(r.created_at)::timestamptz AS updated_at,
       count(*)::int AS message_count,
       min(r.created_at) FILTER (WHERE r.origin = 'automation')::timestamptz AS automation_at,
       (c.archived_at IS NOT NULL)::boolean AS archived
FROM ai_runs r
LEFT JOIN ai_conversations c
       ON c.tenant_id = r.tenant_id
      AND c.account_id = r.account_id
      AND c.session_id = r.session_id
WHERE r.tenant_id = $1 AND r.account_id = $2 AND r.session_id <> '' AND c.deleted_at IS NULL
GROUP BY r.session_id, c.title, c.archived_at
ORDER BY max(r.created_at) DESC
LIMIT sqlc.arg(max_rows)::int;

-- One conversation of the caller, used to confirm ownership before a rename or
-- an archive and to return the refreshed list entry.
-- name: AIGetConversation :one
SELECT r.session_id,
       COALESCE(NULLIF(c.title, ''), (array_agg(r.question ORDER BY r.id))[1])::text AS title,
       max(r.created_at)::timestamptz AS updated_at,
       count(*)::int AS message_count,
       min(r.created_at) FILTER (WHERE r.origin = 'automation')::timestamptz AS automation_at,
       (c.archived_at IS NOT NULL)::boolean AS archived
FROM ai_runs r
LEFT JOIN ai_conversations c
       ON c.tenant_id = r.tenant_id
      AND c.account_id = r.account_id
      AND c.session_id = r.session_id
WHERE r.tenant_id = $1 AND r.account_id = $2 AND r.session_id = $3 AND c.deleted_at IS NULL
GROUP BY r.session_id, c.title, c.archived_at;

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
    SELECT 1 FROM ai_runs r
    WHERE r.tenant_id = c.tenant_id AND r.account_id = c.account_id AND r.session_id = c.session_id
      AND (r.status = 'running' OR (r.status = 'awaiting_approval' AND EXISTS (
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
