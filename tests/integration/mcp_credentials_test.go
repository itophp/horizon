//go:build integration

package tests

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"horizon/deployment/database"
	businessmcp "horizon/foundation/integrations/mcp"
)

func TestMCPApplicationCredentialLifecycle(t *testing.T) {
	handler, pool, root := iamFixture(t)
	ctx := t.Context()
	owner := loginTenantIAM(t, handler, root.Username, "tenant-a")
	const password = "TestOnly!2026Secure"
	const ref = "project.list@1.0.0"
	options := decodeData[struct {
		Items []struct{ Value string }
	}](t, owner.invoke(t, "mcp.capability.options", map[string]any{}, true))
	allowed := map[string]bool{}
	for _, item := range options.Items {
		allowed[item.Value] = true
	}
	if !allowed[ref] || !allowed["project.create@1.0.0"] || !allowed["project.create@2.0.0"] ||
		allowed["project.create.persist@1.0.0"] || allowed["mcp.token.list@1.0.0"] ||
		allowed["identity.account.create@1.0.0"] || allowed["ai.job.get@1.0.0"] {
		t.Fatal("credential options did not respect the authorized automation versions")
	}
	create := func(refs any) *httptest.ResponseRecorder {
		t.Helper()
		return owner.invoke(t, "mcp.token.create", map[string]any{
			"name": "application token", "days": 2, "password": password, "allowedCapabilities": refs,
		}, true)
	}
	for _, tc := range []struct {
		refs   any
		status int
	}{
		{nil, 400}, {[]string{}, 400},
		{[]string{"project.list"}, 403},
		{[]string{ref, "project.list@9.9.9"}, 403},
		{[]string{"mcp.token.list@1.0.0"}, 403},
		{[]string{"identity.account.create@1.0.0"}, 403},
		{[]string{"ai.job.get@1.0.0"}, 403},
		{[]string{"project.create.persist@1.0.0"}, 403},
	} {
		if response := create(tc.refs); response.Code != tc.status {
			t.Fatalf("grant %v returned HTTP %d, want %d", tc.refs, response.Code, tc.status)
		}
	}
	refs := []string{ref}
	first := decodeData[businessmcp.MCPTokenCreated](t, create(refs))
	if !strings.HasPrefix(first.Secret, "amcp_") || !slices.Equal(first.Token.AllowedCapabilities, refs) {
		t.Fatal("issued credential lost its scope")
	}
	tokens := decodeData[[]businessmcp.MCPToken](t, owner.invoke(t, "mcp.token.list", map[string]any{}, true))
	if len(tokens) != 1 || tokens[0].ID != first.Token.ID || !slices.Equal(tokens[0].AllowedCapabilities, refs) {
		t.Fatal("invalid grants issued tokens or the list lost the scope")
	}

	// Stripping the CLI header must never turn the token into a personal one.
	server := httptest.NewServer(handler)
	defer server.Close()
	connect := func(secret string) *sdk.ClientSession {
		t.Helper()
		client, err := sdk.NewClient(&sdk.Implementation{Name: "scope-test", Version: "1"}, nil).Connect(ctx,
			&sdk.StreamableClientTransport{Endpoint: server.URL + "/mcp", DisableStandaloneSSE: true, MaxRetries: -1,
				HTTPClient: &http.Client{Transport: workflowBearer{token: secret}, Timeout: 30 * time.Second}}, nil)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = client.Close() })
		tools := mcpDirectory(t, ctx, client)
		if len(tools) != 2 || tools["project_list"] == nil || tools["mcp_context_get"] == nil {
			t.Fatal("personal MCP exposed tools outside the scoped credential")
		}
		for _, name := range []string{"project_create", "mcp_capability_list", "mcp_token_list"} {
			if result, err := client.CallTool(ctx, &sdk.CallToolParams{Name: name, Arguments: map[string]any{}}); err == nil && !result.IsError {
				t.Fatalf("guessed %s succeeded", name)
			}
		}
		if result, err := client.CallTool(ctx, &sdk.CallToolParams{Name: "project_list", Arguments: map[string]any{}}); err != nil || result.IsError {
			t.Fatalf("allowed read failed: %v", err)
		}
		return client
	}
	old := connect(first.Secret)
	replacement := decodeData[businessmcp.MCPTokenCreated](t, owner.invoke(t, "mcp.token.rotate", map[string]any{
		"id": first.Token.ID, "password": password,
	}, true))
	if !strings.HasPrefix(replacement.Secret, "amcp_") || replacement.Secret == first.Secret ||
		!slices.Equal(replacement.Token.AllowedCapabilities, refs) || replacement.Token.ExpiresAt != first.Token.ExpiresAt {
		t.Fatal("rotation failed to replace the secret while preserving scope and expiry")
	}
	if _, err := old.ListTools(ctx, nil); err == nil {
		t.Fatal("rotated token still works")
	}
	current := connect(replacement.Secret)
	_, err := pool.Exec(ctx, "UPDATE mcp_tokens SET allowed_capabilities = '{}' WHERE id = $1", replacement.Token.ID)
	var pgErr *pgconn.PgError
	if !errors.As(err, &pgErr) || pgErr.Code != "23514" {
		t.Fatalf("empty application credential scope not rejected by SQL: %v", err)
	}
	checkSucceeded(t, owner.invoke(t, "mcp.token.revoke", map[string]any{
		"id": replacement.Token.ID, "password": password,
	}, true))
	if _, err := current.ListTools(ctx, nil); err == nil {
		t.Fatal("revoked token still works")
	}
}

func TestMCPApplicationCredentialUpgrade(t *testing.T) {
	handler, pool, root := iamFixture(t)
	ctx := t.Context()
	owner := loginTenantIAM(t, handler, root.Username, "tenant-a")
	token := decodeData[businessmcp.MCPTokenCreated](t, owner.invoke(t, "mcp.token.create", map[string]any{
		"name": "legacy personal token", "password": "TestOnly!2026Secure", "days": 1,
	}, true))
	// Recreate the earlier schema with a historical fixed tool selection.
	if _, err := pool.Exec(ctx, `ALTER TABLE mcp_tokens DROP COLUMN allowed_capabilities;
		ALTER TABLE mcp_call_audits DROP COLUMN invocation_id;
		INSERT INTO mcp_token_tools(token_id,tool) SELECT id,'project_list' FROM mcp_tokens`); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if initialized, err := database.Initialize(ctx, pool.Config().ConnString(), database.Options{SkipAdministrator: true}); err != nil || initialized {
			t.Fatalf("repeat schema upgrade initialized=%t: %v", initialized, err)
		}
	}
	var preserved bool
	if err := pool.QueryRow(ctx, `SELECT allowed_capabilities IS NULL AND revoked_at IS NULL
		FROM mcp_tokens WHERE id = $1`, token.Token.ID).Scan(&preserved); err != nil || !preserved {
		t.Fatalf("existing personal credential changed: %v", err)
	}
}
