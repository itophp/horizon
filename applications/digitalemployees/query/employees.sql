-- name: CreateEmployee :one
INSERT INTO digital_employees (tenant_id,name,role,owner,scope)
VALUES ($1,$2,$3,$4,$5) RETURNING id;

-- name: UpdateEmployee :one
UPDATE digital_employees SET name=$3, role=$4, owner=$5, scope=$6, revision=revision+1
WHERE tenant_id=$1 AND id=$2 AND revision=$7 RETURNING id;

-- name: Employee :one
SELECT id,name,role,owner,scope,revision,created_at FROM digital_employees
WHERE tenant_id=$1 AND id=$2;

-- name: LockEmployee :one
SELECT id FROM digital_employees WHERE tenant_id=$1 AND id=$2 FOR UPDATE;

-- name: EmployeeCount :one
SELECT count(*) FROM digital_employees WHERE tenant_id=$1;

-- name: Employees :many
SELECT id,name,role,owner,scope,revision,created_at FROM digital_employees
WHERE tenant_id=$1 ORDER BY id DESC LIMIT sqlc.arg(page_size) OFFSET sqlc.arg(page_offset);

-- name: PublishDuty :one
INSERT INTO digital_employee_duties (tenant_id,employee_id,source,goal,criteria,agent_ref,version)
SELECT sqlc.arg(tenant_id),sqlc.arg(employee_id),sqlc.arg(source),sqlc.arg(goal),sqlc.arg(criteria),sqlc.arg(agent_ref),
       coalesce(max(d.version),0)+1
FROM digital_employee_duties d
WHERE d.tenant_id=sqlc.arg(tenant_id) AND d.employee_id=sqlc.arg(employee_id) AND d.source=sqlc.arg(source)
RETURNING id;

-- name: LockDuty :one
SELECT id,source,enabled,agent_ref FROM digital_employee_duties
WHERE tenant_id=$1 AND id=$2 FOR UPDATE;

-- name: SetDutyEnabled :one
UPDATE digital_employee_duties SET enabled=$3
WHERE tenant_id=$1 AND id=$2 AND enabled<>$3 RETURNING id;

-- name: DutyCount :one
SELECT count(*) FROM digital_employee_duties
WHERE tenant_id=$1 AND (sqlc.arg(employee_id)::bigint=0 OR employee_id=sqlc.arg(employee_id));

-- name: Duties :many
SELECT d.id,d.employee_id,e.name AS employee_name,d.source,d.version,d.goal,d.criteria,d.agent_ref,d.enabled,d.created_at,
       a.id AS approval_id
FROM digital_employee_duties d JOIN digital_employees e ON e.tenant_id=d.tenant_id AND e.id=d.employee_id
LEFT JOIN digital_employee_approvals a ON a.tenant_id=d.tenant_id AND a.duty_id=d.id AND a.revoked_at IS NULL
WHERE d.tenant_id=$1 AND (sqlc.arg(employee_id)::bigint=0 OR d.employee_id=sqlc.arg(employee_id))
ORDER BY d.id DESC LIMIT sqlc.arg(page_size) OFFSET sqlc.arg(page_offset);
