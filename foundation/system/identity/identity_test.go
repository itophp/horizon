package identity

import (
	"context"
	"slices"
	"strings"
	"testing"

	genidentity "horizon/foundation/gen/identity"
	ar "horizon/foundation/kernel/applicationruntime"
	"horizon/foundation/kernel/capability/contracts"
	"horizon/foundation/kernel/capability/registry"
	"horizon/foundation/kernel/plugin"
)

func TestPasswordHashing(t *testing.T) {
	password := "Correct-Horse-2026!"
	first, err := HashPassword(password)
	if err != nil {
		t.Fatal(err)
	}
	second, err := HashPassword(password)
	if err != nil {
		t.Fatal(err)
	}
	if first == second {
		t.Fatal("salt was reused")
	}
	if !VerifyPassword(password, first) || VerifyPassword("wrong", first) || VerifyPassword(password, "not-an-argon-hash") {
		t.Fatal("password verification mismatch")
	}
	if _, err = HashPassword("short"); err == nil {
		t.Fatal("short password accepted")
	}
	if _, err = HashPassword("四个汉字"); err == nil {
		t.Fatal("password policy counted bytes instead of characters")
	}
}
func TestAccountOverridesReplaceRoleScopeAndDenyWins(t *testing.T) {
	account := &genidentity.AccountRecord{ID: 10}
	codes := []string{"identity.accounts.read", "identity.account.delete"}
	roles := []*genidentity.PermissionGrant{{Permission: "identity.accounts.read", Effect: "allow", Scope: "ALL"}, {Permission: "identity.account.delete", Effect: "allow", Scope: "ALL"}}
	overrides := []*genidentity.PermissionGrant{{Permission: "identity.accounts.read", Effect: "allow", Scope: "OWN"}, {Permission: "identity.account.delete", Effect: "deny", Scope: "ALL"}}
	p, err := newPrincipal(account, "tenant-a", "", MergeGrants(roles, overrides), codes)
	if err != nil {
		t.Fatal(err)
	}
	service := &Service{}
	scope, err := service.scope(t.Context(), p, "identity.accounts.read")
	if err != nil || scope.All || scope.OwnID != 10 || scope.TenantID != "tenant-a" {
		t.Fatal("account override did not narrow inherited scope", scope, err)
	}
	if _, err := service.scope(t.Context(), p, "identity.account.delete"); err == nil {
		t.Fatal("explicit denial bypassed")
	}
}
func TestPolicyUnionsRolesAndRejectsMissingContext(t *testing.T) {
	p, err := newPrincipal(&genidentity.AccountRecord{ID: 1}, "t", "", []*genidentity.PermissionGrant{{Permission: "identity.accounts.read", Effect: "allow", Scope: "OWN"}, {Permission: "identity.role.update", Effect: "allow", Scope: "ALL"}}, []string{"identity.accounts.read", "identity.role.update", "identity.account.update"})
	if err != nil {
		t.Fatal(err)
	}
	if !p.Can("identity.accounts.read") || !p.Can("identity.role.update") || p.Can("identity.account.update") {
		t.Fatal("role union is incorrect")
	}
	if _, err = Current(context.Background()); err == nil {
		t.Fatal("untrusted identity accepted")
	}
	if CSRFMatches(p, "") {
		t.Fatal("empty CSRF accepted")
	}
	p.CSRF = "server-nonce"
	if !CSRFMatches(p, "server-nonce") || CSRFMatches(p, "attacker") {
		t.Fatal("CSRF mismatch")
	}
}

func TestEffectiveContextRolesUseWidestAllowWithoutBypassingPolicy(t *testing.T) {
	rows := [][]byte{
		[]byte(`[{"permission":"wide","effect":"allow","scope":"ALL"},{"permission":"narrow","effect":"deny","scope":"ALL"}]`),
		[]byte(`[{"permission":"wide","effect":"allow","scope":"OWN"},{"permission":"narrow","effect":"allow","scope":"OWN"}]`),
		[]byte(`[{"permission":"wide","effect":"deny","scope":"ALL"},{"permission":"blocked","effect":"deny","scope":"ALL"}]`),
	}
	for range 2 {
		grants, err := effectiveRoleGrants(rows)
		if err != nil {
			t.Fatal(err)
		}
		principal, err := newPrincipal(&genidentity.AccountRecord{ID: 7}, "tenant", "", grants, []string{"wide", "narrow", "blocked"})
		if err != nil {
			t.Fatal(err)
		}
		service := &Service{}
		wide, err := service.scope(t.Context(), principal, "wide")
		if err != nil || !wide.All {
			t.Fatalf("widest allowed scope was lost: %+v %v", wide, err)
		}
		narrow, err := service.scope(t.Context(), principal, "narrow")
		if err != nil || narrow.All || narrow.OwnID != 7 || principal.Can("blocked") {
			t.Fatalf("role union exceeded the allowed scope: %+v %v", narrow, err)
		}
		decision := decideWithAttributes(AuthorizationInput{Principal: principal, Action: "list", Resource: "records", Permission: "wide"},
			1, []authorizationRule{{Action: "list", Resource: "records", Effect: "deny"}}, nil)
		if decision.Allowed || decision.Reason != "policy_deny" {
			t.Fatalf("role union overrode a policy denial: %+v", decision)
		}
		slices.Reverse(rows)
	}
}

func TestRolePreviewRevisionUsesGrantSets(t *testing.T) {
	read := &genidentity.PermissionGrant{Permission: "read", Effect: "allow", Scope: "OWN"}
	create := &genidentity.PermissionGrant{Permission: "create", Effect: "allow", Scope: "ALL"}
	current := &genidentity.RoleRecord{ID: 3, Grants: []*genidentity.PermissionGrant{read, create}}
	proposed := &RoleInput{ID: 3, Grants: []*genidentity.PermissionGrant{create, read}}
	revision := roleRevision(current, proposed)
	slices.Reverse(current.Grants)
	slices.Reverse(proposed.Grants)
	if roleRevision(current, proposed) != revision || len(grantDifference(current.Grants, proposed.Grants)) != 0 {
		t.Fatal("reordering grants changed the confirmed role")
	}
	proposed.Grants[0] = &genidentity.PermissionGrant{Permission: "read", Effect: "allow", Scope: "ALL"}
	if roleRevision(current, proposed) == revision {
		t.Fatal("an expanded scope matched the old preview")
	}
}

// permissionFixture covers the application and module rules of the tree: kernel
// domains with fixed or derived modules, multi-segment domain prefixes, plugin
// capabilities and a capability that is gated without a policy group.
func permissionFixture() []registry.Entry {
	define := func(name, domain, policy, installation, application string, readOnly bool) registry.Entry {
		definition := contracts.Definition{Layer: contracts.LayerAtomic, Kind: contracts.KindService,
			Name: name, Version: "1.0.0", Title: "Title " + name, Description: "Description " + name,
			Domain: domain, Entity: "record", Permission: policy, Installation: installation, Application: application,
			Risk: contracts.RiskLow, Approval: contracts.ApprovalAuto, ReadOnly: readOnly, Executor: "go:" + name,
			Input: contracts.Object(map[string]*contracts.Schema{}), Output: contracts.Object(map[string]*contracts.Schema{})}
		if policy == "" {
			definition.Authorization = contracts.AuthorizationAuthenticated
		}
		if !readOnly {
			definition.Idempotency = contracts.Idempotency{Required: true, Scope: "tenant+operation+key"}
			definition.SuccessEvents = []string{name + ".succeeded"}
		}
		return registry.Entry{Definition: definition, Handler: contracts.Handler{Execute: func(context.Context, contracts.Input) (contracts.Output, error) {
			return contracts.Output{}, nil
		}}}
	}
	return []registry.Entry{
		define("identity.account.create", "identity", "accounts:create", "system.identity", "", false),
		define("identity.accounts.read", "identity", "accounts:read", "", "", true),
		define("identity.roles.read", "identity", "roles:read", "", "", true),
		define("identity.login.freeze", "identity", "accounts:security", "", "", false),
		define("project.plan.create", "projects", "projects:write", "com.horizon.projects", "projects", false),
		define("project.create", "projects", "projects:write", "com.horizon.projects", "projects", false),
		define("mail.message.send", "mail", "mail:send", "builtin:mail", "mail", false),
		define("application.runtime.definition.rebase.check", "runtime", "applications:design", "", "", true),
		define("application.runtime.list", "runtime", "applications:read", "", "", true),
		define("settings.draft.publish", "settings", "settings:publish", "", "", false),
		define("dictionary.options.read", "dictionaries", "dictionaries:use", "", "", true),
		define("execution.plan.bind", "executionplans", "executionPlans:bind", "", "", false),
		define("application.runtime.page.resolve", "runtime", "", "", "", true),
	}
}

func TestPermissionCatalogIsCapabilitiesPlusMetaPermissions(t *testing.T) {
	service := New(nil, false)
	if err := service.ConfigurePluginPermissions(plugin.Catalog{
		Permissions:  []plugin.Permission{{Code: "mail:send", Module: "mail", Function: "mail", Action: "send"}},
		Applications: []ar.ApplicationV2{{ID: "projects", Source: "com.horizon.projects", LabelKey: "projects:heading"}},
	}); err != nil {
		t.Fatal(err)
	}
	service.BindAuthorizationCatalog(registry.New(permissionFixture()))
	if err := service.authorizationCatalog.Err(); err != nil {
		t.Fatal(err)
	}
	byCode := map[string]*genidentity.PermissionDefinition{}
	for _, definition := range service.permissionCatalog() {
		if _, duplicate := byCode[definition.Code]; duplicate {
			t.Fatal("duplicate permission", definition.Code)
		}
		byCode[definition.Code] = definition
	}
	// Kernel authorities that are not one capability stay grantable.
	for _, code := range []string{"access:manage", "temporary:approve", "capability:approve", "assistant:use"} {
		if byCode[code] == nil {
			t.Fatalf("meta permission missing: %s", code)
		}
	}
	// Resource:action codes, including every create/read/update/delete item, are gone.
	for _, code := range []string{"accounts:read", "accounts:create", "accounts:update", "accounts:delete", "roles:read", "projects:write", "mail:send", "settings:publish", "dictionaries:use", "applications:design", "accounts:security", "mcp:revoke"} {
		if byCode[code] != nil {
			t.Fatalf("legacy permission is still grantable: %s", code)
		}
	}
	// Capabilities gated by other means never become permission points.
	if byCode["application.runtime.page.resolve"] != nil {
		t.Fatal("capability without policy group became a permission point")
	}
	want := map[string][4]string{
		"identity.account.create":                     {"identity", "admin:permissions.apps.identity", "account", "create"},
		"identity.accounts.read":                      {"identity", "admin:permissions.apps.identity", "account", "read"},
		"identity.login.freeze":                       {"identity", "admin:permissions.apps.identity", "login", "freeze"},
		"project.plan.create":                         {"projects", "projects:heading", "plan", "create"},
		"project.create":                              {"projects", "projects:heading", "project", "create"},
		"mail.message.send":                           {"mail", "admin:permissions.apps.mail", "message", "send"},
		"application.runtime.definition.rebase.check": {"applications", "admin:permissions.apps.applications", "definition", "check"},
		"application.runtime.list":                    {"applications", "admin:permissions.apps.applications", "application", "list"},
		"settings.draft.publish":                      {"system", "admin:permissions.apps.system", "settings", "publish"},
		"dictionary.options.read":                     {"system", "admin:permissions.apps.system", "dictionary", "read"},
		"execution.plan.bind":                         {"orchestration", "admin:permissions.apps.orchestration", "plan", "bind"},
	}
	for code, expected := range want {
		definition := byCode[code]
		if definition == nil {
			t.Fatalf("capability permission missing: %s", code)
		}
		if definition.Application != expected[0] || definition.ApplicationLabelKey != expected[1] || definition.Module != expected[2] || definition.Action != expected[3] {
			t.Fatalf("unexpected tree placement for %s: %s/%s/%s/%s", code, definition.Application, definition.ApplicationLabelKey, definition.Module, definition.Action)
		}
		if definition.Title != "Title "+code {
			t.Fatalf("title not taken from the capability: %s", code)
		}
	}
	// Scope and temporary eligibility follow the policy group of the capability.
	if d := byCode["identity.account.create"]; !d.ScopeConfigurable || !d.TemporaryEligible {
		t.Fatal("identity directory policy lost")
	}
	if d := byCode["identity.roles.read"]; d.ScopeConfigurable || !d.TemporaryEligible {
		t.Fatal("role read policy lost")
	}
	if d := byCode["settings.draft.publish"]; d.ScopeConfigurable || d.TemporaryEligible {
		t.Fatal("management capability became scoped or temporary")
	}
	if d := byCode["dictionary.options.read"]; !d.ScopeConfigurable || !d.TemporaryEligible {
		t.Fatal("dictionary use policy lost")
	}
	if d := byCode["mail.message.send"]; d.ScopeConfigurable || d.TemporaryEligible {
		t.Fatal("plugin policy group was not applied")
	}
	// The catalog is ordered for a stable tree: application, module, code.
	catalog := service.permissionCatalog()
	for i := 1; i < len(catalog); i++ {
		previous, current := catalog[i-1], catalog[i]
		if previous.Application > current.Application || previous.Application == current.Application && (previous.Module > current.Module || previous.Module == current.Module && previous.Code > current.Code) {
			t.Fatalf("catalog is not ordered at %d: %s before %s", i, previous.Code, current.Code)
		}
	}
	// Grants are capability names; legacy codes are rejected when written.
	if err := service.validateTenantGrants([]*genidentity.PermissionGrant{{Permission: "accounts:read", Effect: "allow", Scope: "ALL"}}); err == nil {
		t.Fatal("legacy permission accepted as a grant")
	}
	if err := service.validateTenantGrants([]*genidentity.PermissionGrant{{Permission: "project.plan.create", Effect: "allow", Scope: "ALL"}}); err != nil {
		t.Fatalf("capability permission rejected: %v", err)
	}
	p, err := service.NewPrincipal(&genidentity.AccountRecord{ID: 7}, "tenant-a", []*genidentity.PermissionGrant{{Permission: "project.plan.create", Effect: "allow", Scope: "ALL"}})
	if err != nil {
		t.Fatal(err)
	}
	entry, ok := service.authorizationCatalog.Resolve("project.plan.create", "1.0.0")
	if !ok || !p.MayInvoke(entry.Definition) {
		t.Fatal("capability grant does not authorize the capability")
	}
	if other, _ := service.authorizationCatalog.Resolve("project.create", "1.0.0"); p.MayInvoke(other.Definition) {
		t.Fatal("grant leaked to a sibling capability of the same policy group")
	}
	if p.Can("project.update") {
		t.Fatal("policy group is still a permission")
	}
}

func TestMemberAccessDoesNotGrantAnAuthority(t *testing.T) {
	service := New(nil, false)
	service.BindAuthorizationCatalog(registry.New(permissionFixture()))
	member, err := service.NewPrincipal(&genidentity.AccountRecord{ID: 1}, "tenant", nil)
	if err != nil {
		t.Fatal(err)
	}
	d, ok := service.authorizationCatalog.Resolve("application.runtime.page.resolve", "1.0.0")
	if !ok || !member.MayInvoke(d.Definition) || member.Can(d.Definition.Name) || len(member.Effective()) != 0 {
		t.Fatal("a workspace member must be able to invoke without receiving a grant")
	}
	if err := service.validateTenantGrants([]*genidentity.PermissionGrant{{Permission: d.Definition.Name, Effect: "allow", Scope: "ALL"}}); err == nil {
		t.Fatal("member capability was grantable")
	}
	for _, p := range []*Principal{
		{}, {TenantID: "tenant", Account: &genidentity.AccountRecord{}},
		{TenantID: "tenant", Account: &genidentity.AccountRecord{}, anonymous: true},
		{TenantID: "tenant", Account: &genidentity.AccountRecord{ID: 1}, machine: &machineContext{credentialID: "service"}},
	} {
		if p.MayInvoke(d.Definition) {
			t.Fatal("an unscoped, system, anonymous or machine identity obtained member access")
		}
	}
	protected, ok := service.authorizationCatalog.Resolve("identity.accounts.read", "1.0.0")
	if !ok || member.MayInvoke(protected.Definition) {
		t.Fatal("membership expanded granted capabilities")
	}
}

func TestStaticCatalogOnlyHoldsMetaPermissions(t *testing.T) {
	catalog := PermissionCatalog()
	if len(catalog) != len(metaPermissions) {
		t.Fatal("unexpected static catalog", len(catalog))
	}
	for _, definition := range catalog {
		if !strings.Contains(definition.Code, ":") {
			t.Fatal("static catalog must only hold meta permissions", definition.Code)
		}
	}
	if permissionDefinition("identity.accounts.read") != nil {
		t.Fatal("legacy permission returned by the static catalog")
	}
	if len(Permissions) != len(metaPermissions) {
		t.Fatal("unexpected static permission codes", Permissions)
	}
}
