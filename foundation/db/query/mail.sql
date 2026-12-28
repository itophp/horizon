-- name: MailMailboxCreate :one
INSERT INTO mail_mailboxes(tenant_id,owner_account_id,name,email_address,default_send)
VALUES($1,sqlc.arg(owner_account_id)::bigint,$2,$3,$4) RETURNING id;

-- name: MailTenants :many
SELECT DISTINCT tenant_id FROM mail_mailboxes ORDER BY tenant_id;

-- name: MailMailboxUpdate :execrows
UPDATE mail_mailboxes SET name=$1,email_address=$2,default_send=$3,updated_at=now(),revision=revision+1
WHERE tenant_id=$4 AND id=$5 AND owner_installation=sqlc.arg(owner_installation)::text AND owner_purpose=sqlc.arg(owner_purpose)::text AND owner_account_id IS NOT DISTINCT FROM (CASE WHEN sqlc.arg(shared)::boolean THEN NULL ELSE sqlc.arg(owner_account_id)::bigint END) AND revision=$6 AND (NOT sqlc.arg(shared) OR email_address=$2);

-- name: MailMailboxStatusUpdate :execrows
UPDATE mail_mailboxes SET status=$1,updated_at=now(),revision=revision+1
WHERE mail_mailboxes.tenant_id=$2 AND mail_mailboxes.id=$3 AND mail_mailboxes.owner_installation=sqlc.arg(owner_installation)::text AND owner_purpose=sqlc.arg(owner_purpose)::text AND owner_account_id IS NOT DISTINCT FROM (CASE WHEN sqlc.arg(shared)::boolean THEN NULL ELSE sqlc.arg(owner_account_id)::bigint END) AND status=ANY(sqlc.arg(statuses)::text[])
 AND (NOT sqlc.arg(shared) OR $1 <> 'active' OR NOT EXISTS (
   SELECT 1 FROM mail_channels c WHERE c.tenant_id=mail_mailboxes.tenant_id
    AND c.mailbox_id=mail_mailboxes.id AND c.verification_status <> 'ok'
    AND sqlc.arg(channel_mode)::text IN ('','both',c.direction)
 ));

-- name: MailMailboxDefaultClear :execrows
UPDATE mail_mailboxes SET default_send=false,updated_at=now(),revision=revision+1
WHERE tenant_id=$1 AND owner_account_id=sqlc.arg(owner_account_id)::bigint AND default_send;

-- name: MailMailboxList :many
SELECT id,name,email_address,default_send,status,revision,created_at,updated_at,
 EXISTS(SELECT 1 FROM mail_application_bindings x WHERE x.tenant_id=mail_mailboxes.tenant_id
         AND x.mailbox_id=mail_mailboxes.id)::boolean AS bound
FROM mail_mailboxes WHERE mail_mailboxes.tenant_id=$1 AND mail_mailboxes.owner_installation=sqlc.arg(owner_installation)::text AND owner_purpose=sqlc.arg(owner_purpose)::text AND owner_account_id IS NOT DISTINCT FROM (CASE WHEN sqlc.arg(shared)::boolean THEN NULL ELSE sqlc.arg(owner_account_id)::bigint END)
 AND NOT EXISTS (
   SELECT 1 FROM jsonb_to_recordset(sqlc.arg(filters)::jsonb) AS f(key text, condition text, value text)
   WHERE (CASE
     WHEN f.key='status' THEN (status = f.value) = (f.condition = 'eq')
     WHEN f.condition='eq' THEN name = f.value
     WHEN f.condition='ne' THEN name <> f.value
     WHEN f.condition='contains' THEN strpos(lower(name), lower(f.value)) > 0
     WHEN f.condition='notContains' THEN strpos(lower(name), lower(f.value)) = 0
   END) IS NOT TRUE
 )
ORDER BY default_send DESC,id DESC LIMIT 100;

-- name: MailMailboxGet :one
SELECT id,name,email_address,default_send,status,revision,created_at,updated_at,false::boolean AS bound
FROM mail_mailboxes WHERE tenant_id=$1 AND id=$2 AND owner_account_id=sqlc.arg(owner_account_id)::bigint;

-- name: MailCredentialCreate :one
INSERT INTO mail_credentials(tenant_id,mailbox_id,purpose,ciphertext,fingerprint)
VALUES($1,$2,$3,$4,$5) RETURNING id,version,fingerprint,rotated_at;

-- name: MailCredentialReplace :execrows
UPDATE mail_credentials SET ciphertext=$1,fingerprint=$2,version=version+1,rotated_at=now()
WHERE tenant_id=$3 AND mailbox_id=$4 AND purpose=$5 AND version=$6;

-- name: MailChannelCreate :execrows
INSERT INTO mail_channels(tenant_id,mailbox_id,direction,protocol,host,port,tls_mode,username,credential_id)
VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9)
ON CONFLICT (tenant_id,mailbox_id,direction) DO UPDATE SET
 protocol=EXCLUDED.protocol,host=EXCLUDED.host,port=EXCLUDED.port,tls_mode=EXCLUDED.tls_mode,
 username=EXCLUDED.username,credential_id=EXCLUDED.credential_id,verification_status='unknown',
 last_error_code='',last_verified_at=NULL,updated_at=now();

-- name: MailChannelsList :many
SELECT c.id,c.direction,c.protocol,c.host,c.port,c.tls_mode,c.username,c.verification_status,
 c.last_error_code,c.last_verified_at,c.next_sync_at,
 cr.id AS credential_id,cr.ciphertext,cr.version,cr.fingerprint
FROM mail_channels c JOIN mail_credentials cr ON cr.tenant_id=c.tenant_id AND cr.id=c.credential_id
JOIN mail_mailboxes m ON m.tenant_id=c.tenant_id AND m.id=c.mailbox_id
WHERE c.tenant_id=$1 AND c.mailbox_id=$2 AND m.owner_installation=sqlc.arg(owner_installation)::text AND m.owner_purpose=sqlc.arg(owner_purpose)::text AND m.owner_account_id IS NOT DISTINCT FROM (CASE WHEN sqlc.arg(shared)::boolean THEN NULL ELSE sqlc.arg(owner_account_id)::bigint END)
 AND sqlc.arg(channel_mode)::text IN ('','both',c.direction) ORDER BY c.direction;

-- name: MailChannelSendGet :one
SELECT m.id AS mailbox_id, m.email_address, COALESCE(m.owner_account_id,0)::bigint AS owner_account_id
FROM mail_mailboxes m
JOIN mail_channels c ON c.tenant_id=m.tenant_id AND c.mailbox_id=m.id AND c.direction='send'
WHERE m.tenant_id=sqlc.arg(tenant_id) AND m.id=sqlc.arg(id) AND m.status='active' AND m.owner_installation=''
  AND (m.owner_account_id=sqlc.arg(account_id)::bigint OR (
    sqlc.arg(shared_allowed)::boolean AND m.owner_account_id IS NULL AND EXISTS (
      SELECT 1 FROM mail_mailbox_members a
      WHERE a.tenant_id=m.tenant_id AND a.mailbox_id=m.id AND a.account_id=sqlc.arg(account_id)
        AND a.can_send FOR SHARE OF a
    )
  ))
FOR SHARE OF m;

-- name: MailApplicationSendGet :one
SELECT m.id AS mailbox_id, m.email_address, m.name
FROM mail_application_bindings x
JOIN mail_mailboxes m ON m.tenant_id=x.tenant_id AND m.id=x.mailbox_id
  AND m.owner_installation=x.owner_installation AND m.owner_purpose=x.purpose
JOIN mail_channels c ON c.tenant_id=m.tenant_id AND c.mailbox_id=m.id
WHERE x.tenant_id=sqlc.arg(tenant_id) AND x.owner_installation=sqlc.arg(owner_installation)::text
  AND x.purpose=sqlc.arg(owner_purpose)::text AND m.owner_installation<>'' AND m.status='active'
  AND (sqlc.arg(mailbox_id)::bigint=0 OR m.id=sqlc.arg(mailbox_id))
  AND c.direction='send' AND c.protocol='smtp' AND c.verification_status='ok'
FOR SHARE OF x,m,c;

-- name: MailChannelVerificationUpdate :execrows
UPDATE mail_channels SET verification_status=$1,last_error_code=$2,last_verified_at=now(),updated_at=now()
WHERE tenant_id=$3 AND mailbox_id=$4 AND direction=$5;

-- name: MailReceiveDue :many
SELECT m.id AS mailbox_id,m.tenant_id,m.owner_account_id,m.email_address,c.id AS channel_id,
 c.host,c.port,c.username,cr.ciphertext,cr.version
FROM mail_channels c JOIN mail_mailboxes m ON m.tenant_id=c.tenant_id AND m.id=c.mailbox_id
JOIN iam_accounts a ON a.tenant_id=m.tenant_id AND a.id=m.owner_account_id
JOIN mail_credentials cr ON cr.tenant_id=c.tenant_id AND cr.id=c.credential_id
WHERE c.tenant_id=$1 AND c.id=$2 AND c.direction='receive' AND c.protocol='pop3'
 AND m.status='active' AND (c.next_sync_at IS NULL OR c.next_sync_at<=now())
 AND (c.lease_until IS NULL OR c.lease_until<now());

-- name: MailReceiveDueIDs :many
SELECT c.id FROM mail_channels c JOIN mail_mailboxes m ON m.tenant_id=c.tenant_id AND m.id=c.mailbox_id
WHERE c.tenant_id=$1 AND c.direction='receive' AND c.protocol='pop3' AND m.status='active'
 AND (c.next_sync_at IS NULL OR c.next_sync_at<=now())
 AND (c.lease_until IS NULL OR c.lease_until<now())
ORDER BY c.next_sync_at NULLS FIRST,c.id LIMIT 20;

-- name: MailReceiveLease :execrows
UPDATE mail_channels SET lease_owner=$1,lease_until=now()+interval '5 minutes',updated_at=now()
WHERE tenant_id=$2 AND id=$3 AND direction='receive'
 AND (lease_until IS NULL OR lease_until<now());

-- name: MailReceiveRelease :execrows
UPDATE mail_channels SET next_sync_at=$1,lease_until=NULL,lease_owner='',updated_at=now()
WHERE tenant_id=$2 AND id=$3 AND direction='receive';

-- name: MailReceiveFail :execrows
UPDATE mail_channels SET last_error_code=$1,next_sync_at=$2,verification_status='failed',lease_until=NULL,
 lease_owner='',updated_at=now()
WHERE tenant_id=$3 AND id=$4 AND direction='receive';

-- name: MailMessageCreate :one
INSERT INTO mail_messages(tenant_id,mailbox_id,owner_account_id,direction,folder,provider_uid,
 rfc_message_id,subject,from_address,reply_to,body_text,body_html,snippet,occurred_at)
VALUES(sqlc.arg(tenant_id),sqlc.arg(mailbox_id),NULLIF(sqlc.arg(owner_account_id)::bigint,0),
 sqlc.arg(direction),sqlc.arg(folder),sqlc.arg(provider_uid),sqlc.arg(rfc_message_id),sqlc.arg(subject),
 sqlc.arg(from_address),sqlc.arg(reply_to),sqlc.arg(body_text),sqlc.arg(body_html),sqlc.arg(snippet),sqlc.arg(occurred_at))
ON CONFLICT (tenant_id,mailbox_id,direction,provider_uid)
 DO UPDATE SET updated_at=mail_messages.updated_at
RETURNING id,created_at,(xmax = 0) AS inserted;

-- name: MailMessageList :many
SELECT m.id,m.mailbox_id,m.direction,m.folder,m.subject,m.from_address,m.snippet,m.occurred_at,
       (a.read_at IS NOT NULL)::boolean AS is_read,m.created_at
FROM mail_messages m
JOIN mail_message_access a ON a.tenant_id=m.tenant_id AND a.message_id=m.id
WHERE m.tenant_id=sqlc.arg(tenant_id) AND a.account_id=sqlc.arg(account_id)::bigint
 AND a.owner_installation=sqlc.arg(owner_installation)::text AND a.owner_purpose=sqlc.arg(owner_purpose)::text
 AND m.folder=sqlc.arg(folder)::text
 AND (NOT a.shared OR a.owner_installation<>'' OR (sqlc.arg(shared_allowed)::boolean AND sqlc.arg(mailbox_id)::bigint<>0))
 AND (sqlc.arg(mailbox_id)::bigint=0 OR m.mailbox_id=sqlc.arg(mailbox_id))
 AND NOT EXISTS (
  SELECT 1
  FROM jsonb_to_recordset(sqlc.arg(filters)::jsonb) AS f(key text, condition text, value jsonb)
  CROSS JOIN LATERAL (SELECT CASE f.key
    WHEN 'from' THEN to_jsonb(from_address)
    WHEN 'read' THEN to_jsonb(a.read_at IS NOT NULL)
  END AS actual) v
  WHERE (CASE f.condition
    WHEN 'eq' THEN v.actual = f.value
    WHEN 'ne' THEN v.actual <> f.value
    WHEN 'contains' THEN strpos(lower(v.actual #>> '{}'), lower(f.value #>> '{}')) > 0
    WHEN 'notContains' THEN strpos(lower(v.actual #>> '{}'), lower(f.value #>> '{}')) = 0
  END) IS NOT TRUE
 )
ORDER BY m.occurred_at DESC LIMIT sqlc.arg(page_size) OFFSET sqlc.arg(page_offset);

-- name: MailMessageCount :one
SELECT count(*)::bigint
FROM mail_messages m
JOIN mail_message_access a ON a.tenant_id=m.tenant_id AND a.message_id=m.id
WHERE m.tenant_id=sqlc.arg(tenant_id) AND a.account_id=sqlc.arg(account_id)::bigint
 AND a.owner_installation=sqlc.arg(owner_installation)::text AND a.owner_purpose=sqlc.arg(owner_purpose)::text
 AND m.folder=sqlc.arg(folder)::text
 AND (NOT a.shared OR a.owner_installation<>'' OR (sqlc.arg(shared_allowed)::boolean AND sqlc.arg(mailbox_id)::bigint<>0))
 AND (sqlc.arg(mailbox_id)::bigint=0 OR m.mailbox_id=sqlc.arg(mailbox_id))
 AND NOT EXISTS (
  SELECT 1
  FROM jsonb_to_recordset(sqlc.arg(filters)::jsonb) AS f(key text, condition text, value jsonb)
  CROSS JOIN LATERAL (SELECT CASE f.key
    WHEN 'from' THEN to_jsonb(from_address)
    WHEN 'read' THEN to_jsonb(a.read_at IS NOT NULL)
  END AS actual) v
  WHERE (CASE f.condition
    WHEN 'eq' THEN v.actual = f.value
    WHEN 'ne' THEN v.actual <> f.value
    WHEN 'contains' THEN strpos(lower(v.actual #>> '{}'), lower(f.value #>> '{}')) > 0
    WHEN 'notContains' THEN strpos(lower(v.actual #>> '{}'), lower(f.value #>> '{}')) = 0
  END) IS NOT TRUE
 );

-- name: MailMessageGet :one
SELECT m.id,m.mailbox_id,m.direction,m.folder,m.provider_uid,m.rfc_message_id,m.subject,m.from_address,m.reply_to,
 m.body_text,m.body_html,m.snippet,m.occurred_at,(a.read_at IS NOT NULL)::boolean AS is_read,m.created_at,
 a.shared::boolean AS shared,a.can_send::boolean AS can_send,a.can_download::boolean AS can_download
FROM mail_messages m
JOIN mail_message_access a ON a.tenant_id=m.tenant_id AND a.message_id=m.id
WHERE m.tenant_id=sqlc.arg(tenant_id) AND m.id=sqlc.arg(id)
 AND a.owner_installation=sqlc.arg(owner_installation)::text AND a.owner_purpose=sqlc.arg(owner_purpose)::text
 AND (sqlc.arg(folder_scope)::text='' OR a.folder=sqlc.arg(folder_scope))
 AND a.account_id=sqlc.arg(account_id)::bigint AND (NOT a.shared OR a.owner_installation<>'' OR sqlc.arg(shared_allowed)::boolean);

-- name: MailMessageUIDExists :one
SELECT EXISTS(SELECT 1 FROM mail_messages
 WHERE tenant_id=$1 AND mailbox_id=$2 AND direction='inbound' AND provider_uid=$3) AS exists;

-- name: MailMessageMarkRead :one
WITH personal AS (
 UPDATE mail_messages m SET read_at=now(),updated_at=now()
 WHERE m.tenant_id=sqlc.arg(tenant_id) AND m.id=sqlc.arg(id)
   AND sqlc.arg(owner_installation)::text='' AND m.owner_account_id=sqlc.arg(account_id)::bigint AND m.read_at IS NULL
 RETURNING m.id
), receipt AS (
 INSERT INTO mail_message_reads(tenant_id,message_id,account_id,read_at)
 SELECT a.tenant_id,a.message_id,a.account_id,now() FROM mail_message_access a
 WHERE a.tenant_id=sqlc.arg(tenant_id) AND a.message_id=sqlc.arg(id)
   AND a.owner_installation=sqlc.arg(owner_installation)::text AND a.owner_purpose=sqlc.arg(owner_purpose)::text
   AND (sqlc.arg(folder_scope)::text='' OR a.folder=sqlc.arg(folder_scope))
   AND a.shared AND (a.owner_installation<>'' OR sqlc.arg(shared_allowed)::boolean) AND a.account_id=sqlc.arg(account_id)
 ON CONFLICT (tenant_id,message_id,account_id) DO NOTHING
 RETURNING message_id
)
SELECT ((SELECT count(*) FROM personal) + (SELECT count(*) FROM receipt))::bigint AS affected;

-- name: MailMessageRecipientsAdd :exec
INSERT INTO mail_message_recipients(tenant_id,message_id,kind,address,display_name) VALUES($1,$2,$3,$4,$5);

-- name: MailMessageRecipientsList :many
SELECT kind,address,display_name FROM mail_message_recipients
WHERE tenant_id=$1 AND message_id=$2 ORDER BY kind,address;

-- name: MailMessageAttachmentAdd :execrows
INSERT INTO mail_message_attachments(tenant_id,message_id,file_id,content_id,filename,mime_type,size,disposition)
VALUES($1,$2,$3,$4,$5,$6,$7,$8)
ON CONFLICT (tenant_id,message_id,file_id) DO NOTHING;

-- name: MailMessageAttachmentsList :many
SELECT id,file_id,content_id,filename,mime_type,size,disposition
FROM mail_message_attachments WHERE tenant_id=$1 AND message_id=$2 ORDER BY id;

-- name: MailAttachmentFile :one
SELECT id,owner_id,organization_id,COALESCE(department_id,0)::bigint AS department_id,storage_profile_id,storage_key,name,mime,size,purpose,sha256,created_at
FROM gov_files f
WHERE f.tenant_id=sqlc.arg(tenant_id) AND f.id=sqlc.arg(id) AND f.owner_id=sqlc.arg(owner_id) AND f.deleted_at IS NULL
 AND ((sqlc.arg(application_mailbox_id)::bigint=0 AND f.purpose='mail_attachment') OR
      (f.purpose='mail_application_attachment' AND EXISTS (
        SELECT 1 FROM mail_application_uploads u
        WHERE u.tenant_id=f.tenant_id AND u.file_id=f.id AND u.mailbox_id=sqlc.arg(application_mailbox_id)
      )));

-- name: MailApplicationUploadBind :exec
INSERT INTO mail_application_uploads(tenant_id,file_id,mailbox_id) VALUES($1,$2,$3);

-- name: MailAttachmentDownload :one
SELECT f.id,f.owner_id,f.organization_id,COALESCE(f.department_id,0)::bigint AS department_id,
       f.storage_profile_id,f.storage_key,f.name,f.mime,f.size,f.purpose,f.sha256,f.created_at
FROM mail_message_access a
JOIN mail_message_attachments ma ON ma.tenant_id=a.tenant_id AND ma.message_id=a.message_id
JOIN gov_files f ON f.tenant_id=ma.tenant_id AND f.id=ma.file_id
WHERE ma.tenant_id=sqlc.arg(tenant_id) AND ma.message_id=sqlc.arg(message_id) AND ma.id=sqlc.arg(attachment_id)
  AND a.owner_installation=sqlc.arg(owner_installation)::text AND a.owner_purpose=sqlc.arg(owner_purpose)::text
  AND (sqlc.arg(folder_scope)::text='' OR a.folder=sqlc.arg(folder_scope))
  AND a.account_id=sqlc.arg(account_id)::bigint AND f.deleted_at IS NULL
  AND ((NOT a.shared AND f.owner_id=sqlc.arg(account_id) AND f.purpose='mail_attachment')
    OR (a.owner_installation<>'' AND f.purpose IN ('mail_shared_attachment','mail_application_attachment','mail_attachment'))
    OR (sqlc.arg(shared_allowed)::boolean AND a.shared AND a.can_download
      AND f.purpose IN ('mail_shared_attachment','mail_attachment')));

-- name: MailDeliveryCreate :one
INSERT INTO mail_outbound_deliveries(tenant_id,mailbox_id,message_id,submitted_by,identity_binding_id,owner_installation,owner_purpose)
VALUES(sqlc.arg(tenant_id),sqlc.arg(mailbox_id),sqlc.arg(message_id),sqlc.arg(submitted_by),
       NULLIF(sqlc.arg(identity_binding_id)::text,'')::uuid,sqlc.arg(owner_installation),sqlc.arg(owner_purpose)) RETURNING id,status;

-- name: MailDeliveryList :many
SELECT d.id,d.mailbox_id,d.message_id,d.status,d.attempts,d.next_attempt_at,d.error_code,d.sent_at,d.created_at,
 m.subject,m.from_address
FROM mail_outbound_deliveries d JOIN mail_messages m ON m.tenant_id=d.tenant_id AND m.id=d.message_id
JOIN mail_message_access a ON a.tenant_id=d.tenant_id AND a.message_id=d.message_id AND a.account_id=d.submitted_by
WHERE d.tenant_id=sqlc.arg(tenant_id) AND d.submitted_by=sqlc.arg(submitted_by)
 AND a.owner_installation=sqlc.arg(owner_installation)::text AND a.owner_purpose=sqlc.arg(owner_purpose)::text
 AND d.owner_installation=a.owner_installation AND d.owner_purpose=a.owner_purpose
 AND (NOT a.shared OR a.owner_installation<>'' OR (sqlc.arg(shared_allowed)::boolean AND sqlc.arg(mailbox_id)::bigint<>0))
 AND (sqlc.arg(mailbox_id)::bigint=0 OR d.mailbox_id=sqlc.arg(mailbox_id))
 AND NOT EXISTS (
   SELECT 1 FROM jsonb_to_recordset(sqlc.arg(filters)::jsonb) AS f(key text, condition text, value text)
   WHERE (CASE
     WHEN f.key='status' THEN (d.status = f.value) = (f.condition = 'eq')
     WHEN f.condition='eq' THEN m.subject = f.value
     WHEN f.condition='ne' THEN m.subject <> f.value
     WHEN f.condition='contains' THEN strpos(lower(m.subject), lower(f.value)) > 0
     WHEN f.condition='notContains' THEN strpos(lower(m.subject), lower(f.value)) = 0
   END) IS NOT TRUE
 )
ORDER BY d.created_at DESC LIMIT sqlc.arg(page_size);

-- name: MailDeliveryRetry :execrows
UPDATE mail_outbound_deliveries d SET status='queued',error_code='',next_attempt_at=now(),updated_at=now()
FROM mail_mailboxes m
WHERE d.tenant_id=sqlc.arg(tenant_id) AND d.id=sqlc.arg(id) AND d.submitted_by=sqlc.arg(submitted_by)
 AND d.status IN ('failed','ambiguous') AND d.attempts < sqlc.arg(attempts)
 AND m.tenant_id=d.tenant_id AND m.id=d.mailbox_id AND m.owner_installation='' AND d.owner_installation=''
 AND (m.owner_account_id=d.submitted_by OR (
   m.owner_account_id IS NULL AND sqlc.arg(shared_allowed)::boolean AND m.status='active' AND EXISTS (
     SELECT 1 FROM mail_mailbox_members a WHERE a.tenant_id=d.tenant_id AND a.mailbox_id=d.mailbox_id
       AND a.account_id=d.submitted_by AND a.can_send FOR SHARE OF a
   )
 ));

-- name: MailDeliveryCancel :execrows
UPDATE mail_outbound_deliveries d SET status='cancelled',updated_at=now()
FROM mail_mailboxes m
WHERE d.tenant_id=sqlc.arg(tenant_id) AND d.id=sqlc.arg(id) AND d.submitted_by=sqlc.arg(submitted_by)
 AND d.status='queued'
 AND m.tenant_id=d.tenant_id AND m.id=d.mailbox_id AND m.owner_installation='' AND d.owner_installation=''
 AND (m.owner_account_id=d.submitted_by OR (
   m.owner_account_id IS NULL AND sqlc.arg(shared_allowed)::boolean AND EXISTS (
     SELECT 1 FROM mail_mailbox_members a WHERE a.tenant_id=d.tenant_id AND a.mailbox_id=d.mailbox_id
       AND a.account_id=d.submitted_by AND a.can_send FOR SHARE OF a
   )
 ));

-- name: MailOutboundDueIDs :many
SELECT d.id FROM mail_outbound_deliveries d
JOIN mail_mailboxes m ON m.tenant_id=d.tenant_id AND m.id=d.mailbox_id
WHERE d.tenant_id=$1 AND d.status='queued' AND d.next_attempt_at<=now() AND m.status='active'
ORDER BY d.next_attempt_at,d.id LIMIT $2;

-- name: MailOutboundClaim :one
WITH claimed AS (
 UPDATE mail_outbound_deliveries d
 SET lease_owner=sqlc.arg(lease_owner), status='sending', attempts=d.attempts+1,
     lease_until=now()+interval '5 minutes', error_code='', updated_at=now()
 WHERE d.tenant_id=sqlc.arg(tenant_id) AND d.id=sqlc.arg(id)
   AND d.status='queued' AND d.next_attempt_at<=now()
   AND EXISTS (
     SELECT 1 FROM mail_mailboxes b WHERE b.tenant_id=d.tenant_id
       AND b.id=d.mailbox_id AND b.status='active' FOR SHARE OF b)
 RETURNING d.id,d.tenant_id,d.mailbox_id,d.message_id,d.submitted_by,d.identity_binding_id,d.owner_installation,d.owner_purpose,(d.attempts-1)::int AS previous_attempts
)
SELECT d.id AS delivery_id,d.tenant_id,d.mailbox_id,d.message_id,d.previous_attempts,
 d.submitted_by,d.owner_installation,d.owner_purpose,COALESCE(d.identity_binding_id::text,'')::text AS identity_binding_id,
 (m.owner_account_id IS NULL)::boolean AS shared,
 m.provider_uid,m.rfc_message_id,m.subject,m.from_address,m.reply_to,m.body_text,m.body_html,
 ch.host,ch.port,ch.tls_mode,ch.username,cr.ciphertext,cr.version
FROM claimed d JOIN mail_messages m ON m.tenant_id=d.tenant_id AND m.id=d.message_id AND m.mailbox_id=d.mailbox_id
JOIN mail_channels ch ON ch.tenant_id=d.tenant_id AND ch.mailbox_id=d.mailbox_id AND ch.direction='send'
JOIN mail_credentials cr ON cr.tenant_id=ch.tenant_id AND cr.id=ch.credential_id;

-- name: MailOutboundMemberCanSend :one
SELECT EXISTS (
 SELECT 1 FROM mail_mailbox_members a
 JOIN mail_mailboxes b ON b.tenant_id=a.tenant_id AND b.id=a.mailbox_id AND b.owner_installation=''
 WHERE a.tenant_id=sqlc.arg(tenant_id) AND a.mailbox_id=sqlc.arg(mailbox_id)
   AND a.account_id=sqlc.arg(account_id) AND a.can_send FOR SHARE OF a
)::boolean AS allowed;

-- name: MailOutboundRecipients :many
SELECT kind,address FROM mail_message_recipients
WHERE tenant_id=$1 AND message_id=$2 AND kind=ANY($3::text[]);

-- name: MailOutboundFinishSent :execrows
UPDATE mail_outbound_deliveries SET status='sent',error_code='',sent_at=now(),lease_until=NULL,lease_owner='',
 next_attempt_at=now(),updated_at=now() WHERE tenant_id=$1 AND id=$2 AND status='sending';

-- name: MailOutboundFinishRetryable :execrows
UPDATE mail_outbound_deliveries SET status=$1,error_code=$2,next_attempt_at=$3,lease_until=NULL,
 lease_owner='',updated_at=now() WHERE tenant_id=$4 AND id=$5 AND status='sending';

-- name: MailInboxSyncCreate :one
INSERT INTO mail_inbox_syncs(tenant_id,mailbox_id) VALUES($1,$2) RETURNING id;

-- name: MailInboxSyncFinish :execrows
UPDATE mail_inbox_syncs SET status=$1,fetched_count=$2,imported_count=$3,duplicate_count=$4,
 error_code=$5,finished_at=now() WHERE tenant_id=$6 AND id=$7 AND mailbox_id=$8 AND status='running';
