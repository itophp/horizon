-- The project scope is passed only by the internal data capability after its
-- registered parent has authorized project.get through the Gateway.
-- name: MemoryCreateProject :one
INSERT INTO memory_items (tenant_id, partition, memory_type, scope_type, scope_id, owner_id, title, summary, sensitivity, verification_status, valid_from, valid_to)
SELECT sqlc.arg(tenant_id), sqlc.arg(partition), sqlc.arg(memory_type), 'project', sqlc.arg(scope_id), sqlc.arg(owner_id), sqlc.arg(title), sqlc.arg(summary), 'internal',sqlc.arg(verification_status), COALESCE(sqlc.narg(valid_from)::timestamptz, now()), sqlc.narg(valid_to)::timestamptz
WHERE EXISTS (SELECT 1 FROM project_members p WHERE p.tenant_id=sqlc.arg(tenant_id) AND p.project_id::text=sqlc.arg(scope_id) AND p.account_id=sqlc.arg(owner_id))
RETURNING id, version;

-- name: MemoryLockProjectMembership :one
SELECT p.project_id FROM project_members p
WHERE p.tenant_id=sqlc.arg(tenant_id) AND p.project_id::text=sqlc.arg(scope_id)::text AND p.account_id=sqlc.arg(account_id)
FOR SHARE OF p;

-- name: MemoryListProject :many
SELECT m.id, m.partition, m.memory_type, m.title, m.summary, m.status, m.verification_status, m.version, m.sensitivity, m.valid_from, m.valid_to
FROM memory_items m WHERE m.tenant_id=sqlc.arg(tenant_id) AND m.scope_type='project' AND m.scope_id=sqlc.arg(scope_id)
 AND EXISTS (SELECT 1 FROM project_members p WHERE p.tenant_id=sqlc.arg(tenant_id) AND p.project_id::text=sqlc.arg(scope_id) AND p.account_id=sqlc.arg(account_id))
 AND m.status=sqlc.arg(status_filter) AND (m.status<>'active' OR (m.valid_from<=now() AND (m.valid_to IS NULL OR m.valid_to>now())))
 AND (sqlc.narg(created_from)::timestamptz IS NULL OR m.created_at>=sqlc.narg(created_from))
 AND (sqlc.narg(created_before)::timestamptz IS NULL OR m.created_at<sqlc.narg(created_before))
 AND (sqlc.arg(partition_filter)::text='' OR m.partition=sqlc.arg(partition_filter))
 AND (sqlc.arg(owner_filter)::bigint=0 OR m.owner_id=sqlc.arg(owner_filter))
 AND (sqlc.arg(before_id)::bigint=0 OR m.id<sqlc.arg(before_id))
 AND (NOT sqlc.arg(recall_only)::boolean OR (m.verification_status='confirmed' AND m.partition<>'activity' AND m.sensitivity='internal'))
ORDER BY m.id DESC LIMIT sqlc.arg(max_rows)::int;

-- name: MemoryGetProject :one
SELECT m.id, m.partition, m.memory_type, m.title, m.summary, m.status, m.verification_status, m.version, m.sensitivity, m.valid_from, m.valid_to
FROM memory_items m WHERE m.tenant_id=sqlc.arg(tenant_id) AND m.scope_type='project' AND m.scope_id=sqlc.arg(scope_id)
 AND m.id=sqlc.arg(id) AND m.status='active' AND m.valid_from<=now() AND (m.valid_to IS NULL OR m.valid_to>now())
 AND EXISTS (SELECT 1 FROM project_members p WHERE p.tenant_id=m.tenant_id AND p.project_id::text=m.scope_id AND p.account_id=sqlc.arg(account_id))
 AND (NOT sqlc.arg(recall_only)::boolean OR (m.verification_status='confirmed' AND m.partition<>'activity' AND m.sensitivity='internal'));

-- name: MemoryLockProject :one
SELECT m.id, m.title, m.summary, m.version, m.status FROM memory_items m
WHERE m.tenant_id=sqlc.arg(tenant_id) AND m.scope_type='project' AND m.scope_id=sqlc.arg(scope_id) AND m.id=sqlc.arg(id)
 AND m.status IN ('active','archived') AND EXISTS
 (SELECT 1 FROM project_members p WHERE p.tenant_id=m.tenant_id AND p.project_id::text=m.scope_id AND p.account_id=sqlc.arg(account_id)) FOR UPDATE OF m;

-- name: MemoryCorrectProject :execrows
UPDATE memory_items m SET verification_status=sqlc.arg(verification_status), title=sqlc.arg(title), summary=sqlc.arg(summary), version=m.version+1, updated_at=now()
WHERE m.tenant_id=sqlc.arg(tenant_id) AND m.scope_type='project' AND m.scope_id=sqlc.arg(scope_id) AND m.id=sqlc.arg(id)
 AND m.status='active' AND m.version=sqlc.arg(version) AND EXISTS
 (SELECT 1 FROM project_members p WHERE p.tenant_id=m.tenant_id AND p.project_id::text=m.scope_id AND p.account_id=sqlc.arg(account_id));

-- name: MemoryArchiveProject :execrows
UPDATE memory_items m SET status='archived', version=m.version+1, updated_at=now()
WHERE m.tenant_id=sqlc.arg(tenant_id) AND m.scope_type='project' AND m.scope_id=sqlc.arg(scope_id) AND m.id=sqlc.arg(id)
 AND m.status='active' AND m.version=sqlc.arg(version) AND EXISTS
 (SELECT 1 FROM project_members p WHERE p.tenant_id=m.tenant_id AND p.project_id::text=m.scope_id AND p.account_id=sqlc.arg(account_id));

-- name: MemoryDeleteProject :execrows
UPDATE memory_items m SET status='deleted', title='', summary='', version=m.version+1, updated_at=now()
WHERE m.tenant_id=sqlc.arg(tenant_id) AND m.scope_type='project' AND m.scope_id=sqlc.arg(scope_id) AND m.id=sqlc.arg(id)
 AND m.status IN ('active','archived') AND m.version=sqlc.arg(version) AND EXISTS
 (SELECT 1 FROM project_members p WHERE p.tenant_id=m.tenant_id AND p.project_id::text=m.scope_id AND p.account_id=sqlc.arg(account_id));

-- name: MemoryAttachProjectEvent :execrows
INSERT INTO memory_sources (tenant_id, memory_id, event_id)
SELECT m.tenant_id, m.id, e.event_id FROM memory_items m JOIN memory_events e ON e.tenant_id=m.tenant_id AND e.event_id=sqlc.arg(event_id)
WHERE m.tenant_id=sqlc.arg(tenant_id) AND m.id=sqlc.arg(memory_id) AND m.scope_type='project' AND m.scope_id=sqlc.arg(scope_id)
 AND ((e.resource_type='project' AND e.resource_id=m.scope_id) OR (e.source_type='domain_event' AND e.resource_type='project_task'
       AND e.event_type IN ('project.task.created','project.task.updated','project.task.status.changed','project.task.assigned')
       AND EXISTS (SELECT 1 FROM project_tasks t WHERE t.tenant_id=e.tenant_id
                   AND t.project_id::text=m.scope_id AND t.id::text=e.resource_id)))
 AND EXISTS
 (SELECT 1 FROM project_members p WHERE p.tenant_id=m.tenant_id AND p.project_id::text=m.scope_id AND p.account_id=sqlc.arg(account_id))
ON CONFLICT DO NOTHING;

-- name: MemoryListProjectSources :many
SELECT e.event_id, e.event_type, e.occurred_at, e.correlation_id
FROM memory_sources s JOIN memory_items m ON m.tenant_id=s.tenant_id AND m.id=s.memory_id
JOIN memory_events e ON e.tenant_id=s.tenant_id AND e.event_id=s.event_id
WHERE m.tenant_id=sqlc.arg(tenant_id) AND m.id=sqlc.arg(memory_id) AND m.scope_type='project' AND m.scope_id=sqlc.arg(scope_id)
 AND m.status='active' AND m.valid_from<=now() AND (m.valid_to IS NULL OR m.valid_to>now())
 AND ((e.resource_type='project' AND e.resource_id=m.scope_id) OR (e.source_type='domain_event' AND e.resource_type='project_task'
       AND e.event_type IN ('project.task.created','project.task.updated','project.task.status.changed','project.task.assigned')
       AND EXISTS (SELECT 1 FROM project_tasks t WHERE t.tenant_id=e.tenant_id
                   AND t.project_id::text=m.scope_id AND t.id::text=e.resource_id)))
 AND EXISTS
 (SELECT 1 FROM project_members p WHERE p.tenant_id=m.tenant_id AND p.project_id::text=m.scope_id AND p.account_id=sqlc.arg(account_id))
ORDER BY e.id DESC LIMIT 100;

-- List only explicit business event types. Task events must resolve to a task
-- in the same project; aggregate events can use IDs with a different meaning.
-- name: MemoryListProjectEvents :many
SELECT e.id, e.event_id, e.event_type, e.occurred_at, e.correlation_id, e.resource_type, e.resource_id
FROM memory_events e
WHERE e.tenant_id=sqlc.arg(tenant_id) AND e.source_type='domain_event'
 AND EXISTS (SELECT 1 FROM project_members p WHERE p.tenant_id=e.tenant_id
             AND p.project_id=sqlc.arg(project_id) AND p.account_id=sqlc.arg(account_id))
 AND ((e.resource_type='project' AND e.resource_id=sqlc.arg(project_id)::bigint::text
       AND e.event_type IN ('project.created','project.status.changed'))
      OR (e.source_type='domain_event' AND e.resource_type='project_task'
       AND e.event_type IN ('project.task.created','project.task.updated','project.task.status.changed','project.task.assigned')
       AND EXISTS (SELECT 1 FROM project_tasks t WHERE t.tenant_id=e.tenant_id
                   AND t.project_id::text=sqlc.arg(project_id)::bigint::text AND t.id::text=e.resource_id)))
 AND (sqlc.arg(event_type)::text='' OR e.event_type=sqlc.arg(event_type))
 AND (sqlc.arg(before_id)::bigint=0 OR e.id<sqlc.arg(before_id))
ORDER BY e.id DESC LIMIT sqlc.arg(max_rows)::int;

-- name: MemoryRecordCorrection :execrows
INSERT INTO memory_corrections (tenant_id, memory_id, actor_id, previous_version, previous_title, previous_summary)
SELECT m.tenant_id, m.id, sqlc.arg(actor_id), m.version, m.title, m.summary FROM memory_items m
WHERE m.tenant_id=sqlc.arg(tenant_id) AND m.id=sqlc.arg(memory_id) AND m.version=sqlc.arg(previous_version)
 AND m.scope_type='project' AND m.scope_id=sqlc.arg(scope_id)
 AND EXISTS (SELECT 1 FROM project_members p WHERE p.tenant_id=m.tenant_id AND p.project_id::text=m.scope_id AND p.account_id=sqlc.arg(actor_id));

-- name: MemoryDeleteSources :exec
DELETE FROM memory_sources s USING memory_items m WHERE s.tenant_id=m.tenant_id AND s.memory_id=m.id
 AND m.tenant_id=sqlc.arg(tenant_id) AND m.id=sqlc.arg(memory_id)
 AND m.scope_type='project' AND m.scope_id=sqlc.arg(scope_id)
 AND EXISTS (SELECT 1 FROM project_members p WHERE p.tenant_id=m.tenant_id AND p.project_id::text=m.scope_id AND p.account_id=sqlc.arg(actor_id));

-- name: MemoryDeleteCorrections :exec
DELETE FROM memory_corrections c USING memory_items m WHERE c.tenant_id=m.tenant_id AND c.memory_id=m.id
 AND m.tenant_id=sqlc.arg(tenant_id) AND m.id=sqlc.arg(memory_id)
 AND m.scope_type='project' AND m.scope_id=sqlc.arg(scope_id)
 AND EXISTS (SELECT 1 FROM project_members p WHERE p.tenant_id=m.tenant_id AND p.project_id::text=m.scope_id AND p.account_id=sqlc.arg(actor_id));

-- name: MemoryDeleteRelations :exec
DELETE FROM memory_relations r USING memory_items m WHERE r.tenant_id=m.tenant_id AND (r.source_memory_id=m.id OR r.target_memory_id=m.id)
 AND m.tenant_id=sqlc.arg(tenant_id) AND m.id=sqlc.arg(memory_id)
 AND m.scope_type='project' AND m.scope_id=sqlc.arg(scope_id)
 AND EXISTS (SELECT 1 FROM project_members p WHERE p.tenant_id=m.tenant_id AND p.project_id::text=m.scope_id AND p.account_id=sqlc.arg(actor_id));
