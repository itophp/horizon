-- Existing mailbox and message owners remain unchanged. For tenant-owned
-- mailboxes created_by is provenance only and never grants read access.
ALTER TABLE mail_mailboxes ALTER COLUMN owner_account_id DROP NOT NULL;
ALTER TABLE mail_mailboxes ADD COLUMN created_by bigint;
ALTER TABLE mail_mailboxes ADD COLUMN announcement_sender boolean NOT NULL DEFAULT false;
ALTER TABLE mail_mailboxes ADD CONSTRAINT mail_mailboxes_creator_fkey
    FOREIGN KEY (tenant_id, created_by) REFERENCES gov_identity_refs(tenant_id, account_id);
ALTER TABLE mail_mailboxes ADD CONSTRAINT mail_mailboxes_ownership CHECK (
    (owner_account_id IS NOT NULL AND created_by IS NULL AND NOT announcement_sender)
 OR (owner_account_id IS NULL AND created_by IS NOT NULL AND NOT default_send)
);
CREATE UNIQUE INDEX mail_shared_address ON mail_mailboxes(tenant_id,lower(email_address)) WHERE owner_account_id IS NULL;
CREATE UNIQUE INDEX mail_announcement_sender ON mail_mailboxes(tenant_id) WHERE announcement_sender;
ALTER TABLE mail_messages ALTER COLUMN owner_account_id DROP NOT NULL;

CREATE TABLE mail_mailbox_members (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    tenant_id text NOT NULL,
    mailbox_id bigint NOT NULL,
    account_id bigint NOT NULL,
    can_read boolean NOT NULL,
    can_download boolean NOT NULL,
    can_send boolean NOT NULL,
    can_read_sent boolean NOT NULL,
    UNIQUE (tenant_id,mailbox_id,account_id),
    FOREIGN KEY (tenant_id,mailbox_id) REFERENCES mail_mailboxes(tenant_id,id) ON DELETE CASCADE,
    FOREIGN KEY (tenant_id,account_id) REFERENCES gov_identity_refs(tenant_id,account_id)
);
CREATE INDEX mail_member_accounts ON mail_mailbox_members(tenant_id,account_id,mailbox_id);

CREATE TABLE mail_message_reads (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    tenant_id text NOT NULL,
    message_id bigint NOT NULL,
    account_id bigint NOT NULL,
    read_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (tenant_id,message_id,account_id),
    FOREIGN KEY (tenant_id,message_id) REFERENCES mail_messages(tenant_id,id) ON DELETE CASCADE,
    FOREIGN KEY (tenant_id,account_id) REFERENCES gov_identity_refs(tenant_id,account_id)
);

-- Preserve the submitting identity for reauthorization before each attempt.
ALTER TABLE mail_outbound_deliveries ADD COLUMN identity_binding_id uuid;
ALTER TABLE mail_outbound_deliveries ADD CONSTRAINT mail_outbound_binding_fk
    FOREIGN KEY (identity_binding_id) REFERENCES iam_identity_bindings(id);
