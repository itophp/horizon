-- name: CurrentPublications :many
WITH active AS (
 SELECT DISTINCT ON (t.id,o.id)
  o.id AS organization_id,t.id AS template_id,t.template_code,v.id AS version_id,v.version,v.design,p.connection_key,p.config_revision,p.result
 FROM approval_publications p
 JOIN approval_template_versions v ON v.tenant_id=p.tenant_id AND v.id=p.version_id
 JOIN approval_templates t ON t.tenant_id=v.tenant_id AND t.id=v.template_id
 JOIN identity_organizations o ON o.tenant_id=t.tenant_id AND (p.result->'organizationIds') @> jsonb_build_array(o.id)
 WHERE p.tenant_id=sqlc.arg(tenant_id) AND p.result->>'status'='active'
 AND o.id=ANY(sqlc.arg(organizations)::bigint[])
 AND (sqlc.arg(code)::text='' OR t.template_code=sqlc.arg(code))
 ORDER BY t.id,o.id,v.version DESC
)
-- An in-place write can change the remote fields before the receipt commits.
-- Never submit the old layout to that ID while its new layout is unverified.
SELECT a.* FROM active a
WHERE NOT EXISTS (
 SELECT 1 FROM approval_publications p
 JOIN approval_template_versions v ON (v.tenant_id,v.id)=(p.tenant_id,p.version_id)
 WHERE p.tenant_id=sqlc.arg(tenant_id) AND v.template_id=a.template_id AND v.version>a.version
 AND p.connection_key=a.connection_key AND p.result->>'status'='unknown'
 AND p.result->>'externalTemplateId'=a.result->>'externalTemplateId'
)
ORDER BY a.template_id DESC;

-- name: PersonalDrafts :many
SELECT d.id,d.revision,d.version_id FROM approval_drafts d
WHERE d.tenant_id=$1 AND d.owner_id=$2
AND NOT EXISTS (SELECT 1 FROM approval_instances s WHERE s.tenant_id=d.tenant_id
 AND s.snapshot->>'draftId'=d.id AND s.snapshot->>'submissionStatus' IS DISTINCT FROM 'failed')
ORDER BY d.created_at DESC;

-- name: MyPreview :one
SELECT p.preview FROM approval_previews p JOIN approval_drafts d
ON (d.tenant_id,d.id,d.revision)=(p.tenant_id,p.draft_id,p.revision)
WHERE p.tenant_id=$1 AND d.owner_id=$2 AND p.id=$3 AND d.id=$4;

-- name: MyPublication :one
SELECT v.design FROM approval_template_versions v
JOIN approval_templates t ON (t.tenant_id,t.id)=(v.tenant_id,v.template_id)
WHERE t.tenant_id=$1 AND t.owner_id=$2 AND t.template_code=$3 AND v.version=$4
AND EXISTS(SELECT 1 FROM approval_publications p WHERE (p.tenant_id,p.version_id)=(v.tenant_id,v.id) AND p.result->>'status'='active');
