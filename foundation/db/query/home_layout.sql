-- name: HomeLayout :one
SELECT revision, items
FROM runtime_home_layouts
WHERE tenant_id = $1 AND account_id = $2 AND identity_binding_id = $3
  AND acting_organization_id = $4 AND portal = $5;

-- name: SaveHomeLayout :one
INSERT INTO runtime_home_layouts
    (tenant_id, account_id, identity_binding_id, acting_organization_id, portal, items, revision)
VALUES (@tenant_id, @account_id, @identity_binding_id, @acting_organization_id, @portal, @items, 1)
ON CONFLICT ON CONSTRAINT runtime_home_layouts_owner DO UPDATE
SET items = EXCLUDED.items, revision = runtime_home_layouts.revision + 1
WHERE runtime_home_layouts.revision = @expected_revision::bigint
RETURNING id, revision;
