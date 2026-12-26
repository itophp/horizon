-- NULL on existing and manually added assignments. Deleting a membership
-- removes the marker, so a later manual re-add is never owned by the importer.
ALTER TABLE identity_department_memberships ADD COLUMN IF NOT EXISTS wecom_corp_key text;
ALTER TABLE identity_wecom_accounts ADD COLUMN IF NOT EXISTS main_department_id bigint;
DO $$
BEGIN
    IF NOT EXISTS (SELECT 1 FROM pg_constraint WHERE conrelid='identity_wecom_accounts'::regclass
                   AND conname='identity_wecom_main_department') THEN
        ALTER TABLE identity_wecom_accounts ADD CONSTRAINT identity_wecom_main_department
            FOREIGN KEY (tenant_id, main_department_id)
            REFERENCES identity_departments(tenant_id, id) ON DELETE SET NULL (main_department_id);
    END IF;
END $$;

UPDATE runtime_installation_templates SET version='2.3.9'
WHERE plugin_id='system.identity' AND version='2.3.8';
