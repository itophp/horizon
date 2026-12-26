//go:build integration

package tests

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
	"horizon/applications/projects"
	"horizon/deployment"
	genidentity "horizon/foundation/gen/identity"
	"horizon/foundation/kernel/approval"
	"horizon/foundation/kernel/audit"
	"horizon/foundation/kernel/capability/contracts"
	"horizon/foundation/kernel/capability/gateway"
	"horizon/foundation/kernel/capability/registry"
	"horizon/foundation/kernel/eventhub"
	"horizon/foundation/kernel/plugin"
	"horizon/foundation/runtime/app"
	"horizon/foundation/runtime/transport"
	"horizon/foundation/system/governance"
	"horizon/foundation/system/identity"
)

type extraPermissionPlugin struct{ pool *pgxpool.Pool }

func (p extraPermissionPlugin) Manifest() plugin.Manifest {
	return plugin.Manifest{ID: "test.extra", Version: "1.0.0", APIVersion: plugin.APIVersion, Mode: "builtin", Extensions: []string{"capability", "permission"}}
}
func (p extraPermissionPlugin) Register(_ context.Context, r *plugin.Registrar) error {
	for _, entry := range projects.New(p.pool).Entries() {
		if entry.Definition.Name == "project.get" {
			entry.Definition.Name = "plugin.test.project.get"
			entry.Definition.Permission = "plugin_test:read"
			r.Capabilities([]registry.Entry{entry})
			r.Permissions(plugin.Permission{Code: "plugin_test:read", Module: "business", Function: "plugin_test", Action: "read"})
			return nil
		}
	}
	return contracts.Problem("not_found")
}
func (extraPermissionPlugin) Start(context.Context) error { return nil }
func (extraPermissionPlugin) Stop(context.Context) error  { return nil }

func TestPluginPermissionGatewayTenantAndDeny(t *testing.T) {
	h := newProjectHarness(t)
	projectID := rowID(t, h.ok(t, h.root, "project.create", map[string]any{"code": "PLUGIN-PERM", "name": "Plugin permission"}))
	actor := h.account(t, "plugin-reader", projects.ReadPermission)
	h.ok(t, h.root, "project.member.add", map[string]any{"projectId": projectID, "accountId": actor.id})
	iam := identity.New(h.pool, false)
	core := governance.New(h.pool, iam, governance.Options{EncryptionKey: []byte("01234567890123456789012345678901"), StorageRoot: t.TempDir(), PublicWorkspace: "tenant-a"})
	builtin := deployment.BuiltinPlugins(core)
	manager := plugin.New(append(builtin.Plugins(), extraPermissionPlugin{pool: h.pool})...)
	if err := manager.Register(context.Background()); err != nil {
		t.Fatal(err)
	}
	if err := iam.ConfigurePluginPermissions(manager.Catalog); err != nil {
		t.Fatal(err)
	}
	handler, _ := transport.HandlerWithRegistration(app.System{}, core, deployment.WithPlugins(core, manager), iam)
	administrator := loginTenantIAM(t, handler, "root-admin", "tenant-a")
	snapshotResponse := administrator.request(t, "GET", "/api/admin/snapshot", nil, false)
	checkStatus(t, snapshotResponse, 200)
	snapshot := decodeBody[genidentity.AdminSnapshot](t, snapshotResponse)
	found := false
	for _, definition := range snapshot.Catalog {
		if definition.Code == "plugin_test:read" {
			t.Fatal("plugin policy group must not be grantable")
		}
		if definition.Code == "plugin.test.project.get" {
			found = true
		}
	}
	if !found {
		t.Fatal("plugin permission missing from authenticated identity catalog")
	}
	catalog := registry.New((app.CapabilityModules{Core: core, Registration: deployment.WithPlugins(core, manager)}).Entries())
	if err := catalog.Err(); err != nil {
		t.Fatal(err)
	}
	gw := gateway.New(gateway.Options{Registry: catalog, Identity: iam, Pool: h.pool, Approvals: approval.NewStore(h.pool), Audit: audit.NewStore(h.pool), Events: eventhub.NewStore(h.pool)})
	account := &genidentity.AccountRecord{ID: actor.id, Status: "active", OrganizationID: h.rootAccount.OrganizationID, DepartmentID: h.rootAccount.DepartmentID}
	invoke := func(tenant string, grants ...*genidentity.PermissionGrant) (*contracts.Result, error) {
		raw, err := json.Marshal(append([]*genidentity.PermissionGrant{}, grants...))
		if err != nil {
			t.Fatal(err)
		}
		if _, err = h.pool.Exec(context.Background(), `UPDATE iam_roles SET grants=$2 WHERE tenant_id=$3 AND code=$1`, actor.name, raw, tenant); err != nil {
			t.Fatal(err)
		}
		principal, err := iam.NewPrincipal(account, tenant, grants)
		if err != nil {
			t.Fatal(err)
		}
		return gw.Invoke(identity.WithPrincipal(context.Background(), principal), gateway.Request{Name: "plugin.test.project.get", Version: "1.0.0", Input: contracts.Input{"id": projectID}, Origin: contracts.OriginHumanUI})
	}
	// A stale or incorrectly assembled principal cannot bypass an unknown catalog
	// permission merely because it is marked as an administrator.
	unknownAdmin, err := identity.New(nil, false).NewPrincipal(&genidentity.AccountRecord{ID: 9001, IsAdmin: true}, "tenant-a", nil)
	if err != nil {
		t.Fatal(err)
	}
	_, err = gw.Invoke(identity.WithPrincipal(context.Background(), unknownAdmin), gateway.Request{Name: "plugin.test.project.get", Version: "1.0.0", Input: contracts.Input{"id": projectID}, Origin: contracts.OriginHumanUI})
	if contracts.Code(err) != "forbidden" {
		t.Fatalf("unknown admin permission: %v", err)
	}
	definitions, err := gw.Definitions(identity.WithPrincipal(context.Background(), unknownAdmin))
	if err != nil {
		t.Fatal(err)
	}
	for _, definition := range definitions {
		if definition.Name == "plugin.test.project.get" {
			t.Fatal("unknown admin permission was discoverable")
		}
	}

	grant := &genidentity.PermissionGrant{Permission: "plugin.test.project.get", Effect: "allow", Scope: "ALL"}
	result, err := invoke("tenant-a", grant)
	succeeded(t, result, err)
	// Approval/workflow/trigger execution reconstructs the principal from storage.
	rebuilt, err := iam.PrincipalForTask(context.Background(), "tenant-a", actor.id)
	if err != nil {
		t.Fatal(err)
	}
	if !rebuilt.Can("plugin.test.project.get") {
		t.Fatal("reconstructed principal lost plugin permission")
	}
	if _, err = h.pool.Exec(context.Background(), `UPDATE iam_roles SET grants='[]' WHERE tenant_id=$1 AND code=$2`, "tenant-a", actor.name); err != nil {
		t.Fatal(err)
	}
	rebuilt, err = iam.PrincipalForTask(context.Background(), "tenant-a", actor.id)
	if err != nil {
		t.Fatal(err)
	}
	if rebuilt.Can("plugin.test.project.get") {
		t.Fatal("revoked plugin permission remained effective")
	}
	_, err = invoke("tenant-a")
	if contracts.Code(err) != "forbidden" {
		t.Fatalf("missing permission: %v", err)
	}
	result, err = invoke("tenant-other", grant)
	rejected(t, result, err, "forbidden")

	// Role grants are additive. A published policy denial takes precedence
	// even when the actor still holds the capability in a tenant role.
	reviewer := policyTestAccount(t, administrator, h.pool, h.rootAccount.ID, "plugin-policy-reviewer", "ALL")
	draft := checkIAMInvocation(t, administrator.invoke(t, "identity.policy.draft", map[string]any{
		"baseVersion": 0, "reason": "Deny the granted plugin action", "rules": []map[string]any{
			{"action": grant.Permission, "resource": "project", "effect": "deny"},
		},
	}, true))
	checkIAMInvocation(t, reviewer.invoke(t, "identity.policy.publish", draft, true))
	result, err = invoke("tenant-a", grant)
	rejected(t, result, err, "forbidden")
}
