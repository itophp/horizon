ALTER TABLE identity_departments ADD COLUMN IF NOT EXISTS wecom_department_id bigint
    CHECK (wecom_department_id > 0);

CREATE UNIQUE INDEX IF NOT EXISTS identity_departments_wecom_id
    ON identity_departments (tenant_id, wecom_department_id) WHERE wecom_department_id IS NOT NULL;

UPDATE runtime_installation_templates SET version = '2.3.7'
WHERE plugin_id = 'system.identity' AND version = '2.3.6';
