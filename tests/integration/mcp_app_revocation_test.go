//go:build integration

package tests

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	genidentity "horizon/foundation/gen/identity"
	businessmcp "horizon/foundation/integrations/mcp"
	"horizon/foundation/kernel/capability/contracts"
)

type appRevocationTransport struct{ workflowBearer }

func (tr appRevocationTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	req := r.Clone(r.Context())
	req.Header.Set("X-Horizon-App", "1")
	return tr.workflowBearer.RoundTrip(req)
}

func TestMCPApplicationCredentialRoleRevocation(t *testing.T) {
	handler, pool, root := iamFixture(t)
	ctx := t.Context()
	admin := loginTenantIAM(t, handler, root.Username, "tenant-a")
	const password = "TestOnly!2026Secure"
	account := decodeData[genidentity.AccountRecord](t, admin.invoke(t, "identity.account.create", map[string]any{
		"username": "app-role-reader", "fullName": "App reader", "initialStatus": "active", "password": password,
	}, true))
	seedTenantRole(t, pool, "tenant-a", "app-base", root.ID, account.ID, []*genidentity.PermissionGrant{
		{Permission: "example.record.list", Effect: "allow", Scope: "ALL"},
	})
	seedTenantRole(t, pool, "tenant-a", "app-projects", root.ID, account.ID, []*genidentity.PermissionGrant{
		{Permission: "project.list", Effect: "allow", Scope: "OWN"},
	})
	user := loginTenantIAM(t, handler, "app-role-reader", "tenant-a")
	token := decodeData[businessmcp.MCPTokenCreated](t, user.invoke(t, "mcp.token.create", map[string]any{
		"name": "reader", "password": password, "days": 1, "allowedCapabilities": []string{"project.list@1.0.0"},
	}, true))
	server := httptest.NewServer(handler)
	defer server.Close()
	client, err := sdk.NewClient(&sdk.Implementation{Name: "app-role-test", Version: "1"}, nil).Connect(ctx,
		&sdk.StreamableClientTransport{Endpoint: server.URL + "/mcp", DisableStandaloneSSE: true, MaxRetries: -1,
			HTTPClient: &http.Client{Transport: appRevocationTransport{workflowBearer{token: token.Secret}}, Timeout: 30 * time.Second}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	const (
		read = "app.project_list.1.0.0"
		get  = "app.mcp_invocation_get.1.0.0"
		list = "app.mcp_invocation_list.1.0.0"
	)
	before := mcpDirectory(t, ctx, client)
	if before[read] == nil || before[get] == nil || before[list] == nil || before["app.example_record_list.1.0.0"] != nil {
		t.Fatal("initial tool visibility does not match this credential")
	}
	call := remoteCall(t, ctx, client, read, contracts.Input{}, "")
	if call.Status != contracts.StatusSucceeded || call.InvocationID == "" {
		t.Fatalf("initial project read: %s %s", call.Status, call.ErrorCode)
	}
	lookup := contracts.Input{"invocationId": call.InvocationID}
	receipt := remoteCall(t, ctx, client, get, lookup, "")
	if receipt.Status != contracts.StatusSucceeded || receipt.Data.(map[string]any)["invocationId"] != call.InvocationID {
		t.Fatal("authorized receipt unavailable")
	}
	checkList := func(want int) {
		t.Helper()
		result := remoteCall(t, ctx, client, list, contracts.Input{}, "")
		if result.Status != contracts.StatusSucceeded {
			t.Fatalf("list failed: %s", result.ErrorCode)
		}
		items := result.Data.(map[string]any)["items"].([]any)
		if len(items) != want || (want == 1 && items[0].(map[string]any)["invocationId"] != call.InvocationID) {
			t.Fatalf("unexpected history, got %d receipts, want %d", len(items), want)
		}
	}
	checkList(1)
	updated, err := pool.Exec(ctx, `UPDATE iam_context_role_grants assignment SET revoked_at=now()
		FROM iam_roles role JOIN iam_active_account_subjects subject ON subject.tenant_id=role.tenant_id
		WHERE role.tenant_id=$1 AND role.code='app-projects' AND subject.account_id=$2
		  AND assignment.tenant_id=role.tenant_id AND assignment.principal_id=subject.principal_id AND assignment.role_id=role.id`,
		"tenant-a", account.ID)
	if err != nil || updated.RowsAffected() != 1 {
		t.Fatalf("revoke project role: %v, %d rows", err, updated.RowsAffected())
	}
	after := mcpDirectory(t, ctx, client)
	if after[read] != nil || after[get] == nil || after[list] == nil || after["app.mcp_context_get.1.0.0"] == nil {
		t.Fatal("role revocation should remove only the project tool")
	}
	if result, err := client.CallTool(ctx, &sdk.CallToolParams{Name: read, Arguments: contracts.Input{}}); err == nil && !result.IsError {
		t.Fatal("previously discovered wire name still callable")
	}
	if result := remoteCall(t, ctx, client, get, lookup, ""); result.Status != contracts.StatusFailed || result.ErrorCode != "not_found" || result.Data != nil {
		t.Fatalf("revoked receipt lookup returned %s %s", result.Status, result.ErrorCode)
	}
	checkList(0)
}
