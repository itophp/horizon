-- Menu management persists ordering only; see runtime_menu_orders.

-- name: MenuOrderList :many
SELECT menu_id, sort_value
FROM runtime_menu_orders
WHERE tenant_id = $1
ORDER BY sort_value ASC, id ASC;

-- name: MenuOrderUpsert :exec
INSERT INTO runtime_menu_orders (tenant_id, menu_id, sort_value, updated_by)
VALUES ($1, $2, $3, $4)
ON CONFLICT (tenant_id, menu_id)
DO UPDATE SET sort_value = EXCLUDED.sort_value, updated_by = EXCLUDED.updated_by, updated_at = now();

-- name: MenuOrderDeleteMissing :exec
DELETE FROM runtime_menu_orders
WHERE tenant_id = $1 AND NOT (menu_id = ANY($2::text[]));
