package identity

import (
	"context"
	"testing"

	genidentity "horizon/foundation/gen/identity"
	ar "horizon/foundation/kernel/applicationruntime"
	"horizon/foundation/kernel/capability/contracts"
	"horizon/foundation/kernel/capability/registry"
	"horizon/foundation/kernel/plugin"
)

func widgetCapability() registry.Entry {
	definition := contracts.Definition{Layer: contracts.LayerAtomic, Kind: contracts.KindService,
		Name: "widget.item.create", Version: "1.0.0", Title: "Create widget item", Domain: "widget", Entity: "widget",
		Permission: "widget:read", Installation: "com.horizon.widget", Application: "widget", Risk: contracts.RiskLow, Approval: contracts.ApprovalAuto,
		Idempotency: contracts.Idempotency{Required: true, Scope: "tenant+operation+key"}, SuccessEvents: []string{"widget.item.created"},
		Executor: "go:widget.item.create", Input: contracts.Object(map[string]*contracts.Schema{}), Output: contracts.Object(map[string]*contracts.Schema{})}
	return registry.Entry{Definition: definition, Handler: contracts.Handler{Execute: func(context.Context, contracts.Input) (contracts.Output, error) {
		return contracts.Output{}, nil
	}}}
}

func TestPluginPermissionPoliciesAreInstanceScopedAndFailClosed(t *testing.T) {
	policy := plugin.Permission{Code: "widget:read", Module: "business", Function: "widget", Action: "read", ScopeConfigurable: true}
	catalog := plugin.Catalog{Permissions: []plugin.Permission{policy}, Applications: []ar.ApplicationV2{{ID: "widget", Source: "com.horizon.widget", LabelKey: "widget:heading"}}}
	service := New(nil, false)
	if err := service.ConfigurePluginPermissions(catalog); err != nil {
		t.Fatal(err)
	}
	if err := service.ConfigurePluginPermissions(catalog); err != nil {
		t.Fatal(err)
	}
	if err := service.ConfigurePluginPermissions(plugin.Catalog{Permissions: []plugin.Permission{{Code: "widget:read", Module: "business", Function: "widget", Action: "read", TemporaryEligible: true}}, Applications: catalog.Applications}); err == nil {
		t.Fatal("accepted catalog replacement")
	}
	// A plugin capability is a permission point that carries the plugin's policy
	// and application; the declared policy group itself is never grantable.
	service.BindAuthorizationCatalog(registry.New([]registry.Entry{widgetCapability()}))
	if err := service.authorizationCatalog.Err(); err != nil {
		t.Fatal(err)
	}
	definition := service.permissionDefinition("widget.item.create")
	if definition == nil || !definition.ScopeConfigurable || definition.TemporaryEligible || definition.Application != "widget" || definition.ApplicationLabelKey != "widget:heading" || definition.Module != "item" || definition.Action != "create" {
		t.Fatal("plugin capability permission not derived", definition)
	}
	if service.permissionDefinition("widget:read") != nil {
		t.Fatal("plugin policy group became a permission")
	}
	grant := &genidentity.PermissionGrant{Permission: "widget.item.create", Effect: "allow", Scope: "ALL"}
	account := &genidentity.AccountRecord{ID: 42}
	p, err := service.NewPrincipal(account, "tenant-a", []*genidentity.PermissionGrant{grant})
	if err != nil {
		t.Fatal(err)
	}
	if !p.Can("widget.item.create") || !containsString(p.Effective(), "widget.item.create") {
		t.Fatal("configured permission not effective")
	}
	if err := service.validateTenantGrants([]*genidentity.PermissionGrant{grant}); err != nil {
		t.Fatalf("configured permission rejected: %v", err)
	}
	permanent, err := p.permanent()
	if err != nil || !permanent.Can("widget.item.create") {
		t.Fatal("principal rebuild lost plugin catalog")
	}
	other, err := New(nil, false).NewPrincipal(account, "tenant-a", []*genidentity.PermissionGrant{grant})
	if err != nil {
		t.Fatal(err)
	}
	if other.Can("widget.item.create") || containsString(other.Effective(), "widget.item.create") {
		t.Fatal("plugin permission leaked to another identity service")
	}
	if err := New(nil, false).validateTenantGrants([]*genidentity.PermissionGrant{grant}); err == nil {
		t.Fatal("unknown permission accepted")
	}
	admin, err := New(nil, false).NewPrincipal(&genidentity.AccountRecord{ID: 1, IsAdmin: true}, "tenant-a", nil)
	if err != nil {
		t.Fatal(err)
	}
	if admin.Can("widget.item.create") || admin.Can("identity.accounts.read") {
		t.Fatal("administrator flag granted authority without an explicit role")
	}
	denied, err := service.NewPrincipal(account, "tenant-a", []*genidentity.PermissionGrant{grant, {Permission: "widget.item.create", Effect: "deny", Scope: "ALL"}})
	if err != nil {
		t.Fatal(err)
	}
	if denied.Can("widget.item.create") {
		t.Fatal("deny did not override plugin grant")
	}
}
func containsString(items []string, want string) bool {
	for _, item := range items {
		if item == want {
			return true
		}
	}
	return false
}
func TestPluginPermissionCatalogRejectsConflicts(t *testing.T) {
	s := New(nil, false)
	for _, definitions := range [][]plugin.Permission{
		{{Code: "identity.accounts.read", Module: "business", Function: "accounts", Action: "read"}},
		{{Code: "x:read", Module: "business", Function: "y", Action: "read"}},
		{{Code: "x:read", Module: "business", Function: "x", Action: "read"}, {Code: "x:read", Module: "business", Function: "x", Action: "read"}},
	} {
		if err := s.ConfigurePluginPermissions(plugin.Catalog{Permissions: definitions}); err == nil {
			t.Fatal("invalid catalog accepted")
		}
	}
	if s.pluginConfigured || s.permissionDefinition("x:read") != nil {
		t.Fatal("failed configuration published partial policies")
	}
}

func TestCatalogUsesNewestGrantableCapabilityVersion(t *testing.T) {
	older := widgetCapability().Definition
	older.Version, older.Title = "1.9.0", "old"
	current := older
	current.Version, current.Title = "1.10.0", "current"
	startup := current
	startup.Version, startup.Permission, startup.Title = "2.0.0", "", "startup"
	service := New(nil, false)
	service.BindCapabilityDefinitions([]contracts.Definition{current, older, startup})
	if d := service.permissionDefinition(current.Name); d == nil || d.Title != current.Title {
		t.Fatalf("wrong grantable version: %+v", d)
	}
}
