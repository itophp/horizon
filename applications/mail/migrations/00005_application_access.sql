-- A delivery retains its submitting authority even if a mailbox is later
-- transferred from the legacy shared pool to an application.
ALTER TABLE mail_outbound_deliveries
    ADD COLUMN owner_installation text NOT NULL DEFAULT '',
    ADD COLUMN owner_purpose text NOT NULL DEFAULT '',
    ADD CONSTRAINT mail_delivery_source CHECK ((owner_installation='')=(owner_purpose=''));
CREATE INDEX mail_delivery_application_submitter
    ON mail_outbound_deliveries(tenant_id,owner_installation,owner_purpose,submitted_by,created_at DESC)
    WHERE owner_installation<>'';

-- Scope a staged upload to the selected application mailbox. A different
-- application (or a personal sender) must not be able to reuse its file ID.
CREATE TABLE mail_application_uploads (
    tenant_id text NOT NULL,
    file_id bigint PRIMARY KEY,
    mailbox_id bigint NOT NULL,
    FOREIGN KEY (tenant_id,file_id) REFERENCES gov_files(tenant_id,id),
    FOREIGN KEY (tenant_id,mailbox_id) REFERENCES mail_mailboxes(tenant_id,id)
);

-- Personal ownership and old member grants have no effect on an application
-- mailbox. Application capabilities select exactly their installation and
-- purpose. A change of the live binding preserves access to the same history.
CREATE OR REPLACE VIEW mail_message_access AS
SELECT m.tenant_id, m.id AS message_id, m.mailbox_id,
       m.owner_account_id AS account_id, false AS shared,
       true AS can_download, true AS can_send, m.read_at,
       b.owner_installation, b.owner_purpose, m.folder
FROM mail_messages m
JOIN mail_mailboxes b ON b.tenant_id=m.tenant_id AND b.id=m.mailbox_id
WHERE m.owner_account_id IS NOT NULL AND b.owner_installation=''
UNION ALL
SELECT m.tenant_id, m.id, m.mailbox_id, a.account_id, true, a.can_download,
       a.can_send AND b.status='active' AND EXISTS (
           SELECT 1 FROM mail_channels c
           WHERE c.tenant_id=b.tenant_id AND c.mailbox_id=b.id AND c.direction='send'
       ), r.read_at, b.owner_installation, b.owner_purpose, m.folder
FROM mail_messages m
JOIN mail_mailboxes b ON b.tenant_id=m.tenant_id AND b.id=m.mailbox_id AND b.owner_account_id IS NULL
JOIN mail_mailbox_members a ON a.tenant_id=b.tenant_id AND a.mailbox_id=b.id
LEFT JOIN mail_message_reads r ON r.tenant_id=m.tenant_id AND r.message_id=m.id AND r.account_id=a.account_id
WHERE m.owner_account_id IS NULL AND b.owner_installation='' AND (
    (m.folder='inbox' AND a.can_read) OR
    (m.folder='sent' AND (a.can_read_sent OR (a.can_send AND EXISTS (
        SELECT 1 FROM mail_outbound_deliveries d
        WHERE d.tenant_id=m.tenant_id AND d.mailbox_id=m.mailbox_id
          AND d.message_id=m.id AND d.submitted_by=a.account_id
    ))))
)
UNION ALL
SELECT m.tenant_id, m.id, m.mailbox_id, a.account_id, true, true,
       b.status='active' AND EXISTS (
           SELECT 1 FROM mail_application_bindings x
           JOIN mail_channels c ON c.tenant_id=x.tenant_id AND c.mailbox_id=x.mailbox_id
           WHERE x.tenant_id=b.tenant_id AND x.mailbox_id=b.id
             AND x.owner_installation=b.owner_installation AND x.purpose=b.owner_purpose
             AND c.direction='send' AND c.verification_status='ok'
       ), r.read_at, b.owner_installation, b.owner_purpose, m.folder
FROM mail_messages m
JOIN mail_mailboxes b ON b.tenant_id=m.tenant_id AND b.id=m.mailbox_id AND b.owner_installation<>''
JOIN iam_active_account_subjects a ON a.tenant_id=m.tenant_id
LEFT JOIN mail_message_reads r ON r.tenant_id=m.tenant_id AND r.message_id=m.id AND r.account_id=a.account_id
WHERE m.owner_account_id IS NULL;
