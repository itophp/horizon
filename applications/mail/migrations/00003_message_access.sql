-- One visibility predicate for lists, totals, direct IDs, per-account reads and
-- attachment downloads. A shared message has no owner. Membership revocation
-- takes effect without rewriting stored messages or prior read receipts.
CREATE OR REPLACE VIEW mail_message_access AS
SELECT m.tenant_id, m.id AS message_id, m.mailbox_id,
       m.owner_account_id AS account_id, false AS shared,
       true AS can_download, true AS can_send, m.read_at
FROM mail_messages m
WHERE m.owner_account_id IS NOT NULL
UNION ALL
SELECT m.tenant_id, m.id, m.mailbox_id, a.account_id, true, a.can_download,
       a.can_send AND b.status='active' AND EXISTS (
           SELECT 1 FROM mail_channels c
           WHERE c.tenant_id=b.tenant_id AND c.mailbox_id=b.id AND c.direction='send'
       ), r.read_at
FROM mail_messages m
JOIN mail_mailboxes b ON b.tenant_id=m.tenant_id AND b.id=m.mailbox_id AND b.owner_account_id IS NULL
JOIN mail_mailbox_members a ON a.tenant_id=b.tenant_id AND a.mailbox_id=b.id
LEFT JOIN mail_message_reads r ON r.tenant_id=m.tenant_id AND r.message_id=m.id AND r.account_id=a.account_id
WHERE m.owner_account_id IS NULL AND (
    (m.folder='inbox' AND a.can_read) OR
    (m.folder='sent' AND (a.can_read_sent OR (a.can_send AND EXISTS (
        SELECT 1 FROM mail_outbound_deliveries d
        WHERE d.tenant_id=m.tenant_id AND d.mailbox_id=m.mailbox_id
          AND d.message_id=m.id AND d.submitted_by=a.account_id
    ))))
);
