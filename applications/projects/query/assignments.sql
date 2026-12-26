-- name: ProjectTaskCreate :one
INSERT INTO project_tasks(tenant_id,project_id,plan_id,title,description,priority,assignee_id,due_date,created_by,assignment_revision)
SELECT sqlc.arg(tenant_id),sqlc.arg(project_id),sqlc.arg(plan_id),sqlc.arg(title),sqlc.arg(description),
       sqlc.arg(priority),sqlc.arg(assignee_id),sqlc.arg(due_date),sqlc.arg(created_by),CASE WHEN sqlc.arg(assignee_id)::bigint IS NULL THEN 0 ELSE 1 END
WHERE EXISTS (
  SELECT 1 FROM project_members m JOIN projects p ON p.tenant_id=m.tenant_id AND p.id=m.project_id
  WHERE m.tenant_id=sqlc.arg(tenant_id) AND m.project_id=sqlc.arg(project_id)
    AND m.account_id=sqlc.arg(created_by) AND p.status<>'archived')
 AND (sqlc.arg(plan_id)::bigint IS NULL OR EXISTS (
  SELECT 1 FROM project_plans pl WHERE pl.tenant_id=sqlc.arg(tenant_id) AND pl.id=sqlc.arg(plan_id) AND pl.project_id=sqlc.arg(project_id)))
 AND (sqlc.arg(assignee_id)::bigint IS NULL OR EXISTS (
  SELECT 1 FROM project_members a WHERE a.tenant_id=sqlc.arg(tenant_id) AND a.project_id=sqlc.arg(project_id) AND a.account_id=sqlc.arg(assignee_id)))
RETURNING id,assignment_revision;

-- name: ProjectTaskUpdate :one
UPDATE project_tasks t SET assignment_revision=t.assignment_revision+CASE WHEN t.assignee_id IS DISTINCT FROM sqlc.arg(assignee_id) THEN 1 ELSE 0 END,
 plan_id=sqlc.arg(plan_id), title=sqlc.arg(title), description=sqlc.arg(description),
 priority=sqlc.arg(priority), assignee_id=sqlc.arg(assignee_id), due_date=sqlc.arg(due_date), updated_at=now()
WHERE t.tenant_id=sqlc.arg(tenant_id) AND t.id=sqlc.arg(id)
 AND EXISTS (SELECT 1 FROM project_members m JOIN projects p ON p.tenant_id=m.tenant_id AND p.id=m.project_id
   WHERE m.tenant_id=t.tenant_id AND m.project_id=t.project_id
     AND m.account_id=sqlc.arg(actor_id) AND p.status<>'archived')
 AND (sqlc.arg(plan_id)::bigint IS NULL OR EXISTS (
  SELECT 1 FROM project_plans pl WHERE pl.tenant_id=t.tenant_id AND pl.id=sqlc.arg(plan_id) AND pl.project_id=t.project_id))
 AND (sqlc.arg(assignee_id)::bigint IS NULL OR EXISTS (
  SELECT 1 FROM project_members a WHERE a.tenant_id=t.tenant_id AND a.project_id=t.project_id AND a.account_id=sqlc.arg(assignee_id)))
RETURNING t.assignment_revision;

-- name: ProjectTaskAssign :one
UPDATE project_tasks t SET assignment_revision=t.assignment_revision+1,
 assignee_id=sqlc.arg(assignee_id), updated_at=now()
WHERE t.tenant_id=sqlc.arg(tenant_id) AND t.id=sqlc.arg(id)
 AND t.assignee_id IS DISTINCT FROM sqlc.arg(assignee_id)
 AND EXISTS (SELECT 1 FROM project_members m JOIN projects p ON p.tenant_id=m.tenant_id AND p.id=m.project_id
   WHERE m.tenant_id=t.tenant_id AND m.project_id=t.project_id
     AND m.account_id=sqlc.arg(actor_id) AND p.status<>'archived')
 AND EXISTS (SELECT 1 FROM project_members a
   WHERE a.tenant_id=t.tenant_id AND a.project_id=t.project_id AND a.account_id=sqlc.arg(assignee_id))
RETURNING t.assignment_revision;

-- name: ProjectBriefLockTask :one
SELECT t.assignment_revision FROM project_tasks t
JOIN project_members m ON m.tenant_id=t.tenant_id AND m.project_id=t.project_id
WHERE t.tenant_id=sqlc.arg(tenant_id) AND t.id=sqlc.arg(task_id) AND m.account_id=sqlc.arg(account_id)
FOR UPDATE OF t FOR SHARE OF m;

-- The invocation is injected by the Gateway. Neither caller-supplied runId
-- nor an assignee match can prove which assignment produced this run.
-- name: ProjectBriefSource :one
SELECT r.id,r.origin,r.trigger_policy,
       COALESCE(e.aggregate_id,'')::text AS task_ref,
       COALESCE(e.payload->>'assignmentRevision','')::text AS assignment_ref
FROM cap_invocations i
JOIN ai_runs r ON r.tenant_id=i.tenant_id AND r.account_id=i.account_id
 AND i.causation_id='run:'||r.id::text AND i.correlation_id=r.correlation_id
 AND i.identity_binding_id IS NOT DISTINCT FROM r.identity_binding_id
LEFT JOIN ai_trigger_executions x ON x.tenant_id=r.tenant_id AND x.policy_id=r.trigger_policy AND x.event_id=r.event_id AND x.run_id=r.id
LEFT JOIN cap_events e ON e.tenant_id=x.tenant_id AND e.event_id=x.event_id
 AND e.account_id=r.account_id AND e.identity_binding_id IS NOT DISTINCT FROM r.identity_binding_id
 AND e.event_type='project.task.assigned' AND e.aggregate_type='project_task'
WHERE i.tenant_id=sqlc.arg(tenant_id) AND i.account_id=sqlc.arg(account_id)
 AND i.identity_binding_id IS NOT DISTINCT FROM NULLIF(sqlc.arg(binding)::text,'')::uuid
 AND i.invocation_id=sqlc.arg(invocation_id) AND i.origin='agent' AND i.capability='project.task.brief.record';

-- name: ProjectTaskBriefUpsert :one
INSERT INTO project_task_briefs(tenant_id,task_id,run_id,summary,model,assignment_revision)
SELECT t.tenant_id,t.id,sqlc.arg(run_id),sqlc.arg(summary),sqlc.arg(model),t.assignment_revision
FROM project_tasks t JOIN project_members m ON m.tenant_id=t.tenant_id AND m.project_id=t.project_id
WHERE t.tenant_id=sqlc.arg(tenant_id) AND t.id=sqlc.arg(task_id)
 AND m.account_id=sqlc.arg(account_id) AND t.assignment_revision=sqlc.arg(assignment_revision)
ON CONFLICT (tenant_id,task_id) DO UPDATE SET run_id=EXCLUDED.run_id,summary=EXCLUDED.summary,model=EXCLUDED.model,
 assignment_revision=EXCLUDED.assignment_revision,created_at=now()
RETURNING id;
