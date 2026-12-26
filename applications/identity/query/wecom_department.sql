-- name: SetWecomDepartmentID :execrows
UPDATE identity_departments SET wecom_corp_key = CASE WHEN wecom_department_id = sqlc.arg(external_id)::bigint THEN wecom_corp_key END,
    wecom_department_id = NULLIF(sqlc.arg(external_id)::bigint, 0)
WHERE tenant_id = sqlc.arg(tenant_id) AND id = sqlc.arg(id);

-- name: ListWecomDepartmentIDs :many
SELECT id, wecom_department_id::text AS external_id FROM identity_departments
WHERE tenant_id = sqlc.arg(tenant_id) AND id = ANY(sqlc.arg(department_ids)::bigint[])
AND wecom_department_id IS NOT NULL;

-- name: WecomLocalDepartments :many
SELECT id, organization_id, coalesce(parent_id,0)::bigint AS parent_id, code, name, status, description,
       coalesce(wecom_department_id,0)::bigint AS external_id, coalesce(wecom_corp_key,'')::text AS corp_key
FROM identity_departments WHERE tenant_id = $1 ORDER BY id;

-- name: ConfirmWecomDepartment :execrows
UPDATE identity_departments SET wecom_corp_key = sqlc.arg(corp_key)::text
WHERE tenant_id = sqlc.arg(tenant_id) AND id = sqlc.arg(id)
AND wecom_department_id = sqlc.arg(external_id)::bigint
AND (wecom_corp_key IS NULL OR wecom_corp_key = sqlc.arg(corp_key)::text);

-- name: WecomApprovalDepartments :many
SELECT id, wecom_department_id::bigint AS external_id
FROM identity_departments WHERE tenant_id = sqlc.arg(tenant_id) AND wecom_corp_key = sqlc.arg(corp_key)::text
AND id = ANY(sqlc.arg(department_ids)::bigint[]) AND status = 'active' AND wecom_department_id IS NOT NULL;

-- name: WecomApprovalMembers :many
SELECT w.account_id, w.wecom_userid,
       (w.department_ids @> jsonb_build_array(sqlc.arg(department_id)::bigint))::boolean AS assigned
FROM identity_wecom_accounts w
JOIN iam_active_account_subjects a USING (tenant_id,account_id)
WHERE w.tenant_id = sqlc.arg(tenant_id) AND w.corp_key = sqlc.arg(corp_key)::text
AND w.account_id = ANY(sqlc.arg(account_ids)::bigint[]);
