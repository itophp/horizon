-- name: ResponsibleAccount :many
SELECT s.supervisor_account_id AS id
FROM identity_assignment_supervisors s
JOIN identity_departments d ON d.tenant_id = s.tenant_id AND d.id = s.department_id AND d.status = 'active'
WHERE s.tenant_id = sqlc.arg(tenant_id) AND s.account_id = sqlc.arg(account_id)
  AND s.department_id = sqlc.arg(department_id) AND d.organization_id = sqlc.arg(organization_id)
  AND sqlc.arg(relation)::text = 'direct_supervisor'
UNION ALL
SELECT m.manager_account_id AS id
FROM identity_department_managers m
JOIN identity_departments d ON d.tenant_id = m.tenant_id AND d.id = m.department_id AND d.status = 'active'
WHERE m.tenant_id = sqlc.arg(tenant_id) AND m.department_id = sqlc.arg(department_id)
  AND d.organization_id = sqlc.arg(organization_id)
  AND sqlc.arg(relation)::text IN ('department_manager', 'parent_department_manager');

-- name: ListReporting :many
SELECT m.department_id, m.manager_account_id AS target_id, 0::bigint AS account_id
FROM identity_department_managers m
WHERE m.tenant_id = sqlc.arg(tenant_id) AND m.department_id = ANY(sqlc.arg(department_ids)::bigint[])
 AND m.manager_account_id = ANY(sqlc.arg(account_ids)::bigint[])
UNION ALL
SELECT s.department_id, s.supervisor_account_id, s.account_id
FROM identity_assignment_supervisors s
WHERE s.tenant_id = sqlc.arg(tenant_id) AND s.department_id = ANY(sqlc.arg(department_ids)::bigint[])
 AND s.account_id = ANY(sqlc.arg(account_ids)::bigint[]) AND s.supervisor_account_id = ANY(sqlc.arg(account_ids)::bigint[])
ORDER BY department_id, account_id;

-- name: SetManager :exec
INSERT INTO identity_department_managers (tenant_id, department_id, manager_account_id) VALUES ($1,$2,$3)
ON CONFLICT (tenant_id, department_id) DO UPDATE SET manager_account_id = EXCLUDED.manager_account_id;

-- name: ClearManager :exec
DELETE FROM identity_department_managers WHERE tenant_id = $1 AND department_id = $2;

-- name: LockAssignment :one
SELECT organization_id FROM identity_department_memberships
WHERE tenant_id = $1 AND account_id = $2 AND department_id = $3 FOR UPDATE;

-- name: SetSupervisor :exec
INSERT INTO identity_assignment_supervisors (tenant_id, account_id, department_id, supervisor_account_id) VALUES ($1,$2,$3,$4)
ON CONFLICT (tenant_id, account_id, department_id) DO UPDATE SET supervisor_account_id = EXCLUDED.supervisor_account_id;

-- name: ClearSupervisor :exec
DELETE FROM identity_assignment_supervisors WHERE tenant_id = $1 AND account_id = $2 AND department_id = $3;
