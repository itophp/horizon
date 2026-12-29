-- name: ProjectLibraryRead :one
SELECT coalesce(l.revision,0)::bigint AS revision,coalesce(l.document::text,'')::text AS document
FROM project_members m
LEFT JOIN project_requirement_libraries l USING (tenant_id,project_id)
WHERE m.tenant_id=$1 AND m.project_id=$2 AND m.account_id=$3
ORDER BY l.revision DESC LIMIT 1;

-- name: ProjectLibraryLock :one
SELECT p.status FROM projects p JOIN project_members m ON m.tenant_id=p.tenant_id AND m.project_id=p.id
WHERE p.tenant_id=sqlc.arg(tenant_id) AND p.id=sqlc.arg(project_id) AND m.account_id=sqlc.arg(account_id)
FOR UPDATE OF p FOR SHARE OF m;

-- name: ProjectLibraryAppend :one
INSERT INTO project_requirement_libraries(tenant_id,project_id,revision,document,created_by)
SELECT sqlc.arg(tenant_id),sqlc.arg(project_id),sqlc.arg(expected_revision)::bigint+1,sqlc.arg(document)::jsonb,sqlc.arg(created_by)
WHERE sqlc.arg(expected_revision)::bigint = (
 SELECT coalesce(max(revision),0) FROM project_requirement_libraries
 WHERE tenant_id=sqlc.arg(tenant_id) AND project_id=sqlc.arg(project_id)
)
RETURNING id,revision;
