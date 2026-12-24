-- name: AgentTriggerScenes :many
SELECT DISTINCT policy_id, event_type FROM ai_trigger_policies
WHERE enabled AND (tenant_id = $1 OR tenant_id = '*')
ORDER BY policy_id, event_type;

-- name: AgentTaskScenes :many
SELECT id, name FROM automation_tasks
WHERE tenant_id=$1 AND owner_id=$2 AND department_id=sqlc.arg(department_id)
AND identity_binding_id IS NOT DISTINCT FROM NULLIF(sqlc.arg(binding_id)::text, '')::uuid
AND service_execution IS NULL AND enabled
ORDER BY id;
