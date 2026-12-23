-- name: ParticipantAssignment :one
SELECT m.organization_id, COALESCE(parent.id, 0)::bigint AS parent_id
FROM identity_department_memberships m
JOIN iam_active_account_subjects actor USING (tenant_id, account_id)
JOIN identity_organizations org ON org.tenant_id = m.tenant_id AND org.id = m.organization_id AND org.status = 'active'
JOIN identity_departments dep ON dep.tenant_id = m.tenant_id AND dep.organization_id = m.organization_id
    AND dep.id = m.department_id AND dep.status = 'active'
LEFT JOIN identity_departments parent ON parent.tenant_id = dep.tenant_id AND parent.organization_id = dep.organization_id
    AND parent.id = dep.parent_id AND parent.status = 'active'
WHERE m.tenant_id = sqlc.arg(tenant_id) AND m.account_id = sqlc.arg(account_id)
    AND m.department_id = sqlc.arg(department_id)
    AND (sqlc.arg(acting_org_id)::bigint = 0 OR m.organization_id = sqlc.arg(acting_org_id));

-- name: ActiveParticipantAccounts :many
-- Only active human accounts in the applicant's current organization can be
-- candidates for the applicant_organization selector. IAM resolves role grants.
SELECT DISTINCT m.account_id
FROM identity_department_memberships m
JOIN iam_active_account_subjects member USING (tenant_id, account_id)
JOIN identity_departments dep ON dep.tenant_id = m.tenant_id AND dep.organization_id = m.organization_id
    AND dep.id = m.department_id AND dep.status = 'active'
WHERE m.tenant_id = sqlc.arg(tenant_id) AND m.organization_id = sqlc.arg(organization_id)
    AND (sqlc.arg(expand_roles)::boolean OR m.account_id = ANY(sqlc.arg(account_ids)::bigint[]))
    AND EXISTS (
        SELECT 1 FROM identity_department_memberships own
        JOIN iam_active_account_subjects actor USING (tenant_id, account_id)
        JOIN identity_departments d ON d.tenant_id = own.tenant_id AND d.organization_id = own.organization_id
            AND d.id = own.department_id AND d.status = 'active'
        JOIN identity_organizations o ON o.tenant_id = own.tenant_id AND o.id = own.organization_id AND o.status = 'active'
        WHERE own.tenant_id = m.tenant_id AND own.organization_id = m.organization_id
            AND own.account_id = sqlc.arg(actor_id) AND own.department_id = sqlc.arg(department_id)
    )
ORDER BY m.account_id;
