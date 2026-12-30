//go:build integration

package tests

import (
	"context"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
	genidentity "horizon/foundation/gen/identity"
	businessmcp "horizon/foundation/integrations/mcp"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestMCPDiscoveryTracksPermissionChanges(t *testing.T) {
	handler, pool, root := iamFixture(t)
	admin := loginTenantIAM(t, handler, "root-admin", "tenant-a")
	created := admin.invoke(t, "identity.account.create", map[string]any{
		"username": "mcp-dynamic", "fullName": "MCP dynamic", "email": "", "initialStatus": "active",
		"password": "TestOnly!2026Secure",
	}, true)
	account := decodeData[genidentity.AccountRecord](t, created)
	seedTenantRole(t, pool, "tenant-a", "mcp-base", root.ID, account.ID, []*genidentity.PermissionGrant{{Permission: "example.record.list", Effect: "allow", Scope: "ALL"}})
	seedTenantRole(t, pool, "tenant-a", "mcp-projects", root.ID, account.ID, []*genidentity.PermissionGrant{{Permission: "project.list", Effect: "allow", Scope: "OWN"}})
	user := loginTenantIAM(t, handler, "mcp-dynamic", "tenant-a")
	token := decodeData[businessmcp.MCPTokenCreated](t, user.invoke(t, "mcp.token.create", map[string]any{
		"name": "dynamic", "password": "TestOnly!2026Secure", "days": 1,
	}, true))
	server := httptest.NewServer(handler)
	defer server.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	client, err := sdk.NewClient(&sdk.Implementation{Name: "permission-test", Version: "1"}, nil).Connect(ctx, &sdk.StreamableClientTransport{Endpoint: server.URL + "/mcp", HTTPClient: &http.Client{Transport: workflowBearer{token: token.Secret}}, DisableStandaloneSSE: true, MaxRetries: -1}, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	contains := func(name string) bool {
		t.Helper()
		list, e := client.ListTools(ctx, nil)
		if e != nil {
			t.Fatal(e)
		}
		for _, tool := range list.Tools {
			if tool.Name == name {
				return true
			}
		}
		return false
	}
	if !contains("project_list") || contains("project_create") {
		t.Fatal("initial discovery ignored grants")
	}
	// The same account issued this token through its browser. The bearer
	// alone cannot act as the original session or receive a new credential.
	if contains("mcp_token_create") || contains("mcp_token_rotate") || contains("mcp_capability_options") {
		t.Fatal("remote MCP acquired session-bound tools")
	}
	if res, e := client.CallTool(ctx, &sdk.CallToolParams{Name: "mcp_token_create", Arguments: map[string]any{"name": "unauthorized", "days": 1}}); e == nil && !res.IsError {
		t.Fatal("remote MCP could request a credential exchange")
	}
	if res, e := client.CallTool(ctx, &sdk.CallToolParams{Name: "project_create", Arguments: map[string]any{"code": "DENIED", "name": "Denied"}}); e == nil && !res.IsError {
		t.Fatal("unauthorized direct invocation accepted")
	}
	if _, err = pool.Exec(ctx, `UPDATE iam_context_role_grants assignment SET revoked_at=now()
		FROM iam_roles role JOIN iam_active_account_subjects subject ON subject.tenant_id=role.tenant_id
		WHERE role.tenant_id=$1 AND role.code='mcp-projects' AND subject.account_id=$2
		  AND assignment.tenant_id=role.tenant_id AND assignment.principal_id=subject.principal_id AND assignment.role_id=role.id`, "tenant-a", account.ID); err != nil {
		t.Fatal(err)
	}
	if contains("project_list") {
		t.Fatal("revoked grant remains discoverable")
	}
	if res, e := client.CallTool(ctx, &sdk.CallToolParams{Name: "project_list", Arguments: map[string]any{}}); e == nil && !res.IsError {
		t.Fatal("revoked capability remains callable")
	}
	if !contains("mcp_context_get") {
		t.Fatal("authenticated context missing after grant revocation")
	}
}
