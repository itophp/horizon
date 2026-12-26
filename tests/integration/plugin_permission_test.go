//go:build integration

package tests

import (
	"context"
	"encoding/json"
	"horizon/deployment"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
	"horizon/applications/projects"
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

const (
	pluginRead = "plugin.test.project.get"
	pluginMine = "plugin.test.project.mine"
)

func (p extraPermissionPlugin) Manifest() plugin.Manifest {
	return plugin.Manifest{ID: "test.extra", Version: "1.0.0", APIVersion: plugin.APIVersion, Mode: "builtin", Extensions: []string{"capability", "permission"}}
}
func (p extraPermissionPlugin) Register(_ context.Context, r *plugin.Registrar) error {
	for _, entry := range projects.New(p.pool).Entries() {
		if entry.Definition.Name == "project.get" {
			entry.Definition.Name = pluginRead
			entry.Definition.Permission = "plugin_test:read"
			mine := entry
			mine.Definition.Name = pluginMine
			mine.Definition.Permission = ""
			mine.Definition.Authorization = contracts.AuthorizationAuthenticated
			r.Capabilities([]registry.Entry{entry, mine})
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
	builtin := deployment.BuiltinPlugins(governance.New(h.pool, identity.New(h.pool, false), governance.Options{StorageRoot: t.TempDir()}))
	manager := plugin.New(append(builtin.Plugins(), extraPermissionPlugin{pool: h.pool})...)
	if err := manager.Register(context.Background()); err != nil {
		t.Fatal(err)
	}
	iam := identity.New(h.pool, false)
	if err := iam.ConfigurePluginPermissions(manager.Catalog); err != nil {
		t.Fatal(err)
	}
	core := governance.New(h.pool, iam, governance.Options{EncryptionKey: []byte("01234567890123456789012345678901"), StorageRoot: t.TempDir(), PublicWorkspace: "tenant-a"})
	handler, _ := transport.HandlerWithRegistration(app.System{}, core, deployment.WithPlugins(core, manager), iam)
	administrator := loginTenantIAM(t, handler, "root-admin", "tenant-a")
	snapshotResponse := administrator.request(t, "GET", "/api/admin/snapshot", nil, false)
	checkStatus(t, snapshotResponse, 200)
	snapshot := decodeBody[genidentity.AdminSnapshot](t, snapshotResponse)
	found := false
	for _, definition := range snapshot.Catalog {
		switch definition.Code {
		case pluginRead:
			found = true
		case "plugin_test:read", pluginMine, "authenticated":
			t.Fatalf("non-grantable plugin declaration in the role catalog: %s", definition.Code)
		}
	}
	if !found {
		t.Fatal("plugin permission missing from authenticated identity catalog")
	}
	catalog := registry.New((app.CapabilityModules{Core: core, Registration: deployment.WithPlugins(core, manager)}).Entries())
	iam.BindAuthorizationCatalog(catalog)
	if err := catalog.Err(); err != nil {
		t.Fatal(err)
	}
	gw := gateway.New(gateway.Options{Registry: catalog, Identity: iam, Pool: h.pool, Approvals: approval.NewStore(h.pool), Audit: audit.NewStore(h.pool), Events: eventhub.NewStore(h.pool)})
	setRole := func(grants ...*genidentity.PermissionGrant) {
		t.Helper()
		raw, err := json.Marshal(append([]*genidentity.PermissionGrant{}, grants...))
		if err != nil {
			t.Fatal(err)
		}
		tag, err := h.pool.Exec(t.Context(), `UPDATE iam_roles SET grants=$1::jsonb WHERE tenant_id='tenant-a' AND code=$2`, raw, actor.name)
		if err != nil || tag.RowsAffected() != 1 {
			t.Fatalf("update plugin test grants: %s %v", tag, err)
		}
	}
	invoke := func(ctx context.Context, name string) (*contracts.Result, error) {
		return gw.Invoke(ctx, gateway.Request{Name: name, Version: "1.0.0", Input: contracts.Input{"id": projectID}, Origin: contracts.OriginHumanUI})
	}
	// A stale or incorrectly assembled principal cannot bypass an unknown catalog
	// permission merely because it is marked as an administrator.
	unknownAdmin, err := identity.New(nil, false).NewPrincipal(&genidentity.AccountRecord{ID: 9001, IsAdmin: true}, "tenant-a", nil)
	if err != nil {
		t.Fatal(err)
	}
	_, err = invoke(identity.WithPrincipal(t.Context(), unknownAdmin), pluginRead)
	if contracts.Code(err) != "forbidden" {
		t.Fatalf("unknown admin permission: %v", err)
	}
	definitions, err := gw.Definitions(identity.WithPrincipal(context.Background(), unknownAdmin))
	if err != nil {
		t.Fatal(err)
	}
	for _, definition := range definitions {
		if definition.Name == pluginRead {
			t.Fatal("unknown admin permission was discoverable")
		}
	}

	grant := &genidentity.PermissionGrant{Permission: pluginRead, Effect: "allow", Scope: "ALL"}
	setRole(grant)
	result, err := invoke(actor.ctx, pluginRead)
	succeeded(t, result, err)
	// Approval/workflow/trigger execution reconstructs the principal from storage.
	rebuilt, err := iam.PrincipalForTask(context.Background(), "tenant-a", actor.id)
	if err != nil {
		t.Fatal(err)
	}
	if !rebuilt.Can(pluginRead) {
		t.Fatal("reconstructed principal lost plugin permission")
	}
	previous := identity.WithPrincipal(t.Context(), rebuilt)
	setRole()
	rebuilt, err = iam.PrincipalForTask(context.Background(), "tenant-a", actor.id)
	if err != nil {
		t.Fatal(err)
	}
	if rebuilt.Can(pluginRead) || rebuilt.Can(pluginMine) {
		t.Fatal("revoked plugin permission remained effective")
	}
	_, err = invoke(previous, pluginRead)
	if contracts.Code(err) != "forbidden" {
		t.Fatalf("missing permission: %v", err)
	}
	result, err = invoke(previous, pluginMine)
	succeeded(t, result, err)
	outsider := h.account(t, "plugin-outsider")
	result, err = invoke(outsider.ctx, pluginMine)
	rejected(t, result, err, "not_found")

	deny := &genidentity.PermissionGrant{Permission: pluginRead, Effect: "deny", Scope: "ALL"}
	conflict, err := iam.NewPrincipal(rebuilt.Account, "tenant-a", []*genidentity.PermissionGrant{grant, deny})
	if err != nil || conflict.Can(pluginRead) {
		t.Fatalf("explicit deny lost from effective grants: %v", err)
	}
	setRole(deny)
	_, err = invoke(previous, pluginRead)
	if contracts.Code(err) != "forbidden" {
		t.Fatalf("explicit deny: %v", err)
	}
	wrongTenant, err := iam.NewPrincipal(rebuilt.Account, "tenant-other", []*genidentity.PermissionGrant{grant})
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{pluginRead, pluginMine} {
		result, err = invoke(identity.WithPrincipal(t.Context(), wrongTenant), name)
		rejected(t, result, err, "forbidden")
	}
}
