-- name: MCPOutboundCreate :one
INSERT INTO mcp_connections (tenant_id, owner_id, scope, name, template_id)
VALUES (sqlc.narg(tenant_id), sqlc.narg(owner_id), $1, $2, sqlc.narg(template_id))
RETURNING id;

-- name: MCPOutboundList :many
SELECT c.id, c.scope, c.name, c.template_id, c.published_revision, c.draft_revision, c.generation, c.enabled,
       r.endpoint, r.transport, r.protocol_policy, r.protocol_version, r.session_mode,
       r.manifest, r.approved, r.probe_digest, c.credential <> '' AND (c.tenant_id IS NOT NULL OR sqlc.arg(platform)::bool) AS has_credential
FROM mcp_connections c JOIN mcp_connection_revisions r ON r.connection_id = c.id AND r.revision = CASE WHEN c.tenant_id IS NULL AND NOT sqlc.arg(platform)::bool THEN c.published_revision ELSE c.draft_revision END
WHERE (
 (c.tenant_id = sqlc.arg(tenant_id) AND
  (c.owner_id = sqlc.arg(account_id) OR (c.owner_id IS NULL AND sqlc.arg(manage)::bool)))
 OR (c.tenant_id IS NULL AND (c.enabled OR sqlc.arg(platform)::bool))
) AND c.id > sqlc.arg(after_id)
ORDER BY c.id LIMIT 51;

-- name: MCPOutboundManage :one
SELECT c.* FROM mcp_connections c
WHERE c.id = sqlc.arg(id) AND (
 (c.tenant_id = sqlc.arg(tenant_id) AND
  (c.owner_id = sqlc.arg(account_id) OR (c.owner_id IS NULL AND sqlc.arg(manage)::bool)))
 OR (c.tenant_id IS NULL AND sqlc.arg(platform)::bool)
)
FOR UPDATE OF c;

-- name: MCPOutboundTemplate :one
SELECT c.* FROM mcp_connections c WHERE c.id = $1 AND c.scope = 'template' AND c.enabled;

-- name: MCPOutboundRevision :one
SELECT r.* FROM mcp_connection_revisions r WHERE r.connection_id = $1 AND r.revision = $2;

-- name: MCPOutboundDraft :exec
INSERT INTO mcp_connection_revisions (connection_id, revision, endpoint, transport, protocol_policy, template_revision)
VALUES ($1, $2, $3, $4, $5, sqlc.narg(template_revision));

-- name: MCPOutboundAdvance :execrows
UPDATE mcp_connections SET draft_revision = sqlc.arg(draft_revision), generation = generation + 1
WHERE id = sqlc.arg(id) AND generation = sqlc.arg(expected_generation);

-- name: MCPOutboundSaveProbe :execrows
UPDATE mcp_connection_revisions r SET manifest = sqlc.arg(manifest), probe_digest = sqlc.arg(probe_digest),
  protocol_version = sqlc.arg(protocol_version), session_mode = sqlc.arg(session_mode),
  probe_credential_version = sqlc.arg(credential_version)
FROM mcp_connections c WHERE r.connection_id = c.id AND c.id = sqlc.arg(id)
  AND r.revision = c.draft_revision AND NOT r.released
  AND c.generation = sqlc.arg(generation) AND c.credential_version = sqlc.arg(credential_version);

-- name: MCPOutboundRelease :execrows
UPDATE mcp_connection_revisions r SET released = true, approved = sqlc.arg(approved)
WHERE r.connection_id = sqlc.arg(connection_id) AND r.revision = sqlc.arg(revision) AND NOT r.released
  AND r.probe_digest = sqlc.arg(probe_digest) AND r.probe_credential_version = sqlc.arg(credential_version);

-- name: MCPOutboundActivate :execrows
UPDATE mcp_connections SET published_revision = sqlc.arg(published_revision), enabled = true, generation = generation + 1
WHERE id = sqlc.arg(id) AND generation = sqlc.arg(expected_generation);

-- name: MCPOutboundDisable :execrows
UPDATE mcp_connections SET enabled = false, generation = generation + 1
WHERE id = sqlc.arg(id) AND generation = sqlc.arg(expected_generation);

-- name: MCPOutboundCredential :execrows
UPDATE mcp_connections SET credential = sqlc.arg(credential), credential_origin = sqlc.arg(credential_origin),
  credential_version = credential_version + 1, generation = generation + 1
WHERE id = sqlc.arg(id) AND generation = sqlc.arg(expected_generation);

-- name: MCPOutboundGrant :exec
INSERT INTO mcp_connection_grants (tenant_id, connection_id, account_id)
SELECT c.tenant_id, c.id, sqlc.arg(account_id) FROM mcp_connections c WHERE c.id = sqlc.arg(connection_id) AND c.tenant_id = sqlc.arg(tenant_id)
ON CONFLICT (tenant_id, connection_id, account_id) DO NOTHING;

-- name: MCPOutboundRevoke :exec
DELETE FROM mcp_connection_grants WHERE tenant_id = $1 AND connection_id = $2 AND account_id = $3;

-- name: MCPOutboundAvailable :many
SELECT c.id, c.name, r.revision, r.approved
FROM mcp_connections c JOIN mcp_connection_revisions r ON r.connection_id = c.id AND r.revision = c.published_revision
WHERE c.tenant_id = $1 AND c.enabled AND r.released AND r.probe_credential_version = c.credential_version
  AND (c.owner_id = sqlc.arg(account_id) OR EXISTS (
    SELECT 1 FROM mcp_connection_grants g WHERE g.tenant_id = c.tenant_id AND g.connection_id = c.id AND g.account_id = sqlc.arg(account_id)
  ))
  AND (c.template_id IS NULL OR EXISTS (SELECT 1 FROM mcp_connections t WHERE t.id = c.template_id AND t.enabled))
ORDER BY c.id LIMIT 64;

-- name: MCPOutboundInvocation :one
SELECT c.credential, c.credential_origin, c.credential_version, r.endpoint, r.transport, r.protocol_policy,
  r.protocol_version, r.session_mode, r.approved
FROM mcp_connections c JOIN mcp_connection_revisions r ON r.connection_id = c.id
WHERE c.tenant_id = $1 AND c.id = sqlc.arg(id) AND r.revision = sqlc.arg(revision) AND c.published_revision = r.revision
  AND c.enabled AND r.released AND r.probe_credential_version = c.credential_version
  AND (c.owner_id = sqlc.arg(account_id) OR EXISTS (
    SELECT 1 FROM mcp_connection_grants g WHERE g.tenant_id = c.tenant_id AND g.connection_id = c.id AND g.account_id = sqlc.arg(account_id)
  ))
  AND (c.template_id IS NULL OR EXISTS (SELECT 1 FROM mcp_connections t WHERE t.id = c.template_id AND t.enabled));
