-- name: ApprovalReceivedInstances :many
-- The list and the direct lookup share the same scope. Only a verified detail
-- can grant access. A planned step or a planned copy never qualifies.
SELECT i.id, i.created_at, i.external_no, i.applicant_id, v.version, t.template_code,
       p.full_name::text AS applicant_name, p.username::text AS applicant_code,
       coalesce(v.design->>'title','')::text AS title,
       coalesce(v.design->>'groupName','')::text AS group_name,
       jsonb_build_object('fields',v.design->'fields','summaryFields',v.design->'summaryFields')::jsonb AS summary_design,
       jsonb_build_object('values',i.snapshot->'values','fieldIds',i.snapshot->'fieldIds','vacations',i.snapshot->'vacations',
                          'detail',jsonb_build_object('Form',i.snapshot->'detail'->'Form'))::jsonb AS summary_snapshot,
       (i.snapshot->>'syncStatus')::text AS sync_status,
       (i.snapshot->'detail'->>'businessStatus')::text AS business_status,
       (i.snapshot->'detail'->>'syncedAt')::text AS synced_at,
       (i.snapshot->'inboxSeen')::jsonb AS inbox_seen,
       (i.snapshot->'detail'->'nodes')::jsonb AS nodes
FROM approval_instances i
JOIN approval_template_versions v ON v.tenant_id=i.tenant_id AND v.id=i.version_id
JOIN approval_templates t ON t.tenant_id=v.tenant_id AND t.id=v.template_id
JOIN account_profile_directory p ON p.tenant_id=i.tenant_id AND p.id=i.applicant_id
WHERE i.tenant_id=sqlc.arg(tenant_id)
  AND (sqlc.narg(instance_id)::text IS NULL OR i.id=sqlc.narg(instance_id))
  AND i.external_no IS NOT NULL AND i.snapshot->>'submissionStatus'='accepted'
  AND i.snapshot->'detail'->>'syncedAt'<>''
  AND CASE sqlc.arg(box)::text
    WHEN 'pending' THEN i.snapshot->'detail'->>'businessStatus'='pending'
        AND jsonb_path_exists(i.snapshot,
          '$.detail.nodes[*] ? (@.mode != "any" || !exists(@.participants[*] ? (@.status == "approved"))).participants[*] ? (@.accountId == $me && @.status == "pending")',
          jsonb_build_object('me',sqlc.arg(actor_id)::bigint))
    WHEN 'processed' THEN jsonb_path_exists(i.snapshot,
          '$.detail.nodes[*].participants[*] ? (@.accountId == $me && (@.status == "approved" || @.status == "rejected" || @.status == "transferred"))',
          jsonb_build_object('me',sqlc.arg(actor_id)::bigint))
    WHEN 'cc' THEN i.snapshot->'detail'->>'businessStatus' IN ('approved','paid')
        AND i.snapshot->'detail'->'ccAccountIds' @> jsonb_build_array(sqlc.arg(actor_id)::bigint)
    ELSE false
  END
  AND (sqlc.arg(applicant_id)::bigint=0 OR i.applicant_id=sqlc.arg(applicant_id))
  AND strpos(lower(p.full_name || ' ' || p.username), lower(sqlc.arg(applicant_search)::text))>0
ORDER BY i.created_at DESC, i.id;
