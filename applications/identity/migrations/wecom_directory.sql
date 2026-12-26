-- A manually entered number has no verified enterprise until sync confirms it.
ALTER TABLE identity_departments ADD COLUMN IF NOT EXISTS wecom_corp_key text;

CREATE TABLE IF NOT EXISTS identity_wecom_accounts (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    tenant_id text NOT NULL,
    account_id bigint NOT NULL,
    corp_key text NOT NULL CHECK (corp_key <> ''),
    wecom_userid text NOT NULL CHECK (wecom_userid <> '' AND btrim(wecom_userid) = wecom_userid),
    department_ids jsonb NOT NULL CHECK (jsonb_typeof(department_ids) = 'array'),
    main_department_id bigint,
    CONSTRAINT identity_wecom_main_department FOREIGN KEY (tenant_id, main_department_id)
        REFERENCES identity_departments(tenant_id, id) ON DELETE SET NULL (main_department_id),
    UNIQUE (tenant_id, corp_key, account_id),
    FOREIGN KEY (tenant_id, account_id) REFERENCES iam_accounts (tenant_id, id) ON DELETE CASCADE
);

CREATE UNIQUE INDEX IF NOT EXISTS identity_wecom_accounts_member
    ON identity_wecom_accounts (tenant_id, corp_key, lower(wecom_userid));
