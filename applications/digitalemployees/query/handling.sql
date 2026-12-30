-- name: ApproveIntake :one
INSERT INTO digital_employee_approvals(tenant_id,duty_id,approved_by)
VALUES ($1,$2,$3) RETURNING id;

-- name: RevokeIntake :one
UPDATE digital_employee_approvals SET revoked_by=$4,revoked_at=clock_timestamp()
WHERE tenant_id=$1 AND duty_id=$2 AND id=$3 AND revoked_at IS NULL RETURNING id;

-- name: InvalidateQueue :exec
UPDATE digital_employee_tasks SET approval_id=NULL,revision=revision+1
WHERE tenant_id=$1 AND duty_id=$2 AND approval_id IS NOT NULL AND state='open';

-- name: SupersedeTasks :many
UPDATE digital_employee_tasks SET state='superseded',revision=revision+1
WHERE tenant_id=$1 AND item_id=$2 AND state IN ('open','held','waiting')
RETURNING part,owner_id,parent_id;

-- name: AddTrialTask :one
INSERT INTO digital_employee_tasks(tenant_id,item_id,duty_id,event_key,sample,part,kind,state,owner_id,approval_id,parent_id)
SELECT i.tenant_id,i.id,sqlc.arg(duty_id)::bigint,i.event_key,i.sample,sqlc.arg(part)::bigint,sqlc.arg(kind)::text,
       CASE WHEN sqlc.narg(owner_id)::bigint IS NULL THEN 'open' ELSE 'held' END,
       sqlc.narg(owner_id)::bigint,a.id,sqlc.narg(parent_id)::bigint
FROM digital_employee_items i
LEFT JOIN digital_employee_approvals a ON a.tenant_id=i.tenant_id AND a.duty_id=i.duty_id
    AND a.revoked_at IS NULL AND a.approved_at<=i.observed_at AND i.sample='H01'
    AND sqlc.narg(owner_id)::bigint IS NULL AND sqlc.arg(kind)::text='intake'
WHERE i.tenant_id=sqlc.arg(tenant_id) AND i.id=sqlc.arg(item_id)
RETURNING id;

-- name: TaskRoute :one
SELECT i.duty_id AS source_id,t.duty_id
FROM digital_employee_tasks t JOIN digital_employee_items i ON i.tenant_id=t.tenant_id AND i.id=t.item_id
WHERE t.tenant_id=$1 AND t.id=$2;

-- name: LockTargetDuty :one
SELECT id,enabled FROM digital_employee_duties
WHERE tenant_id=$1 AND id=$2 AND source='order' FOR UPDATE;

-- name: LockHandlingTask :one
SELECT t.id,t.item_id,t.duty_id,t.kind,t.state,t.owner_id,t.revision,t.part,t.parent_id,t.approval_id,t.event_key,
       i.object_ref,i.sample,i.event_key AS current_key,i.action,
       (a.id IS NOT NULL)::boolean AS approved
FROM digital_employee_tasks t
JOIN digital_employee_items i ON i.tenant_id=t.tenant_id AND i.id=t.item_id
LEFT JOIN digital_employee_approvals a ON a.tenant_id=t.tenant_id AND a.duty_id=t.duty_id AND a.id=t.approval_id
    AND a.revoked_at IS NULL AND a.approved_at<=i.observed_at
WHERE t.tenant_id=$1 AND t.id=$2 FOR UPDATE OF t;

-- name: UpdateHandlingTask :one
UPDATE digital_employee_tasks
SET state=sqlc.arg(state),owner_id=sqlc.narg(owner_id),revision=revision+1,
    approval_id=sqlc.narg(approval_id),receipt_id=sqlc.narg(receipt_id),
    note=COALESCE(sqlc.narg(note)::text,note)
WHERE tenant_id=sqlc.arg(tenant_id) AND id=sqlc.arg(id) AND revision=sqlc.arg(revision)
RETURNING id;

-- name: ReturnFollowup :execrows
UPDATE digital_employee_tasks
SET state=CASE WHEN owner_id IS NULL THEN 'open' ELSE 'held' END,
    note=$3,revision=revision+1
WHERE tenant_id=$1 AND id=$2 AND state='waiting';

-- name: CreateTrialReceipt :one
INSERT INTO digital_employee_receipts(tenant_id,item_id,object_ref,part,sample,event_key,automatic,actor_id)
VALUES ($1,$2,$3,$4,$5,$6,$7,$8)
ON CONFLICT(tenant_id,object_ref,part) DO NOTHING
RETURNING id;

-- name: ExistingTrialReceipt :one
SELECT id FROM digital_employee_receipts WHERE tenant_id=$1 AND object_ref=$2 AND part=$3;

-- name: TaskCount :one
SELECT count(*) FROM digital_employee_tasks t
WHERE t.tenant_id=sqlc.arg(tenant_id) AND (sqlc.arg(filter_state)::text='' OR t.state=sqlc.arg(filter_state)::text);

-- name: HandlingTasks :many
SELECT t.id,t.item_id,t.duty_id,e.name AS employee_name,d.version,i.object_ref,t.event_key,t.sample,t.part,t.kind,t.state,
       t.revision,t.created_at,t.note,t.parent_id,t.receipt_id,
       (t.approval_id IS NOT NULL AND t.state='open')::boolean AS automatic,
       COALESCE(t.owner_id=sqlc.arg(actor_id)::bigint,false)::boolean AS mine,
       (d.enabled AND src.enabled AND i.event_key=t.event_key AND t.state IN ('open','held')
           AND (t.owner_id IS NULL OR t.owner_id=sqlc.arg(actor_id)::bigint))::boolean AS available
FROM digital_employee_tasks t
JOIN digital_employee_items i ON i.tenant_id=t.tenant_id AND i.id=t.item_id
JOIN digital_employee_duties d ON d.tenant_id=t.tenant_id AND d.id=t.duty_id
JOIN digital_employee_duties src ON src.tenant_id=i.tenant_id AND src.id=i.duty_id
JOIN digital_employees e ON e.tenant_id=d.tenant_id AND e.id=d.employee_id
WHERE t.tenant_id=sqlc.arg(tenant_id) AND (sqlc.arg(filter_state)::text='' OR t.state=sqlc.arg(filter_state)::text)
ORDER BY (t.state IN ('open','held')) DESC, t.id DESC
LIMIT sqlc.arg(page_size) OFFSET sqlc.arg(page_offset);

-- name: TargetSource :one
SELECT t.id,t.revision,t.owner_id,t.state,t.kind,d.enabled
FROM digital_employee_tasks t JOIN digital_employee_duties d ON d.tenant_id=t.tenant_id AND d.id=t.duty_id
WHERE t.tenant_id=$1 AND t.id=$2;

-- name: TargetCount :one
SELECT count(*) FROM digital_employee_duties d
JOIN digital_employees e ON e.tenant_id=d.tenant_id AND e.id=d.employee_id
WHERE d.tenant_id=sqlc.arg(tenant_id) AND d.enabled AND d.source='order' AND strpos(lower(e.name||' '||d.goal),lower(sqlc.arg(keyword)::text))>0;

-- name: FollowupTargets :many
SELECT d.id,e.name AS employee_name,d.version,d.goal
FROM digital_employee_duties d
JOIN digital_employees e ON e.tenant_id=d.tenant_id AND e.id=d.employee_id
WHERE d.tenant_id=sqlc.arg(tenant_id) AND d.enabled AND d.source='order' AND strpos(lower(e.name||' '||d.goal),lower(sqlc.arg(keyword)::text))>0
ORDER BY d.id DESC LIMIT sqlc.arg(page_size) OFFSET sqlc.arg(page_offset);

-- name: ReceiptCount :one
SELECT count(*) FROM digital_employee_receipts WHERE tenant_id=$1;

-- name: TrialReceipts :many
SELECT r.id,r.object_ref,r.part,r.sample,r.event_key,r.automatic,r.created_at,t.id AS task_id
FROM digital_employee_receipts r
JOIN digital_employee_tasks t ON t.tenant_id=r.tenant_id AND t.receipt_id=r.id
    AND t.item_id=r.item_id AND t.event_key=r.event_key
WHERE r.tenant_id=$1 ORDER BY r.id DESC LIMIT sqlc.arg(page_size) OFFSET sqlc.arg(page_offset);
