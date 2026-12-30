-- A disabled binding is still a binding. Keep its identity in the queue so
-- the delivery cannot silently switch to a different sender.
-- name: ApplicationMailSender :one
SELECT m.id, m.email_address
FROM mail_application_bindings b
JOIN mail_mailboxes m ON m.tenant_id=b.tenant_id AND m.id=b.mailbox_id
    AND m.owner_installation=b.owner_installation AND m.owner_purpose=b.purpose
WHERE b.tenant_id=$1 AND b.owner_installation=$2 AND b.purpose=$3;

-- name: ApplicationMailEndpoint :one
SELECT c.host, c.port, c.tls_mode, c.username, cr.ciphertext, cr.version
FROM mail_application_bindings b
JOIN mail_mailboxes m ON m.tenant_id=b.tenant_id AND m.id=b.mailbox_id
    AND m.owner_installation=b.owner_installation AND m.owner_purpose=b.purpose
JOIN mail_channels c ON c.tenant_id=m.tenant_id AND c.mailbox_id=m.id
    AND c.direction='send' AND c.protocol='smtp' AND c.verification_status='ok'
JOIN mail_credentials cr ON cr.tenant_id=m.tenant_id AND cr.mailbox_id=m.id
    AND cr.id=c.credential_id AND cr.purpose='smtp'
WHERE b.tenant_id=$1 AND b.owner_installation=$2 AND b.purpose=$3
    AND m.id=$4 AND m.email_address=$5 AND m.status='active'
FOR SHARE OF b,m,c,cr;
