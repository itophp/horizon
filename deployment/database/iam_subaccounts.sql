CREATE TABLE IF NOT EXISTS iam_subaccounts (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id text NOT NULL,
    account_id bigint NOT NULL,
    principal_id uuid NOT NULL REFERENCES iam_principals(id) ON DELETE CASCADE,
    membership_id uuid NOT NULL REFERENCES iam_tenant_memberships(id) ON DELETE CASCADE,
    name text NOT NULL,
    mode text NOT NULL CHECK (mode IN ('inherit', 'selected')),
    capabilities text[] NOT NULL DEFAULT '{}',
    status text NOT NULL DEFAULT 'active' CHECK (status IN ('active', 'disabled')),
    created_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (tenant_id, id),
    FOREIGN KEY (tenant_id, account_id) REFERENCES iam_accounts(tenant_id, id) ON DELETE CASCADE
);

CREATE INDEX IF NOT EXISTS iam_subaccounts_owner ON iam_subaccounts (tenant_id, account_id, id);

CREATE TABLE IF NOT EXISTS iam_subaccount_keys (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id text NOT NULL,
    subaccount_id uuid NOT NULL,
    source text NOT NULL,
    public_key bytea NOT NULL,
    fingerprint text NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    expires_at timestamptz,
    revoked_at timestamptz,
    FOREIGN KEY (tenant_id, subaccount_id) REFERENCES iam_subaccounts(tenant_id, id) ON DELETE CASCADE,
    CHECK (expires_at IS NULL OR expires_at > created_at)
);

CREATE INDEX IF NOT EXISTS iam_subaccount_keys_owner ON iam_subaccount_keys (tenant_id, subaccount_id, id);

CREATE TABLE IF NOT EXISTS iam_subaccount_nonces (
    key_id uuid NOT NULL REFERENCES iam_subaccount_keys(id) ON DELETE CASCADE,
    nonce text NOT NULL,
    expires_at timestamptz NOT NULL,
    PRIMARY KEY (key_id, nonce)
);

CREATE INDEX IF NOT EXISTS iam_subaccount_nonces_expiry ON iam_subaccount_nonces (expires_at);

CREATE INDEX IF NOT EXISTS iam_security_events_subaccount_use ON iam_security_events (tenant_id, account_id, resource_id, created_at DESC)
WHERE resource_type = 'iam_subaccount' AND outcome = 'allowed' AND authority ? 'keyId';
