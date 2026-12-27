-- name: GovNotificationAudience :many
SELECT kind,target_id,name,count(DISTINCT account_id)::integer AS recipients FROM gov_notification_targets
WHERE tenant_id=sqlc.arg(tenant_id)
GROUP BY kind,target_id,name
HAVING CASE WHEN kind='account' THEN bool_or(sqlc.arg(all_data)::boolean OR account_id=sqlc.arg(own_id)::bigint OR organization_id=ANY(sqlc.arg(org_ids)::bigint[]) OR department_id=ANY(sqlc.arg(dept_ids)::bigint[]))
ELSE bool_and(sqlc.arg(all_data)::boolean OR account_id=sqlc.arg(own_id)::bigint OR organization_id=ANY(sqlc.arg(org_ids)::bigint[]) OR department_id=ANY(sqlc.arg(dept_ids)::bigint[])) END
ORDER BY kind,name,target_id LIMIT 20000;

-- name: GovAnnouncementRecipients :many
SELECT DISTINCT ON(account_id) account_id,department_id FROM gov_notification_targets
WHERE tenant_id=sqlc.arg(tenant_id) AND kind||':'||target_id::text=ANY(sqlc.arg(target_keys)::text[])
AND (sqlc.arg(all_data)::boolean OR account_id=sqlc.arg(own_id)::bigint OR organization_id=ANY(sqlc.arg(org_ids)::bigint[]) OR department_id=ANY(sqlc.arg(dept_ids)::bigint[]))
ORDER BY account_id,department_id LIMIT 10001;

-- name: GovCreateAnnouncement :one
INSERT INTO gov_announcements(tenant_id,sender_id,department_id,client_key,payload_hash,title,markdown,targets,email,recipient_count)
VALUES(sqlc.arg(tenant_id),sqlc.arg(sender_id),NULLIF(sqlc.arg(department_id)::bigint,0),sqlc.arg(client_key),sqlc.arg(payload_hash),
    sqlc.arg(title),sqlc.arg(markdown),sqlc.arg(targets),sqlc.arg(email),sqlc.arg(recipient_count))
ON CONFLICT(tenant_id,sender_id,client_key) DO UPDATE SET client_key=EXCLUDED.client_key
RETURNING id,payload_hash,title,markdown,recipient_count,created_at,COALESCE(department_id,0)::bigint AS department_id,(xmax=0)::boolean AS inserted;

-- name: GovSentAnnouncements :many
SELECT id,title,markdown,recipient_count,created_at FROM gov_announcements
WHERE tenant_id=sqlc.arg(tenant_id) AND sender_id=sqlc.arg(sender_id)
    AND department_id IS NOT DISTINCT FROM NULLIF(sqlc.arg(department_id)::bigint,0)
ORDER BY id DESC LIMIT 500;

-- name: GovBindAnnouncementFile :one
INSERT INTO gov_announcement_files(tenant_id,announcement_id,file_id) SELECT f.tenant_id,$2,f.id FROM gov_files f WHERE f.tenant_id=$1 AND f.id=$3 AND f.owner_id=$4 AND f.purpose='attachment' AND f.deleted_at IS NULL ON CONFLICT(tenant_id,announcement_id,file_id) DO UPDATE SET file_id=EXCLUDED.file_id RETURNING file_id;

-- name: GovAnnouncementPreferences :many
SELECT scope_key,value_json FROM gov_values
WHERE tenant_id=sqlc.arg(tenant_id) AND config_key='notifications.inApp'
  AND scope_key=ANY(sqlc.arg(scopes)::text[]);

-- name: GovAddAnnouncementMessages :exec
-- The three arrays come from the same ordered, authorized recipient list.
-- Only two variants of the announcement body cross the wire.
WITH recipients AS (
    SELECT unnest(sqlc.arg(accounts)::bigint[]) AS account_id,
           unnest(sqlc.arg(departments)::bigint[]) AS department_id,
           unnest(sqlc.arg(enabled)::boolean[]) AS in_app
), messages AS (
    INSERT INTO gov_notifications(tenant_id,announcement_id,recipient_id,department_id,payload)
    SELECT sqlc.arg(tenant_id)::text,sqlc.arg(announcement_id)::bigint,r.account_id,r.department_id,
           CASE WHEN r.in_app THEN sqlc.arg(visible)::jsonb ELSE sqlc.arg(muted)::jsonb END
    FROM recipients r ORDER BY r.account_id
    ON CONFLICT(tenant_id,announcement_id,recipient_id) DO UPDATE SET announcement_id=EXCLUDED.announcement_id
    RETURNING tenant_id,id,recipient_id
)
INSERT INTO gov_deliveries(tenant_id,message_id,channel,status,error_code)
SELECT m.tenant_id,m.id,c.channel,
       CASE WHEN c.channel='smtp' THEN 'pending' WHEN r.in_app THEN 'sent' ELSE 'skipped' END,
       CASE WHEN c.channel='in_app' AND NOT r.in_app THEN 'preference_disabled' ELSE '' END
FROM messages m JOIN recipients r ON r.account_id=m.recipient_id
CROSS JOIN (VALUES ('in_app'),('smtp')) c(channel)
WHERE c.channel='in_app' OR sqlc.arg(email)::boolean
ORDER BY m.id,c.channel
ON CONFLICT DO NOTHING;

-- name: GovNotificationFile :one
SELECT f.id,f.owner_id,f.organization_id,COALESCE(f.department_id,0)::bigint AS department_id,f.storage_profile_id,f.storage_key,f.name,f.mime,f.size,f.purpose,f.sha256,f.created_at
FROM gov_notifications n JOIN gov_announcement_files b ON b.tenant_id=n.tenant_id AND b.announcement_id=n.announcement_id
JOIN gov_files f ON f.tenant_id=b.tenant_id AND f.id=b.file_id
JOIN gov_notification_members m ON m.tenant_id=n.tenant_id AND m.account_id=n.recipient_id AND m.department_id=n.department_id
WHERE n.tenant_id=$1 AND n.id=$2 AND n.recipient_id=$3 AND f.id=$4 AND f.deleted_at IS NULL;

-- name: GovAnnouncementFiles :many
SELECT b.announcement_id,f.id,f.name,f.mime FROM gov_announcement_files b
JOIN gov_files f ON f.tenant_id=b.tenant_id AND f.id=b.file_id
WHERE b.tenant_id=sqlc.arg(tenant_id) AND b.announcement_id=ANY(sqlc.arg(announcements)::bigint[])
  AND f.deleted_at IS NULL
ORDER BY b.announcement_id,f.id;

-- name: GovLockAttachment :exec
SELECT pg_advisory_xact_lock(hashtextextended(sqlc.arg(tenant_id)::text||':file:'||sqlc.arg(file_id)::bigint::text,0));

-- name: GovInboxMessage :one
SELECT n.id,n.payload,n.read_at,n.created_at FROM gov_notifications n WHERE n.tenant_id=$1 AND n.recipient_id=$2 AND n.id=$3
AND (n.department_id = sqlc.arg(department_id)::bigint
    OR (n.department_id IS NULL AND sqlc.arg(tenant_base)::boolean) OR (n.announcement_id IS NOT NULL AND EXISTS(SELECT 1 FROM gov_notification_members m WHERE m.tenant_id=n.tenant_id AND m.account_id=n.recipient_id AND m.department_id=n.department_id)))
AND (COALESCE(n.payload->>'event','') <> 'requested' OR sqlc.arg(can_review)::boolean);
