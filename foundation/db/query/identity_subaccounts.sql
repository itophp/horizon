-- name: IAMCreateSubaccount :one
INSERT INTO iam_subaccounts (tenant_id, account_id, principal_id, membership_id, name, mode, capabilities)
SELECT a.tenant_id, a.account_id, a.principal_id, a.membership_id, sqlc.arg(name), sqlc.arg(mode), sqlc.arg(capabilities)
FROM iam_active_account_subjects a
WHERE a.tenant_id = sqlc.arg(tenant_id) AND a.account_id = sqlc.arg(account_id)
RETURNING id, name, mode, capabilities, status, created_at;

-- name: IAMListSubaccounts :many
SELECT s.id, s.name, s.mode, s.capabilities, s.status, s.created_at,
       (SELECT count(*) FROM iam_subaccount_keys k WHERE k.tenant_id = s.tenant_id AND k.subaccount_id = s.id
            AND k.revoked_at IS NULL AND (k.expires_at IS NULL OR k.expires_at > now())) AS active_keys,
       (SELECT e.created_at FROM iam_security_events e WHERE e.tenant_id = s.tenant_id AND e.account_id = s.account_id
            AND e.resource_id = s.id::text AND e.resource_type = 'iam_subaccount' AND e.outcome = 'allowed'
            AND e.authority ? 'keyId' AND e.authority->>'origin' = 'api' ORDER BY e.created_at DESC LIMIT 1)::timestamptz AS last_used_at
FROM iam_subaccounts s
WHERE s.tenant_id = sqlc.arg(tenant_id) AND s.account_id = sqlc.arg(account_id)
  AND (sqlc.narg(after_id)::uuid IS NULL OR s.id > sqlc.narg(after_id)::uuid)
ORDER BY s.id LIMIT sqlc.arg(page_size);

-- name: IAMLockSubaccount :one
SELECT id, name, mode, capabilities, status FROM iam_subaccounts
WHERE tenant_id = $1 AND account_id = $2 AND id = $3 FOR UPDATE;

-- name: IAMUpdateSubaccount :execrows
UPDATE iam_subaccounts SET name = $4, mode = $5, capabilities = $6
WHERE tenant_id = $1 AND account_id = $2 AND id = $3;

-- name: IAMSetSubaccountStatus :execrows
UPDATE iam_subaccounts SET status = $4
WHERE tenant_id = $1 AND account_id = $2 AND id = $3 AND status <> $4;

-- name: IAMListSubaccountKeys :many
SELECT k.id, k.source, k.fingerprint, k.created_at, k.expires_at, k.revoked_at,
       CASE WHEN k.revoked_at IS NOT NULL THEN 'revoked'
            WHEN k.expires_at <= now() THEN 'expired' ELSE 'active' END::text AS status
FROM iam_subaccount_keys k JOIN iam_subaccounts s ON s.tenant_id = k.tenant_id AND s.id = k.subaccount_id
WHERE s.tenant_id = sqlc.arg(tenant_id) AND s.account_id = sqlc.arg(account_id) AND s.id = sqlc.arg(subaccount_id)
  AND (sqlc.narg(after_id)::uuid IS NULL OR k.id > sqlc.narg(after_id)::uuid)
ORDER BY k.id LIMIT sqlc.arg(page_size);

-- name: IAMRegisterSubaccountKey :one
INSERT INTO iam_subaccount_keys (tenant_id, subaccount_id, source, public_key, fingerprint, expires_at)
SELECT s.tenant_id, s.id, sqlc.arg(source), sqlc.arg(public_key), sqlc.arg(fingerprint), sqlc.narg(expires_at)::timestamptz
FROM iam_subaccounts s WHERE s.tenant_id = sqlc.arg(tenant_id) AND s.account_id = sqlc.arg(account_id) AND s.id = sqlc.arg(subaccount_id)
RETURNING id, source, fingerprint, created_at, expires_at;

-- name: IAMRevokeSubaccountKey :execrows
UPDATE iam_subaccount_keys k SET revoked_at = now()
FROM iam_subaccounts s
WHERE k.tenant_id = s.tenant_id AND k.subaccount_id = s.id
  AND s.tenant_id = sqlc.arg(tenant_id) AND s.account_id = sqlc.arg(account_id)
  AND s.id = sqlc.arg(subaccount_id) AND k.id = sqlc.arg(key_id) AND k.revoked_at IS NULL;

-- name: IAMSubaccountSigningKey :one
WITH parent AS MATERIALIZED (
    SELECT s.id, s.tenant_id, s.account_id, s.principal_id, s.membership_id, s.mode, s.capabilities
    FROM iam_subaccounts s JOIN iam_subaccount_keys k ON k.tenant_id = s.tenant_id AND k.subaccount_id = s.id
    JOIN iam_active_account_subjects a ON a.tenant_id = s.tenant_id AND a.account_id = s.account_id
        AND a.principal_id = s.principal_id AND a.membership_id = s.membership_id
    WHERE k.id = $1 AND s.status = 'active' FOR SHARE OF s
)
SELECT k.public_key, s.id AS subaccount_id, s.tenant_id, s.account_id, s.principal_id, s.membership_id, s.mode, s.capabilities
FROM parent s JOIN iam_subaccount_keys k ON k.tenant_id = s.tenant_id AND k.subaccount_id = s.id
WHERE k.id = $1 AND k.revoked_at IS NULL AND (k.expires_at IS NULL OR k.expires_at > statement_timestamp())
FOR SHARE OF k;

-- name: IAMConsumeSubaccountNonce :execrows
INSERT INTO iam_subaccount_nonces (key_id, nonce, expires_at)
SELECT sqlc.arg(key_id), sqlc.arg(nonce), sqlc.arg(expires_at)::timestamptz
WHERE sqlc.arg(expires_at)::timestamptz > statement_timestamp()
ON CONFLICT DO NOTHING;

-- name: IAMCleanupSubaccountNonces :exec
DELETE FROM iam_subaccount_nonces WHERE (key_id, nonce) IN (
    SELECT key_id, nonce FROM iam_subaccount_nonces WHERE expires_at < statement_timestamp()
    ORDER BY expires_at LIMIT 1000 FOR UPDATE SKIP LOCKED
);

-- name: IAMRecentFederatedSubaccountSession :one
SELECT EXISTS (
    SELECT 1 FROM iam_sessions s
    JOIN iam_external_identities e ON e.id = s.external_identity_id AND e.revoked_at IS NULL
    WHERE s.token_hash = sqlc.arg(token_hash) AND s.tenant_id = sqlc.arg(tenant_id) AND s.account_id = sqlc.arg(account_id)
      AND s.expires_at > statement_timestamp() AND s.created_at > statement_timestamp() - interval '5 minutes'
);
