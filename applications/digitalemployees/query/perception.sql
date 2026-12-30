-- name: PriorSignal :one
SELECT item_id,object_ref,sample,observed_at,review_at FROM digital_employee_records
WHERE tenant_id=$1 AND duty_id=$2 AND kind='signal' AND event_key=$3;

-- name: CurrentItem :one
SELECT id,observed_at FROM digital_employee_items
WHERE tenant_id=$1 AND duty_id=$2 AND object_ref=$3 FOR UPDATE;

-- name: SaveItem :one
INSERT INTO digital_employee_items (tenant_id,duty_id,object_ref,event_key,sample,observed_at,review_at,action,reason,gap)
VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10)
ON CONFLICT (tenant_id,duty_id,object_ref) DO UPDATE
SET event_key=excluded.event_key,sample=excluded.sample,observed_at=excluded.observed_at,
    review_at=excluded.review_at,reviewed=false,action=excluded.action,reason=excluded.reason,gap=excluded.gap
RETURNING id;

-- name: RecordSignal :exec
INSERT INTO digital_employee_records (tenant_id,duty_id,item_id,kind,object_ref,event_key,sample,observed_at,review_at,action,reason,gap)
VALUES ($1,$2,$3,'signal',$4,$5,$6,$7,$8,$9,$10,$11);

-- name: ListDue :many
WITH boundary AS (
    SELECT COALESCE(NULLIF(sqlc.arg(through_id)::bigint,0),(SELECT max(id) FROM digital_employee_items))::bigint AS through_id
)
SELECT i.tenant_id,i.id,i.event_key,i.review_at,boundary.through_id
FROM digital_employee_items i
CROSS JOIN boundary
JOIN digital_employee_duties d ON d.tenant_id=i.tenant_id AND d.id=i.duty_id AND d.enabled
JOIN runtime_installations p ON p.tenant_id=i.tenant_id AND p.plugin_id='com.horizon.digitalemployees' AND p.status='enabled'
JOIN runtime_application_states a ON a.tenant_id=p.tenant_id AND a.plugin_id=p.plugin_id AND a.application_id='digitalemployees' AND a.enabled
WHERE NOT i.reviewed AND i.review_at<=now() AND i.action<>'check_complete' AND d.source='order'
  AND i.id<=boundary.through_id
  AND (i.review_at,i.id) > (COALESCE(sqlc.narg(after_review_at)::timestamptz,'-infinity'::timestamptz),sqlc.arg(after_id)::bigint)
ORDER BY i.review_at,i.id LIMIT sqlc.arg(page_size)::int;

-- name: LockDueDuty :one
SELECT d.id FROM digital_employee_duties d
JOIN digital_employee_items i ON i.tenant_id=d.tenant_id AND i.duty_id=d.id
WHERE i.tenant_id=$1 AND i.id=$2 AND d.enabled AND d.source='order'
FOR UPDATE OF d SKIP LOCKED;

-- name: ReviewDue :one
WITH due AS (
    UPDATE digital_employee_items AS i SET reviewed=true
    WHERE i.tenant_id=$1 AND i.id=$2 AND i.event_key=$3 AND NOT i.reviewed AND i.review_at<=now() AND i.action<>'check_complete'
    RETURNING i.tenant_id,i.duty_id,i.id,i.object_ref,i.event_key,i.sample,i.observed_at,i.review_at
)
INSERT INTO digital_employee_records (tenant_id,duty_id,item_id,kind,object_ref,event_key,sample,observed_at,review_at,action,reason)
SELECT tenant_id,duty_id,id,'review',object_ref,event_key,sample,observed_at,review_at,'review','no_update'
FROM due RETURNING item_id;

-- name: ItemCount :one
SELECT count(*) FROM digital_employee_items WHERE tenant_id=$1;

-- name: Items :many
SELECT i.id,e.name AS employee_name,i.duty_id,d.version,d.source,i.object_ref,i.sample,
       i.observed_at,i.review_at,i.action,i.reason,i.gap,i.reviewed
FROM digital_employee_items i
JOIN digital_employee_duties d ON d.tenant_id=i.tenant_id AND d.id=i.duty_id
JOIN digital_employees e ON e.tenant_id=d.tenant_id AND e.id=d.employee_id
WHERE i.tenant_id=$1 ORDER BY i.observed_at DESC,i.id DESC
LIMIT sqlc.arg(page_size) OFFSET sqlc.arg(page_offset);

-- name: RecordCount :one
SELECT count(*) FROM digital_employee_records WHERE tenant_id=$1;

-- name: Records :many
SELECT r.id,e.name AS employee_name,r.duty_id,d.version,d.source,r.object_ref,r.sample,
       r.observed_at,r.event_key,r.action,r.reason,r.gap,r.created_at,r.item_id
FROM digital_employee_records r
JOIN digital_employee_duties d ON d.tenant_id=r.tenant_id AND d.id=r.duty_id
JOIN digital_employees e ON e.tenant_id=d.tenant_id AND e.id=d.employee_id
WHERE r.tenant_id=$1 ORDER BY r.id DESC LIMIT sqlc.arg(page_size) OFFSET sqlc.arg(page_offset);
