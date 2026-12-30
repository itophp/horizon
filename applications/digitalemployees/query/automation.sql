-- name: ListAutomatic :many
WITH boundary AS (
    SELECT COALESCE(NULLIF(sqlc.arg(through_id)::bigint,0),(SELECT max(id) FROM digital_employee_tasks))::bigint AS through_id
)
SELECT t.tenant_id, t.id, t.revision,boundary.through_id
FROM digital_employee_tasks t
CROSS JOIN boundary
JOIN digital_employee_items i
  ON i.tenant_id = t.tenant_id AND i.id = t.item_id AND i.duty_id = t.duty_id
 AND i.event_key = t.event_key AND i.sample = 'H01' AND i.action = 'propose_intake'
JOIN digital_employee_duties d
  ON d.tenant_id = t.tenant_id AND d.id = t.duty_id AND d.enabled AND d.source = 'mail'
JOIN digital_employee_approvals g
  ON g.tenant_id = t.tenant_id AND g.id = t.approval_id AND g.duty_id = t.duty_id
 AND g.revoked_at IS NULL
JOIN runtime_installations p
  ON p.tenant_id = t.tenant_id AND p.plugin_id = 'com.horizon.digitalemployees' AND p.status = 'enabled'
JOIN runtime_application_states a
  ON a.tenant_id = p.tenant_id AND a.plugin_id = p.plugin_id AND a.application_id = 'digitalemployees' AND a.enabled
WHERE t.kind = 'intake' AND t.part = 1 AND t.state = 'open'
  AND t.owner_id IS NULL AND t.receipt_id IS NULL AND t.id > sqlc.arg(after_id)::bigint AND t.id<=boundary.through_id
ORDER BY t.id
LIMIT sqlc.arg(page_size)::int;

-- name: TryLockAutomaticDuty :one
SELECT id FROM digital_employee_duties
WHERE tenant_id=$1 AND id=$2 AND enabled AND source='mail'
FOR UPDATE SKIP LOCKED;
