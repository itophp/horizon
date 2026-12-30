-- name: MailApplicationEnabled :one
SELECT EXISTS(SELECT 1 FROM runtime_installations WHERE tenant_id=$1 AND plugin_id=$2 AND status='enabled')::boolean AS enabled;

-- name: BindApplicationMailbox :one
INSERT INTO mail_application_bindings(tenant_id,owner_installation,purpose,mailbox_id)
SELECT b.tenant_id,b.owner_installation,b.owner_purpose,b.id
FROM mail_mailboxes b
WHERE b.tenant_id=sqlc.arg(tenant_id) AND b.owner_installation=sqlc.arg(owner_installation)
  AND b.owner_purpose=sqlc.arg(purpose) AND b.id=sqlc.arg(mailbox_id) AND b.status='active'
  AND EXISTS(SELECT 1 FROM mail_channels c WHERE c.tenant_id=b.tenant_id AND c.mailbox_id=b.id
    AND c.direction=sqlc.arg(direction) AND c.verification_status='ok')
FOR SHARE OF b
ON CONFLICT (tenant_id,owner_installation,purpose) DO UPDATE SET mailbox_id=excluded.mailbox_id
RETURNING id;

-- name: UnbindApplicationMailbox :one
DELETE FROM mail_application_bindings WHERE tenant_id=$1 AND owner_installation=$2 AND purpose=$3 AND mailbox_id=$4 RETURNING id;
