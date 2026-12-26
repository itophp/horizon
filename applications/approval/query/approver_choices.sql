-- name: ApproverCandidates :many
-- Scope both approver and copy searches to the current applicant's active assignment.
SELECT DISTINCT profile.id, profile.full_name::text AS label, profile.username::text AS code
FROM identity_department_memberships m
JOIN iam_active_account_subjects member USING (tenant_id, account_id)
JOIN identity_departments d ON d.tenant_id=m.tenant_id AND d.organization_id=m.organization_id
    AND d.id=m.department_id AND d.status='active'
JOIN account_profile_directory profile ON profile.tenant_id=m.tenant_id AND profile.id=m.account_id
WHERE m.tenant_id=sqlc.arg(tenant_id) AND m.organization_id=sqlc.arg(organization_id)
    AND (sqlc.arg(include_self)::boolean OR m.account_id<>sqlc.arg(actor_id))
    AND (coalesce(cardinality(sqlc.arg(ids)::bigint[]),0)=0 OR m.account_id=ANY(sqlc.arg(ids)::bigint[]))
    AND strpos(lower(profile.full_name || ' ' || profile.username), lower(sqlc.arg(search)::text))>0
    AND EXISTS (
        SELECT 1 FROM identity_department_memberships own
        JOIN iam_active_account_subjects actor USING (tenant_id, account_id)
        JOIN identity_departments dep ON dep.tenant_id=own.tenant_id AND dep.organization_id=own.organization_id
            AND dep.id=own.department_id AND dep.status='active'
        JOIN identity_organizations org ON org.tenant_id=own.tenant_id AND org.id=own.organization_id AND org.status='active'
        WHERE own.tenant_id=m.tenant_id AND own.organization_id=m.organization_id
            AND own.account_id=sqlc.arg(actor_id) AND own.department_id=sqlc.arg(department_id)
    )
ORDER BY label, profile.id
LIMIT 200;
