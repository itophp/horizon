-- name: WecomSnapshotRevision :one
SELECT coalesce(max(revision),0)::bigint AS revision FROM identity_wecom_snapshots
WHERE tenant_id = $1 AND corp_key = $2;

-- name: WecomSnapshot :one
SELECT directory, revision, synced_at FROM identity_wecom_snapshots
WHERE tenant_id = $1 AND corp_key = $2 AND connection_key = $3;

-- name: SaveWecomSnapshot :one
INSERT INTO identity_wecom_snapshots (tenant_id, corp_key, connection_key, directory, revision)
VALUES ($1, $2, $3, $4, sqlc.arg(previous)::bigint + 1)
ON CONFLICT (tenant_id, corp_key) DO UPDATE SET
    directory = excluded.directory, connection_key = excluded.connection_key,
    revision = excluded.revision, synced_at = now()
WHERE identity_wecom_snapshots.revision = sqlc.arg(previous)::bigint
RETURNING revision;
