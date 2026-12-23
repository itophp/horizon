CREATE TABLE IF NOT EXISTS identity_department_managers (
    id BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    tenant_id TEXT NOT NULL,
    department_id BIGINT NOT NULL,
    manager_account_id BIGINT NOT NULL,
    UNIQUE (tenant_id, department_id),
    FOREIGN KEY (tenant_id, department_id) REFERENCES identity_departments(tenant_id, id) ON DELETE CASCADE,
    FOREIGN KEY (tenant_id, manager_account_id) REFERENCES iam_accounts(tenant_id, id) ON DELETE CASCADE
);

CREATE TABLE IF NOT EXISTS identity_assignment_supervisors (
    id BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    tenant_id TEXT NOT NULL,
    department_id BIGINT NOT NULL,
    account_id BIGINT NOT NULL,
    supervisor_account_id BIGINT NOT NULL,
    UNIQUE (tenant_id, account_id, department_id),
    FOREIGN KEY (tenant_id, account_id, department_id)
        REFERENCES identity_department_memberships(tenant_id, account_id, department_id) ON DELETE CASCADE,
    FOREIGN KEY (tenant_id, supervisor_account_id) REFERENCES iam_accounts(tenant_id, id) ON DELETE CASCADE
);

-- Current installations upgrade through Runtime. Keep future tenants on the same managed release.
UPDATE runtime_installation_templates SET version = '2.3.6'
WHERE plugin_id = 'system.identity' AND version = '2.3.5';
