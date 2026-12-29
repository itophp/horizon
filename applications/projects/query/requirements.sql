-- name: RequirementPlans :many
SELECT pl.id,pl.title
FROM project_members m
LEFT JOIN project_plans pl ON pl.tenant_id=m.tenant_id AND pl.project_id=m.project_id
  AND strpos(lower(pl.title),lower(sqlc.arg(keyword)::text))>0
WHERE m.tenant_id=sqlc.arg(tenant_id) AND m.account_id=sqlc.arg(account_id)
  AND m.project_id=sqlc.arg(project_id)
ORDER BY pl.id DESC;

-- The plan serializes writers even before the first revision exists.
-- Check the head in a new statement AFTER the plan lock has been granted.
-- name: RequirementLockPlan :one
SELECT p.status
FROM project_plans pl
JOIN projects p ON p.tenant_id=pl.tenant_id AND p.id=pl.project_id
JOIN project_members m ON m.tenant_id=p.tenant_id AND m.project_id=p.id
WHERE pl.tenant_id=sqlc.arg(tenant_id) AND pl.project_id=sqlc.arg(project_id)
  AND pl.id=sqlc.arg(plan_id) AND m.account_id=sqlc.arg(account_id)
FOR UPDATE OF pl FOR SHARE OF p,m;

-- name: RequirementHead :one
SELECT coalesce(max(workspace_revision),0)::bigint AS revision
FROM project_requirement_manifests
WHERE tenant_id=sqlc.arg(tenant_id) AND project_id=sqlc.arg(project_id) AND plan_id=sqlc.arg(plan_id);

-- name: RequirementAppendManifest :one
INSERT INTO project_requirement_manifests(tenant_id,project_id,plan_id,workspace_revision,schema_version,created_by)
VALUES(sqlc.arg(tenant_id),sqlc.arg(project_id),sqlc.arg(plan_id),sqlc.arg(revision),1,sqlc.arg(created_by))
RETURNING id;

-- Persist only changed rows, with a lightweight ordered mapping for all rows.
-- Moving a row within its list does not duplicate its previous content.
-- name: RequirementAppendItems :exec
WITH incoming AS (
  SELECT section.key AS kind, entry.value->>'id' AS code, entry.ordinality AS position,
         entry.value->>'name' AS title, entry.value->>'version' AS display_version,
         coalesce(entry.value->>'description','') AS description_md,
         entry.value - ARRAY['id','name','version','description']::text[] AS attributes
  FROM jsonb_each(sqlc.arg(document)::jsonb - 'schemaVersion') AS section(key,value)
  CROSS JOIN LATERAL jsonb_array_elements(section.value) WITH ORDINALITY AS entry(value,ordinality)
), matched AS (
  SELECT i.*,r.revision AS previous_revision
  FROM incoming i
  LEFT JOIN project_requirement_manifest_items m ON m.tenant_id=sqlc.arg(tenant_id)
    AND m.project_id=sqlc.arg(project_id) AND m.plan_id=sqlc.arg(plan_id)
    AND m.revision=sqlc.arg(revision)::bigint-1 AND m.kind=i.kind AND m.item_code=i.code
  LEFT JOIN project_requirement_item_revisions r ON r.tenant_id=m.tenant_id
    AND r.project_id=m.project_id AND r.plan_id=m.plan_id AND r.kind=m.kind
    AND r.item_code=m.item_code AND r.revision=m.item_revision
    AND r.title=i.title AND r.display_version=i.display_version
    AND r.description_md=i.description_md AND r.attributes=i.attributes
), changed AS (
  INSERT INTO project_requirement_item_revisions
    (tenant_id,project_id,plan_id,revision,kind,item_code,title,display_version,description_md,attributes)
  SELECT sqlc.arg(tenant_id),sqlc.arg(project_id),sqlc.arg(plan_id),sqlc.arg(revision),
    kind,code,title,display_version,description_md,attributes
  FROM matched WHERE previous_revision IS NULL
)
INSERT INTO project_requirement_manifest_items
  (tenant_id,project_id,plan_id,revision,kind,item_code,item_revision,position)
SELECT sqlc.arg(tenant_id),sqlc.arg(project_id),sqlc.arg(plan_id),sqlc.arg(revision),
  kind,code,coalesce(previous_revision,sqlc.arg(revision)),position
FROM matched;

-- name: RequirementConfirm :one
INSERT INTO project_requirement_baselines(tenant_id,project_id,plan_id,revision,confirmed_by)
VALUES(sqlc.arg(tenant_id),sqlc.arg(project_id),sqlc.arg(plan_id),sqlc.arg(revision),sqlc.arg(confirmed_by))
RETURNING id;

-- One snapshot covers membership, the draft and all pinned baselines. Use an
-- outer join so an authorized plan with no draft differs from a hidden plan.
-- name: RequirementWorkspace :many
WITH visible AS (
  SELECT pl.tenant_id,pl.project_id,pl.id AS plan_id
  FROM project_plans pl JOIN project_members m ON m.tenant_id=pl.tenant_id AND m.project_id=pl.project_id
  WHERE pl.tenant_id=sqlc.arg(tenant_id) AND pl.project_id=sqlc.arg(project_id)
    AND pl.id=sqlc.arg(plan_id) AND m.account_id=sqlc.arg(account_id)
), snapshots AS (
  SELECT v.tenant_id,v.project_id,v.plan_id,coalesce(max(h.workspace_revision),0)::bigint AS revision
  FROM visible v LEFT JOIN project_requirement_manifests h USING (tenant_id,project_id,plan_id)
  GROUP BY v.tenant_id,v.project_id,v.plan_id
  UNION
  SELECT v.tenant_id,v.project_id,v.plan_id,b.revision
  FROM visible v JOIN project_requirement_baselines b USING (tenant_id,project_id,plan_id)
)
SELECT s.revision::bigint AS revision, b.id AS baseline_id, b.confirmed_by, b.confirmed_at,
       coalesce((
          SELECT jsonb_object_agg(groups.kind,groups.items) FROM (
            SELECT m.kind, jsonb_agg(r.attributes
              || jsonb_build_object('id',r.item_code,'name',r.title,'version',r.display_version)
              || CASE WHEN m.kind='stories' THEN jsonb_build_object('description',r.description_md)
                      ELSE '{}'::jsonb END ORDER BY m.position) AS items
            FROM project_requirement_manifest_items m
            JOIN project_requirement_item_revisions r ON r.tenant_id=m.tenant_id
              AND r.project_id=m.project_id AND r.plan_id=m.plan_id AND r.kind=m.kind
              AND r.item_code=m.item_code AND r.revision=m.item_revision
            WHERE m.tenant_id=s.tenant_id AND m.project_id=s.project_id AND m.plan_id=s.plan_id
              AND m.revision=s.revision
            GROUP BY m.kind
          ) groups
       ),'{}'::jsonb)::jsonb AS sections
FROM snapshots s
LEFT JOIN project_requirement_baselines b USING (tenant_id,project_id,plan_id,revision)
ORDER BY s.revision DESC;
