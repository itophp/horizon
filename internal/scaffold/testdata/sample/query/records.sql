-- name: ListRecords :many
SELECT id, title FROM scaffold_records
WHERE tenant_id = $1 AND owner_id = $2
ORDER BY id LIMIT sqlc.arg(max_rows)::integer;

-- name: ReadRecord :one
SELECT id, title FROM scaffold_records
WHERE tenant_id = $1 AND owner_id = $2 AND id = $3;

-- name: CreateRecord :one
INSERT INTO scaffold_records (tenant_id, owner_id, title)
VALUES ($1, $2, $3) RETURNING id;
