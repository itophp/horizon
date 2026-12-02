-- name: UnreadInboxCount :one
SELECT count(*)::bigint
FROM mail_messages
WHERE tenant_id = $1
  AND owner_account_id = $2
  AND folder = 'inbox'
  AND read_at IS NULL;
