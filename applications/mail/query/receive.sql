-- name: ReceiveDue :one
SELECT m.id AS mailbox_id, m.tenant_id, COALESCE(m.owner_account_id,0)::bigint AS owner_account_id,
       COALESCE(m.created_by,0)::bigint AS created_by, m.owner_installation, m.owner_purpose, c.id AS channel_id,
       c.protocol, c.host, c.port, c.tls_mode, c.username, c.imap_uid_validity, c.imap_last_uid,
       cr.ciphertext, cr.version
FROM mail_channels c JOIN mail_mailboxes m ON m.tenant_id=c.tenant_id AND m.id=c.mailbox_id
LEFT JOIN iam_accounts a ON a.tenant_id=m.tenant_id AND a.id=m.owner_account_id
JOIN mail_credentials cr ON cr.tenant_id=c.tenant_id AND cr.id=c.credential_id
WHERE c.tenant_id=$1 AND c.id=$2 AND c.protocol=$3 AND c.direction='receive'
  AND (m.owner_account_id IS NULL OR a.id IS NOT NULL)
  AND m.status='active' AND (c.next_sync_at IS NULL OR c.next_sync_at<=now())
  AND (c.lease_until IS NULL OR c.lease_until<now())
  AND (m.owner_installation='' OR (c.verification_status='ok' AND EXISTS (
    SELECT 1 FROM mail_application_bindings x
    WHERE x.tenant_id=m.tenant_id AND x.mailbox_id=m.id
      AND x.owner_installation=m.owner_installation AND x.purpose=m.owner_purpose FOR SHARE OF x
  )))
FOR UPDATE OF c FOR SHARE OF m;

-- name: ReceiveDueIDs :many
SELECT c.id, c.protocol, c.next_sync_at FROM mail_channels c JOIN mail_mailboxes m ON m.tenant_id=c.tenant_id AND m.id=c.mailbox_id
WHERE c.tenant_id=$1 AND c.direction='receive' AND c.protocol IN ('pop3', 'imap') AND m.status='active'
  AND (c.next_sync_at IS NULL OR c.next_sync_at<=now())
  AND (c.lease_until IS NULL OR c.lease_until<now())
  AND (m.owner_installation='' OR (c.verification_status='ok' AND EXISTS (
    SELECT 1 FROM mail_application_bindings x
    JOIN jsonb_to_recordset(sqlc.arg(receivers)::jsonb) AS r(installation text, purpose text, platform boolean)
      ON r.installation=x.owner_installation AND r.purpose=x.purpose
    WHERE x.tenant_id=m.tenant_id AND x.mailbox_id=m.id
      AND x.owner_installation=m.owner_installation AND x.purpose=m.owner_purpose
      AND (r.platform OR EXISTS (
        SELECT 1 FROM runtime_installations i
        WHERE i.tenant_id=x.tenant_id AND i.plugin_id=x.owner_installation AND i.status='enabled'
      ))
  )))
-- Resume after the last selected row and wrap, even when an entire
-- batch failed and the original due times were rolled back.
ORDER BY (COALESCE(c.next_sync_at,'-infinity'::timestamptz),c.id)
           <= (COALESCE(sqlc.narg(after_sync_at)::timestamptz,'-infinity'::timestamptz),sqlc.arg(after_channel_id)::bigint),
         c.next_sync_at NULLS FIRST,c.id LIMIT 20;

-- name: PendingPOP3UIDs :many
SELECT pending.uid::text
FROM unnest(sqlc.arg(uids)::text[]) WITH ORDINALITY AS pending(uid, position)
WHERE NOT EXISTS (
  SELECT 1 FROM mail_messages m
  WHERE m.tenant_id=sqlc.arg(tenant_id) AND m.mailbox_id=sqlc.arg(mailbox_id)
    AND m.direction='inbound' AND m.provider_uid=pending.uid
)
ORDER BY pending.position LIMIT sqlc.arg(max_rows);

-- name: ReceiveSettingsUpdate :exec
UPDATE mail_channels c SET protocol=sqlc.arg(protocol), host=sqlc.arg(host), port=sqlc.arg(port),
  tls_mode=sqlc.arg(tls_mode), username=sqlc.arg(username), verification_status='unknown',
  last_error_code='', last_verified_at=NULL, updated_at=now(), next_sync_at=NULL,
  imap_uid_validity=0, imap_last_uid=0
FROM mail_mailboxes m
WHERE c.tenant_id=m.tenant_id AND c.mailbox_id=m.id AND m.owner_installation=sqlc.arg(owner_installation)::text AND m.owner_purpose=sqlc.arg(owner_purpose)::text AND m.owner_account_id IS NOT DISTINCT FROM (CASE WHEN sqlc.arg(shared)::boolean THEN NULL ELSE sqlc.arg(owner_account_id)::bigint END)
  AND c.tenant_id=sqlc.arg(tenant_id) AND c.mailbox_id=sqlc.arg(mailbox_id) AND c.direction='receive'
  AND (c.protocol, c.host, c.port, c.tls_mode, c.username) IS DISTINCT FROM
      (sqlc.arg(protocol), sqlc.arg(host), sqlc.arg(port), sqlc.arg(tls_mode), sqlc.arg(username));

-- name: IMAPCursorSave :exec
UPDATE mail_channels SET imap_uid_validity=$1, imap_last_uid=$2
WHERE tenant_id=$3 AND id=$4 AND direction='receive' AND protocol='imap';
