-- name: ApprovalOwnedInstance :one
SELECT i.*, v.design, v.version, t.template_code, coalesce(dep.name, '')::text AS department_name
FROM approval_instances i
LEFT JOIN identity_departments dep ON dep.tenant_id=i.tenant_id AND dep.id=(i.snapshot->>'departmentId')::bigint
JOIN approval_template_versions v ON v.id=i.version_id AND i.tenant_id=v.tenant_id
JOIN approval_templates t ON t.id=v.template_id AND t.tenant_id=v.tenant_id
WHERE i.tenant_id=$1 AND i.applicant_id=$2 AND i.id=$3;

-- name: ApprovalOwnedInstances :many
SELECT i.id, i.created_at, i.external_no, v.version, t.template_code,
coalesce(v.design->>'title','')::text AS title,
coalesce(v.design->>'groupName','')::text AS group_name,
jsonb_build_object('fields',v.design->'fields','summaryFields',v.design->'summaryFields')::jsonb AS summary_design,
jsonb_build_object('values',i.snapshot->'values','fieldIds',i.snapshot->'fieldIds','vacations',i.snapshot->'vacations',
                   'detail',jsonb_build_object('Form',i.snapshot->'detail'->'Form'))::jsonb AS summary_snapshot,
coalesce(i.snapshot->>'submissionStatus','')::text AS submission_status,
coalesce(i.snapshot->'detail'->>'businessStatus','other')::text AS business_status,
coalesce(i.snapshot->>'syncStatus','pending')::text AS sync_status
FROM approval_instances i
JOIN approval_template_versions v ON v.id=i.version_id AND i.tenant_id=v.tenant_id
JOIN approval_templates t ON t.id=v.template_id AND t.tenant_id=v.tenant_id
WHERE i.tenant_id=$1 AND i.applicant_id=$2
ORDER BY i.created_at DESC, i.id;

-- name: ApprovalInstanceFiles :many
SELECT a.id,a.source_ref,a.file_id,f.name,(f.deleted_at IS NULL AND f.purged_at IS NULL) AS available
FROM approval_attachments a
JOIN approval_instances i ON a.tenant_id=i.tenant_id AND i.id=a.instance_id
JOIN gov_files f ON f.tenant_id=a.tenant_id AND f.id=a.file_id AND f.owner_id=i.applicant_id AND f.purpose='approval_attachment'
WHERE i.tenant_id=$1 AND i.applicant_id=$2 AND i.id=$3 ORDER BY a.id;

-- name: ApprovalQueueSync :execrows
INSERT INTO approval_inbox(tenant_id, connection_key, event_key, payload)
VALUES ($1,$2,$3,$4)
ON CONFLICT(tenant_id,connection_key,event_key) DO NOTHING;

-- name: ApprovalPendingSync :many
-- A notification can arrive before the acceptance transaction commits.
-- Keep it unclaimed until an instance on exactly this connection matches.
SELECT DISTINCT i.id
FROM approval_instances i JOIN approval_inbox b
ON b.tenant_id=i.tenant_id AND b.connection_key=i.connection_key AND b.payload->>'number'=i.external_no
WHERE i.tenant_id=$1 AND b.processed_at IS NULL
AND EXISTS (SELECT 1 FROM runtime_installations r WHERE r.tenant_id=i.tenant_id AND r.plugin_id='builtin:approval' AND r.status IN ('enabled','disabled'))
AND (i.snapshot->>'retryAt' IS NULL OR (i.snapshot->>'retryAt')::timestamptz<=now())
ORDER BY i.id LIMIT 50;

-- name: ApprovalSyncTarget :one
SELECT i.id,i.applicant_id,i.connection_key,i.external_no,i.snapshot,
(SELECT coalesce(max(b.id),0)::bigint FROM approval_inbox b WHERE b.tenant_id=i.tenant_id AND b.connection_key=i.connection_key
AND b.payload->>'number'=i.external_no AND b.processed_at IS NULL) AS pending
FROM approval_instances i WHERE i.tenant_id=$1 AND i.id=$2 AND i.external_no IS NOT NULL;

-- name: ApprovalLockTarget :one
SELECT * FROM approval_instances WHERE tenant_id=$1 AND id=$2 FOR UPDATE;

-- name: ApprovalPersistSync :execrows
UPDATE approval_instances SET snapshot=snapshot || sqlc.arg(patch)::jsonb WHERE tenant_id=$1 AND id=$2;

-- name: ApprovalFinishSync :exec
UPDATE approval_inbox SET processed_at=now() WHERE tenant_id=$1 AND connection_key=$2
AND payload->>'number'=sqlc.arg(number)::text AND id<=sqlc.arg(last_id) AND processed_at IS NULL;

-- name: ApprovalCompensationTargets :many
SELECT id,connection_key,external_no FROM approval_instances
WHERE tenant_id=$1 AND external_no IS NOT NULL AND id>sqlc.arg(cursor_id)
AND snapshot->>'submissionStatus'='accepted'
AND (snapshot->>'retryAt' IS NULL OR (snapshot->>'retryAt')::timestamptz<=now())
AND (snapshot->'detail'->>'syncedAt' IS NULL OR snapshot->'detail'->>'businessStatus'='pending')
ORDER BY id LIMIT 50;

-- name: ApprovalScanConnections :many
SELECT i.connection_key, min(i.created_at)::timestamptz AS oldest, b.payload
FROM approval_instances i
JOIN runtime_installations r ON r.tenant_id=i.tenant_id AND r.plugin_id='builtin:approval' AND r.status IN ('enabled','disabled')
LEFT JOIN approval_inbox b ON b.tenant_id=i.tenant_id AND b.connection_key=i.connection_key AND b.event_key='scan-position'
WHERE i.tenant_id=$1 AND i.external_no IS NOT NULL AND i.snapshot->>'submissionStatus'='accepted'
GROUP BY i.connection_key, b.payload ORDER BY i.connection_key;

-- name: ApprovalSaveScan :execrows
INSERT INTO approval_inbox(tenant_id,connection_key,event_key,payload,processed_at)
VALUES ($1,$2,'scan-position',$3,now())
ON CONFLICT(tenant_id,connection_key,event_key) DO UPDATE SET payload=excluded.payload,processed_at=now()
WHERE approval_inbox.payload=sqlc.arg(previous)::jsonb;

-- name: ApprovalScanQueue :exec
INSERT INTO approval_inbox(tenant_id,connection_key,event_key,payload)
SELECT i.tenant_id,i.connection_key,'scan:' || sqlc.arg(batch)::text || ':' || i.id,jsonb_build_object('number', i.external_no)
FROM approval_instances i
WHERE i.tenant_id=$1 AND i.connection_key=$2 AND i.external_no=ANY(sqlc.arg(numbers)::text[])
AND snapshot->>'submissionStatus'='accepted'
ON CONFLICT(tenant_id,connection_key,event_key) DO NOTHING;
