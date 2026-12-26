-- name: LockMembershipReferences :one
SELECT d.organization_id
FROM identity_departments d
JOIN iam_accounts a ON a.tenant_id = d.tenant_id AND a.id = sqlc.arg(account_id)
WHERE d.tenant_id = sqlc.arg(tenant_id) AND d.id = sqlc.arg(department_id)
FOR KEY SHARE OF d, a;

-- name: AddDepartmentMembership :execrows
INSERT INTO identity_department_memberships (tenant_id, account_id, department_id, organization_id)
VALUES (sqlc.arg(tenant_id), sqlc.arg(account_id), sqlc.arg(department_id), sqlc.arg(organization_id))
ON CONFLICT (tenant_id, account_id, department_id) DO NOTHING;

-- name: RemoveDepartmentMembership :execrows
DELETE FROM identity_department_memberships
WHERE tenant_id = sqlc.arg(tenant_id) AND account_id = sqlc.arg(account_id) AND department_id = sqlc.arg(department_id);

-- name: ListVisibleDepartmentMemberships :many
SELECT m.account_id, m.department_id, m.organization_id, d.name AS department_name,
    EXISTS (SELECT 1 FROM identity_wecom_accounts w WHERE w.account_id=m.account_id AND w.tenant_id=m.tenant_id
        AND w.corp_key=d.wecom_corp_key AND w.main_department_id=m.department_id) AS is_main
FROM identity_department_memberships m
JOIN identity_departments d ON d.tenant_id = m.tenant_id AND d.id = m.department_id
WHERE m.tenant_id = sqlc.arg(tenant_id)
  AND m.account_id = ANY(sqlc.arg(account_ids)::bigint[])
  AND m.department_id = ANY(sqlc.arg(department_ids)::bigint[])
ORDER BY m.account_id, m.department_id;
