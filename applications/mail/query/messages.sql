-- name: UnreadInboxCount :one
SELECT count(*)::bigint
FROM mail_messages m
JOIN mail_message_access a ON a.tenant_id=m.tenant_id AND a.message_id=m.id
WHERE m.tenant_id=sqlc.arg(tenant_id) AND a.account_id=sqlc.arg(account_id)::bigint
  AND a.owner_installation=sqlc.arg(owner_installation)::text AND a.owner_purpose=sqlc.arg(owner_purpose)::text
  AND (NOT a.shared OR a.owner_installation<>'' OR (sqlc.arg(shared_allowed)::boolean AND sqlc.arg(mailbox_id)::bigint<>0))
  AND (sqlc.arg(mailbox_id)::bigint=0 OR m.mailbox_id=sqlc.arg(mailbox_id))
  AND m.folder='inbox' AND a.read_at IS NULL;
