-- name: SharedMailboxCreate :one
INSERT INTO mail_mailboxes(tenant_id,created_by,name,email_address,owner_installation,owner_purpose)
VALUES(sqlc.arg(tenant_id),sqlc.arg(created_by)::bigint,sqlc.arg(name),sqlc.arg(email_address),sqlc.arg(owner_installation),sqlc.arg(owner_purpose)) RETURNING id;

-- name: MailboxOptions :many
SELECT b.id,b.name,b.email_address,b.status,b.default_send,
       (b.owner_account_id IS NULL AND b.owner_installation='')::boolean AS shared,
       (b.owner_account_id IS NOT NULL OR COALESCE(a.can_read,false))::boolean AS can_read,
       (b.owner_account_id IS NOT NULL OR COALESCE(a.can_read_sent,false) OR COALESCE(a.can_send,false))::boolean AS can_read_sent,
       (b.owner_account_id IS NOT NULL OR COALESCE(a.can_download,false))::boolean AS can_download,
       (b.status='active' AND (b.owner_account_id IS NOT NULL OR COALESCE(a.can_send,false))
        AND EXISTS (SELECT 1 FROM mail_channels c WHERE c.tenant_id=b.tenant_id AND c.mailbox_id=b.id AND c.direction='send'))::boolean AS can_send
FROM mail_mailboxes b LEFT JOIN mail_mailbox_members a
 ON a.tenant_id=b.tenant_id AND a.mailbox_id=b.id AND a.account_id=sqlc.arg(account_id)::bigint
WHERE b.tenant_id=sqlc.arg(tenant_id)
  AND (b.owner_account_id=sqlc.arg(account_id) OR (b.owner_account_id IS NULL AND b.owner_installation='' AND a.account_id IS NOT NULL))
  AND (strpos(lower(b.name),lower(sqlc.arg(query)::text))>0 OR strpos(lower(b.email_address),lower(sqlc.arg(query)))>0)
ORDER BY b.default_send DESC,shared,b.id DESC;

-- name: SharedMemberSearch :many
SELECT account_id,username FROM iam_active_account_subjects
WHERE tenant_id=sqlc.arg(tenant_id) AND strpos(lower(username),lower(sqlc.arg(query)::text))>0
ORDER BY username,account_id LIMIT 50;

-- name: SharedMembers :many
SELECT m.account_id,a.username,m.can_read,m.can_download,m.can_send,m.can_read_sent
FROM mail_mailbox_members m
JOIN mail_mailboxes b ON b.tenant_id=m.tenant_id AND b.id=m.mailbox_id AND b.owner_account_id IS NULL AND b.owner_installation=''
JOIN iam_accounts a ON a.tenant_id=m.tenant_id AND a.id=m.account_id
WHERE m.tenant_id=$1 AND m.mailbox_id=$2
ORDER BY a.username,m.account_id;

-- name: SharedMemberSet :one
INSERT INTO mail_mailbox_members(tenant_id,mailbox_id,account_id,can_read,can_download,can_send,can_read_sent)
SELECT b.tenant_id,b.id,a.account_id,sqlc.arg(can_read)::boolean,sqlc.arg(can_download)::boolean,
       sqlc.arg(can_send)::boolean,sqlc.arg(can_read_sent)::boolean
FROM mail_mailboxes b JOIN iam_active_account_subjects a ON a.tenant_id=b.tenant_id
WHERE b.tenant_id=sqlc.arg(tenant_id) AND b.id=sqlc.arg(mailbox_id) AND b.owner_account_id IS NULL AND b.owner_installation=''
 AND a.account_id=sqlc.arg(account_id)::bigint
ON CONFLICT (tenant_id,mailbox_id,account_id) DO UPDATE
 SET can_read=excluded.can_read,can_download=excluded.can_download,can_send=excluded.can_send,can_read_sent=excluded.can_read_sent
RETURNING id;

-- name: SharedMemberRemove :one
DELETE FROM mail_mailbox_members a USING mail_mailboxes b
WHERE a.tenant_id=$1 AND a.mailbox_id=$2 AND a.account_id=$3
 AND a.tenant_id=b.tenant_id AND a.mailbox_id=b.id AND b.owner_account_id IS NULL AND b.owner_installation=''
RETURNING a.id;

-- name: LockSharedMailbox :one
SELECT id FROM mail_mailboxes WHERE tenant_id=$1 AND id=$2 AND owner_account_id IS NULL AND owner_installation=$3 AND owner_purpose=$4 FOR UPDATE;

-- name: InvalidateSharedMailbox :exec
UPDATE mail_mailboxes b SET status='unverified',revision=revision+1,updated_at=now()
WHERE b.tenant_id=$1 AND b.id=$2 AND b.owner_account_id IS NULL AND b.owner_installation=$3 AND b.owner_purpose=$4 AND b.status='active'
  AND EXISTS (SELECT 1 FROM mail_channels c WHERE c.tenant_id=b.tenant_id AND c.mailbox_id=b.id
              AND c.verification_status <> 'ok' AND sqlc.arg(channel_mode)::text IN ('','both',c.direction));
