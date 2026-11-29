-- name: RuntimeTableColumnCurrent :one
SELECT revision, configuration
FROM runtime_table_column_revisions
WHERE tenant_id = $1 AND application_id = $2 AND page_id = $3
  AND component_id = $4 AND owner_id = $5
ORDER BY revision DESC
LIMIT 1;

-- name: RuntimeTableColumnAppend :one
INSERT INTO runtime_table_column_revisions
    (tenant_id, application_id, page_id, component_id, owner_id, revision, configuration, updated_by)
SELECT sqlc.arg(tenant_id), sqlc.arg(application_id), sqlc.arg(page_id), sqlc.arg(component_id),
       sqlc.arg(owner_id), sqlc.arg(expected_revision)::bigint + 1, sqlc.arg(configuration), sqlc.arg(updated_by)
WHERE sqlc.arg(expected_revision)::bigint = COALESCE((
    SELECT max(revision) FROM runtime_table_column_revisions
    WHERE tenant_id = sqlc.arg(tenant_id) AND application_id = sqlc.arg(application_id)
      AND page_id = sqlc.arg(page_id) AND component_id = sqlc.arg(component_id) AND owner_id = sqlc.arg(owner_id)
), 0)
ON CONFLICT DO NOTHING
RETURNING revision;
