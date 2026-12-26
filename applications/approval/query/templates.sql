-- name: CreateTemplate :one
INSERT INTO approval_templates (tenant_id, owner_id, template_code, title, revision, design)
VALUES ($1,$2,$3,$4,1,$5)
ON CONFLICT (tenant_id, template_code) DO NOTHING
RETURNING id, template_code, revision;

-- name: UpdateTemplate :one
UPDATE approval_templates SET title=$3, design=$4, revision=revision+1
WHERE tenant_id=$1 AND template_code=$2 AND revision=$5
RETURNING id, template_code, revision;

-- name: ListTemplates :many
-- The latest attempt may have failed while an older version is still published.
SELECT t.id, t.template_code, t.title, t.revision,
       (t.owner_id = $2)::boolean AS is_creator,
       coalesce(t.design->>'groupName', '')::text AS group_name,
       coalesce(t.design->>'icon', '')::text AS icon,
       coalesce(published.version, 0)::bigint AS published_version,
       (published.design IS DISTINCT FROM t.design)::boolean AS has_unpublished_changes,
       CASE
           WHEN latest.version IS NULL THEN 'draft'
           WHEN latest.has_unknown THEN 'unknown'
           WHEN NOT latest.has_active THEN 'failed'
           WHEN latest.has_failed THEN 'partial'
           WHEN published.design IS DISTINCT FROM t.design THEN 'changed'
           ELSE 'active'
       END::text AS publication_status
FROM approval_templates t
LEFT JOIN LATERAL (
    SELECT v.version,
           bool_or(p.result->>'status' = 'active') AS has_active,
           bool_or(p.result->>'status' = 'failed') AS has_failed,
           bool_or(p.result->>'status' = 'unknown') AS has_unknown
    FROM approval_template_versions v
    JOIN approval_publications p ON (p.tenant_id, p.version_id) = (v.tenant_id, v.id)
    WHERE (v.tenant_id, v.template_id) = (t.tenant_id, t.id)
    GROUP BY v.version ORDER BY v.version DESC LIMIT 1
) latest ON true
LEFT JOIN LATERAL (
    SELECT v.version, v.design
    FROM approval_template_versions v
    JOIN approval_publications p ON (p.tenant_id, p.version_id) = (v.tenant_id, v.id)
    WHERE (v.tenant_id, v.template_id) = (t.tenant_id, t.id)
      AND p.result->>'status' = 'active'
    ORDER BY v.version DESC LIMIT 1
) published ON true
WHERE t.tenant_id=$1 ORDER BY t.id DESC;

-- name: GetTemplate :one
SELECT design, revision FROM approval_templates
WHERE tenant_id=$1 AND template_code=$2;
