-- Mailboxes owned by an installation are disjoint from personal and old
-- account-shared mailboxes. Ownership persists when the binding is changed.
ALTER TABLE mail_mailboxes ADD COLUMN owner_installation text NOT NULL DEFAULT '';
ALTER TABLE mail_mailboxes ADD COLUMN owner_purpose text NOT NULL DEFAULT '';
ALTER TABLE mail_mailboxes ADD CONSTRAINT mail_mailboxes_application_key
    UNIQUE (tenant_id,owner_installation,owner_purpose,id);
CREATE TABLE mail_application_bindings (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    tenant_id text NOT NULL,
    owner_installation text NOT NULL CHECK (owner_installation<>''),
    purpose text NOT NULL CHECK (purpose<>''),
    mailbox_id bigint NOT NULL,
    UNIQUE (tenant_id,owner_installation,purpose),
    FOREIGN KEY (tenant_id,owner_installation,purpose,mailbox_id)
        REFERENCES mail_mailboxes(tenant_id,owner_installation,owner_purpose,id)
);
-- Use the deployment-supplied owner of the previous single binding. Missing
-- routing metadata must abort the upgrade rather than losing an active route.
UPDATE mail_mailboxes SET
    owner_installation=current_setting('horizon.mail_legacy_owner',true),
    owner_purpose=current_setting('horizon.mail_legacy_purpose',true)
WHERE announcement_sender;
INSERT INTO mail_application_bindings(tenant_id,owner_installation,purpose,mailbox_id)
SELECT tenant_id,owner_installation,owner_purpose,id FROM mail_mailboxes WHERE announcement_sender;

ALTER TABLE mail_mailboxes DROP CONSTRAINT mail_mailboxes_ownership;
DROP INDEX mail_announcement_sender;
ALTER TABLE mail_mailboxes DROP COLUMN announcement_sender;
ALTER TABLE mail_mailboxes ADD CONSTRAINT mail_mailboxes_ownership CHECK (
    (owner_account_id IS NOT NULL AND created_by IS NULL AND owner_installation='' AND owner_purpose='')
 OR (owner_account_id IS NULL AND created_by IS NOT NULL AND NOT default_send
     AND ((owner_installation='')=(owner_purpose='')))
);
DROP INDEX mail_shared_address;
CREATE UNIQUE INDEX mail_shared_address ON mail_mailboxes(tenant_id,owner_installation,owner_purpose,lower(email_address))
    WHERE owner_account_id IS NULL;
