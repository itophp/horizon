-- name: MCPInvocations :many
-- A replay can have several audits. Return one current receipt per invocation.
SELECT i.invocation_id, i.capability, i.capability_version, i.status,
       i.trace_id, i.approval_id, i.error_code, i.created_at, i.finished_at
FROM cap_invocations i
WHERE i.tenant_id = sqlc.arg(tenant_id)
  AND i.account_id = sqlc.arg(account_id)
  AND i.identity_binding_id IS NOT DISTINCT FROM NULLIF(sqlc.arg(binding)::text, '')::uuid
  AND (sqlc.arg(invocation_id)::text = '' OR i.invocation_id = sqlc.arg(invocation_id))
  AND (i.capability || '@' || i.capability_version) = ANY(sqlc.arg(refs)::text[])
  AND EXISTS (
      SELECT 1 FROM mcp_call_audits a
      WHERE a.tenant_id = i.tenant_id AND a.account_id = i.account_id
        AND a.token_id = sqlc.arg(token_id) AND a.invocation_id = i.invocation_id
  )
ORDER BY i.id DESC
LIMIT sqlc.arg(max_rows)::int;
