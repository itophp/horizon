-- name: MenuVisitRecord :one
INSERT INTO runtime_menu_visits
    (tenant_id, account_id, identity_binding_id, acting_organization_id, portal,
     menu_id, visited_on, visit_count, last_visited_at)
VALUES ($1, $2, $3, $4, $5, $6,
        (statement_timestamp() AT TIME ZONE 'UTC')::date, 1, statement_timestamp())
ON CONFLICT ON CONSTRAINT runtime_menu_visits_daily
DO UPDATE SET visit_count = runtime_menu_visits.visit_count + 1,
              last_visited_at = GREATEST(runtime_menu_visits.last_visited_at, EXCLUDED.last_visited_at)
RETURNING id;

-- name: MenuVisitFrequent :many
SELECT menu_id
FROM runtime_menu_visits
WHERE tenant_id = sqlc.arg(tenant_id) AND account_id = sqlc.arg(account_id)
  AND identity_binding_id = sqlc.arg(identity_binding_id)
  AND acting_organization_id = sqlc.arg(acting_organization_id) AND portal = sqlc.arg(portal)
  AND visited_on BETWEEN (statement_timestamp() AT TIME ZONE 'UTC')::date - 29
                     AND (statement_timestamp() AT TIME ZONE 'UTC')::date
  AND menu_id = ANY(sqlc.arg(menu_ids)::text[])
GROUP BY menu_id
ORDER BY sum(visit_count) DESC, max(last_visited_at) DESC, array_position(sqlc.arg(menu_ids)::text[], menu_id)
LIMIT sqlc.arg(max_results)::integer;
