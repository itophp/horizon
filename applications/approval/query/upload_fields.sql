-- name: BindUploadField :exec
INSERT INTO approval_upload_fields (tenant_id, file_id, version_id, field_key)
VALUES ($1, $2, $3, $4);

-- name: UploadFields :many
SELECT b.file_id, b.version_id, b.field_key
FROM approval_upload_fields b
JOIN gov_files f ON f.id = b.file_id AND f.tenant_id = b.tenant_id
WHERE b.tenant_id = $1 AND f.owner_id = $2 AND b.file_id = ANY(sqlc.arg(file_ids)::bigint[]);
