-- name: MenuPlacements :one
SELECT revision, placements
FROM runtime_menu_placements
WHERE tenant_id = $1;

-- name: SaveMenuPlacements :one
INSERT INTO runtime_menu_placements (tenant_id, placements, revision, updated_by)
VALUES (@tenant_id, @placements, 1, @updated_by)
ON CONFLICT (tenant_id) DO UPDATE
SET placements = EXCLUDED.placements,
    revision = runtime_menu_placements.revision + 1,
    updated_by = EXCLUDED.updated_by,
    updated_at = now()
WHERE runtime_menu_placements.revision = @expected_revision::bigint
RETURNING revision;
