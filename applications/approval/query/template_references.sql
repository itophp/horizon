-- name: TemplateReferences :many
-- Project labels for template design only. Tenant membership and department
-- assignments are distinct: a designer may reference any active tenant member.
WITH candidates AS (
  SELECT o.id, o.code::text AS code, o.name::text AS label
  FROM identity_organizations o
  WHERE sqlc.arg(source)::text='organizations'
    AND o.tenant_id=sqlc.arg(tenant_id) AND o.status='active'
  UNION ALL
  SELECT p.id, p.username::text, p.full_name::text
  FROM iam_active_account_subjects a
  JOIN account_profile_directory p ON p.tenant_id=a.tenant_id AND p.id=a.account_id
  WHERE sqlc.arg(source)::text='accounts' AND a.tenant_id=sqlc.arg(tenant_id)
)
SELECT id, code, label FROM candidates
WHERE (coalesce(cardinality(sqlc.arg(ids)::bigint[]),0)=0 OR id=ANY(sqlc.arg(ids)::bigint[]))
  AND strpos(lower(label || ' ' || code), lower(sqlc.arg(search)::text))>0
ORDER BY label, id
LIMIT CASE WHEN coalesce(cardinality(sqlc.arg(ids)::bigint[]),0)=0 THEN 200 END;
