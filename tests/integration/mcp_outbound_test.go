//go:build integration

package tests

import (
	"net/http"
	"strings"
	"testing"

	"horizon/deployment"
	genidentity "horizon/foundation/gen/identity"
	"horizon/foundation/kernel/capability/contracts"
	"horizon/foundation/system/identity"
	"horizon/internal/repository/dbgen"

	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
)

func TestMCPOutboundManagementAndIsolation(t *testing.T) {
	handler, pool, root := iamFixture(t, func(iam *identity.Service, pool *pgxpool.Pool, root *genidentity.AccountRecord) {
		permissions := []string{"list", "create", "update", "setCredential", "grant", "revoke", "disable", "publish", "accountOptions", "invokeRead", "tools"}
		grants := make([]*genidentity.PermissionGrant, 0, len(permissions))
		for _, action := range permissions {
			grants = append(grants, &genidentity.PermissionGrant{Permission: "mcp.connection." + action, Scope: "ALL", Effect: "allow"})
		}
		seedTenantRole(t, pool, "tenant-a", "mcp-connections", root.ID, root.ID, grants)
		principal, err := iam.PrincipalForTask(t.Context(), "tenant-a", root.ID)
		if err != nil {
			t.Fatal(err)
		}
		iam.ConfigurePlatformOperators([]string{principal.SubjectID})
	})
	client := loginTenantIAM(t, handler, "root-admin", "tenant-a")
	call := func(name string, payload map[string]any) {
		t.Helper()
		checkSucceeded(t, client.invoke(t, "mcp.connection."+name, payload, true))
	}
	type created struct{ ID int64 }
	create := func(scope string) int64 {
		t.Helper()
		return decodeData[created](t, client.invoke(t, "mcp.connection.create", map[string]any{
			"scope": scope, "name": scope + " connection", "endpoint": "https://example.com/mcp",
			"transport": "streamable_http", "protocol": "auto",
		}, true)).ID
	}
	t.Run("credentials and unsupported guessed calls", func(t *testing.T) {
		id := create("personal")
		const bearer = "fixture-only-mcp-bearer"
		call("setCredential", map[string]any{"id": id, "generation": 1, "secret": bearer})

		resp := client.invoke(t, "mcp.connection.list", map[string]any{}, true)
		checkSucceeded(t, resp)
		checkSucceeded(t, client.invoke(t, "application.runtime.data.read", map[string]any{
			"applicationId": "ai-settings", "pageId": "ai-settings.home", "providerId": "outboundConnections", "input": map[string]any{"afterId": 0},
		}, true))
		if strings.Contains(resp.Body.String(), bearer) || strings.Contains(resp.Body.String(), "enc:v1:") ||
			!strings.Contains(resp.Body.String(), `"hasCredential":true`) {
			t.Fatal("connection list did not preserve the credential projection")
		}
		var sealed string
		if err := pool.QueryRow(t.Context(), "SELECT credential FROM mcp_connections WHERE id = $1", id).Scan(&sealed); err != nil {
			t.Fatal(err)
		}
		if !strings.HasPrefix(sealed, "enc:v1:") || strings.Contains(sealed, bearer) {
			t.Fatal("credential was not encrypted")
		}
		var stored string
		if err := pool.QueryRow(t.Context(), `SELECT input::text FROM cap_invocations
 WHERE capability = 'mcp.connection.setCredential' AND tenant_id = 'tenant-a'`).Scan(&stored); err != nil {
			t.Fatal(err)
		}
		if strings.Contains(stored, bearer) {
			t.Fatal("credential was written to the invocation audit")
		}
		checkStatus(t, client.invoke(t, "mcp.connection.invokeRead", map[string]any{
			"id": id, "revision": 1, "name": "lookup", "digest": strings.Repeat("a", 64), "arguments": map[string]any{},
		}, true), http.StatusForbidden)
		stale := client.invoke(t, "mcp.connection.disable", map[string]any{"id": id, "generation": 1}, true)
		result := decodeBody[contracts.Result](t, stale)
		if result.Status != contracts.StatusFailed || result.ErrorCode != "conflict" {
			t.Fatalf("stale generation was not rejected: %s", stale.Body.String())
		}
	})
	t.Run("tenant bound grants and revocation", func(t *testing.T) {
		id := create("organization")
		options := decodeData[struct{ Items []struct{ ID int64 } }](t, client.invoke(t, "mcp.connection.accountOptions", map[string]any{"keyword": "root"}, true))
		if len(options.Items) != 1 || options.Items[0].ID != root.ID {
			t.Fatalf("account search returned unscoped results: %+v", options)
		}
		call("grant", map[string]any{"id": id, "generation": 1, "accountId": root.ID})
		q := dbgen.New(pool)
		if _, err := q.MCPOutboundRelease(t.Context(), dbgen.MCPOutboundReleaseParams{
			ConnectionID: id, Revision: 1, Approved: []byte(`[]`),
		}); err != nil {
			t.Fatal(err)
		}
		if _, err := q.MCPOutboundActivate(t.Context(), dbgen.MCPOutboundActivateParams{
			ID: id, ExpectedGeneration: 1, PublishedRevision: pgtype.Int4{Int32: 1, Valid: true},
		}); err != nil {
			t.Fatal(err)
		}
		available := func(tenant string) int {
			t.Helper()
			rows, err := q.MCPOutboundAvailable(t.Context(), dbgen.MCPOutboundAvailableParams{
				TenantID: pgtype.Text{String: tenant, Valid: true}, AccountID: pgtype.Int8{Int64: root.ID, Valid: true},
			})
			if err != nil {
				t.Fatal(err)
			}
			return len(rows)
		}
		if available("tenant-a") != 1 || available("tenant-b") != 0 {
			t.Fatal("connection grant was not isolated to the current tenant")
		}
		call("revoke", map[string]any{"id": id, "generation": 2, "accountId": root.ID})
		if available("tenant-a") != 0 {
			t.Fatal("revoked account remained eligible")
		}
	})
	t.Run("MCP access does not authorize model configuration", func(t *testing.T) {
		account := decodeData[genidentity.AccountRecord](t, client.invoke(t, "identity.account.create", map[string]any{
			"username": "mcp-only", "fullName": "MCP only", "initialStatus": "active", "password": "TestOnly!2026Secure",
		}, true))
		seedTenantRole(t, pool, "tenant-a", "mcp-read-only", root.ID, account.ID, []*genidentity.PermissionGrant{
			{Permission: "mcp.connection.list", Scope: "ALL", Effect: "allow"},
		})
		viewer := loginTenantIAM(t, handler, "mcp-only", "tenant-a")
		read := func(provider string, input map[string]any) map[string]any {
			return map[string]any{
				"applicationId": "ai-settings", "pageId": "ai-settings.home", "providerId": provider, "input": input,
			}
		}
		checkSucceeded(t, viewer.invoke(t, "application.runtime.data.read", read("outboundConnections", map[string]any{"afterId": 0}), true))
		checkStatus(t, viewer.invoke(t, "application.runtime.data.read", read("ai-configuration", map[string]any{}), true), http.StatusForbidden)
	})
	t.Run("global template shares endpoint without credentials", func(t *testing.T) {
		id := create("template")
		call("setCredential", map[string]any{"id": id, "generation": 1, "secret": "fixture-template-credential"})
		digest := strings.Repeat("a", 64)
		q := dbgen.New(pool)
		rows, err := q.MCPOutboundSaveProbe(t.Context(), dbgen.MCPOutboundSaveProbeParams{
			ID: id, Generation: 2, CredentialVersion: 1, ProbeDigest: digest, ProtocolVersion: "2026-07-28", SessionMode: "stateless",
			Manifest: []byte(`[]`),
		})
		if err != nil || rows != 1 {
			t.Fatalf("template probe fixture: %d, %v", rows, err)
		}
		call("publish", map[string]any{"id": id, "generation": 2, "digest": digest, "tools": []any{}})

		if _, err := identity.BootstrapWithTenantProvisioning(t.Context(), pool, "tenant-b", "tenant-admin", "TestOnly!2026Secure", deployment.ProvisionIdentityTenant); err != nil {
			t.Fatal(err)
		}
		other := loginTenantIAM(t, handler, "tenant-admin", "tenant-b")
		checkStatus(t, other.invoke(t, "mcp.connection.create", map[string]any{
			"scope": "template", "name": "forbidden template", "endpoint": "https://example.com/mcp",
			"transport": "streamable_http", "protocol": "auto",
		}, true), http.StatusForbidden)
		instance := decodeData[created](t, other.invoke(t, "mcp.connection.create", map[string]any{
			"scope": "global", "name": "tenant instance", "templateId": id,
		}, true))
		var who, secret, endpoint string
		err = pool.QueryRow(t.Context(), `SELECT c.tenant_id, c.credential, r.endpoint
 FROM mcp_connections c JOIN mcp_connection_revisions r ON r.connection_id = c.id AND r.revision = c.draft_revision
 WHERE c.id = $1`, instance.ID).Scan(&who, &secret, &endpoint)
		if err != nil || who != "tenant-b" || secret != "" || endpoint != "https://example.com/mcp" {
			t.Fatalf("tenant-local template instance failed: %s %s, %v", who, endpoint, err)
		}
	})
}
