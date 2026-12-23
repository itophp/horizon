-- name: CreateTemplate :one
INSERT INTO approval_templates (tenant_id, owner_id, template_code, title, revision, design)
VALUES ($1,$2,$3,$4,1,$5)
ON CONFLICT (tenant_id, template_code) DO NOTHING
RETURNING id, template_code, revision;

-- name: UpdateTemplate :one
UPDATE approval_templates SET title=$4, design=$5, revision=revision+1
WHERE tenant_id=$1 AND owner_id=$2 AND template_code=$3 AND revision=$6
RETURNING id, template_code, revision;

-- name: ListTemplates :many
SELECT id, template_code, title, revision FROM approval_templates
WHERE tenant_id=$1 AND owner_id=$2 ORDER BY id DESC;

-- name: GetTemplate :one
SELECT design, revision FROM approval_templates
WHERE tenant_id=$1 AND owner_id=$2 AND template_code=$3;
