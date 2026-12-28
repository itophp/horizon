package applicationruntime

import (
	"context"
	"encoding/json"
	"testing"

	genidentity "horizon/foundation/gen/identity"
	ar "horizon/foundation/kernel/applicationruntime"
	"horizon/foundation/kernel/capability/contracts"
	"horizon/foundation/system/identity"
)

func protocolProjectionFixture(t *testing.T) (*Module, *identity.Principal) {
	t.Helper()
	service := identity.New(nil, false)
	definitions := []contracts.Definition{}
	for _, entry := range service.Entries() {
		definitions = append(definitions, entry.Definition)
	}
	applications, _, err := ar.AssembleDeployment([]ar.ApplicationV2{identity.RuntimeProtocolApplication()}, identity.Entities(), definitions)
	if err != nil {
		t.Fatal(err)
	}
	definitionMap := map[string]contracts.Definition{}
	for _, definition := range definitions {
		definitionMap[definition.Key()] = definition
	}
	principal := permissionPrincipal(t, &genidentity.AccountRecord{ID: 1}, "tenant", []*genidentity.PermissionGrant{{Permission: "identity.accounts.read", Effect: "allow"}}, definitions...)
	return &Module{Applications: applications, Definitions: definitionMap}, principal
}

func TestProtocolProjectionFiltersUnauthorizedPagesAndProviders(t *testing.T) {
	module, reader := protocolProjectionFixture(t)
	entry := module.Entries()[0]
	result, err := entry.Handler.Execute(identity.WithPrincipal(context.Background(), reader), contracts.Input{"applicationId": "runtime-protocol"})
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(result.Data)
	var allowed ar.ApplicationV2
	if err := json.Unmarshal(raw, &allowed); err != nil {
		t.Fatal(err)
	}
	if len(allowed.Protocol.Pages) != 1 || len(allowed.Protocol.Providers) != 1 {
		t.Fatalf("authorized protocol projection changed: %+v", allowed.Protocol)
	}

	denied, err := identity.NewPrincipal(&genidentity.AccountRecord{ID: 2}, "tenant", nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := entry.Handler.Execute(identity.WithPrincipal(context.Background(), denied), contracts.Input{"applicationId": "runtime-protocol"}); err == nil {
		t.Fatal("protocol application exposed without application permission")
	}
}

func TestAuthenticatedActionsRequireTrustedBuiltInAudience(t *testing.T) {
	module, reader := protocolProjectionFixture(t)
	app := ar.ApplicationV3{ID: "preferences", Source: "builtin:preferences", Permission: ar.AuthenticatedPermission}
	module.Applications = append(module.Applications, ar.ApplicationV2{
		ID: app.ID, Source: app.Source, Permission: app.Permission,
	})
	allowed := contracts.Definition{
		Name: "example.personal.update", Version: "1.0.0", Authorization: contracts.AuthorizationAuthenticated, Tags: []string{contracts.AuthenticatedActionTag},
	}
	untagged := contracts.Definition{Name: "example.other.update", Version: "1.0.0"}
	module.Definitions[allowed.Key()] = allowed
	module.Definitions[untagged.Key()] = untagged

	projected := module.allowedEventTargets(reader, app)
	if !projected(allowed.Key()) || projected(untagged.Key()) {
		t.Fatal("unexpected caller-scoped action projection")
	}
	app.Source = "tenant:preferences"
	if module.allowedEventTargets(reader, app)(allowed.Key()) {
		t.Fatal("a tenant-owned application received a built-in action")
	}
}

func TestAuthenticatedPluginProjectsMemberCommandsWithoutGrants(t *testing.T) {
	member, err := identity.NewPrincipal(&genidentity.AccountRecord{ID: 8}, "tenant", nil)
	if err != nil {
		t.Fatal(err)
	}
	app := widgetApplication()
	app.Source, app.Protocol.Source = "test.plugin", "test.plugin"
	app.Permission, app.Protocol.Permission = ar.AuthenticatedPermission, ar.AuthenticatedPermission
	page := &app.Protocol.Pages[0]
	page.Permission = ar.AuthenticatedPermission
	app.Protocol.Providers[0].Permission = ar.AuthenticatedPermission
	app.Protocol.Navigation = []ar.Navigation{{PageID: page.ID}, {PageID: "widget.admin"}}
	read := contracts.Definition{
		Name: "widget.task.list", Version: "1.0.0", ReadOnly: true,
		Authorization: contracts.AuthorizationAuthenticated, Tags: []string{contracts.AuthenticatedProviderTag},
	}
	create := contracts.Definition{
		Name: "widget.task.create", Version: "1.0.0", Authorization: contracts.AuthorizationAuthenticated,
		Tags: []string{contracts.AuthenticatedActionTag}, Input: contracts.Object(map[string]*contracts.Schema{"name": contracts.Str(1, 50)}),
	}
	edit := contracts.Definition{Name: "widget.task.update", Version: "1.0.0", Permission: "widget:write"}
	module := Module{Applications: []ar.ApplicationV2{app}, Definitions: map[string]contracts.Definition{
		read.Key(): read, create.Key(): create, edit.Key(): edit,
	}}
	page.Root.Layout.Children[0].Component.Events = []ar.EventBinding{
		{Event: "add", Action: "invoke", Target: create.Key()},
		{Event: "edit", Action: "invoke", Target: edit.Key()},
	}
	got := module.projectProtocol(*app.Protocol, member)
	if len(got.Pages) != 1 || len(got.Navigation) != 1 || len(got.Providers) != 1 || got.Providers[0].ID != "widget-list" {
		t.Fatalf("member projection included restricted routes or data: %+v", got)
	}
	component := got.Pages[0].Root.Layout.Children[0].Component
	if len(component.Events) != 1 || component.Events[0].Target != create.Key() {
		t.Fatalf("unexpected member event targets: %+v", component.Events)
	}
	form := ar.AIForms(component)["create"]
	if form.Create.Permission != ar.AuthenticatedPermission || form.Create.Capability.Name != create.Name || form.Edit.Capability.Name != "" {
		t.Fatalf("incorrect form command projection: %+v", form)
	}
	visitor, err := identity.Current(identity.WithAnonymousPrincipal(t.Context()))
	if err != nil {
		t.Fatal(err)
	}
	if len(module.projectProtocol(*app.Protocol, visitor).Pages) != 0 {
		t.Fatal("member page exposed to an anonymous caller")
	}
}

func TestProtocolComponentCommandsUseCurrentCapabilityGrants(t *testing.T) {
	const read, detail, edit, remove = "widget.list", "widget.get", "widget.update", "widget.remove"
	defs := []contracts.Definition{
		{Name: read, Version: "1.0.0", ReadOnly: true, Permission: "widgets:read"},
		{Name: detail, Version: "1.0.0", ReadOnly: true, Permission: "widgets:read"},
		{Name: edit, Version: "1.0.0", Permission: "widgets:write", Input: contracts.Object(nil)},
		{Name: remove, Version: "1.0.0", Permission: "widgets:write", Input: contracts.Object(nil)},
	}
	m := &Module{Definitions: map[string]contracts.Definition{}}
	for _, d := range defs {
		m.Definitions[d.Key()] = d
	}
	node := ar.Node{Type: "component", Component: &ar.ComponentSpec{ID: "grid", Kind: "data-table", Props: map[string]any{
		"delete":           map[string]any{"capability": remove, "version": "1.0.0"},
		"detailCapability": detail, "detailVersion": "1.0.0",
		"forms":      map[string]any{"edit": ar.FormV2{ID: "edit", Edit: ar.Command{Capability: ar.Ref(edit)}}},
		"rowActions": []map[string]any{{"mode": "edit", "permission": edit}, {"mode": "delete", "permission": remove}},
	}}}
	source := ar.ApplicationV3{Pages: []ar.PageV3{{
		ID: "table", Permission: read, Root: ar.Node{Type: "layout", Layout: &ar.LayoutSpec{Children: []ar.Node{node}}},
	}}}
	for _, tc := range []struct {
		action, mode  string
		canReadDetail bool
	}{{edit, "edit", true}, {remove, "delete", false}, {"", "read", true}, {edit, "edit without detail", false}} {
		grants := []*genidentity.PermissionGrant{{Permission: read, Effect: "allow", Scope: "ALL"}}
		if tc.canReadDetail {
			grants = append(grants, &genidentity.PermissionGrant{Permission: detail, Effect: "allow", Scope: "ALL"})
		}
		if tc.action != "" {
			grants = append(grants, &genidentity.PermissionGrant{Permission: tc.action, Effect: "allow", Scope: "ALL"})
		}
		p := permissionPrincipal(t, &genidentity.AccountRecord{ID: 1}, "tenant", grants, defs...)
		projected := m.projectProtocol(source, p)
		if len(projected.Pages) != 1 {
			t.Fatal("readable page hidden")
		}
		props := projected.Pages[0].Root.Layout.Children[0].Component.Props
		if _, ok := props["delete"]; ok != (tc.action == remove) {
			t.Errorf("%s delete projection=%t", tc.mode, ok)
		}
		if _, ok := props["detailCapability"]; ok != tc.canReadDetail {
			t.Errorf("%s detail projection=%t", tc.mode, ok)
		}
		for _, item := range props["rowActions"].([]any) {
			mode := item.(map[string]any)["mode"]
			if mode == "delete" && tc.action != remove || mode == "edit" && !tc.canReadDetail {
				t.Errorf("%s retained %s without its target", tc.mode, mode)
			}
		}
		forms, _ := props["forms"].(map[string]any)
		if _, ok := forms["edit"]; ok != (tc.action == edit && tc.canReadDetail) {
			t.Errorf("%s edit projection=%t", tc.mode, ok)
		}
		if tc.action == edit && forms["edit"] != nil {
			command := forms["edit"].(map[string]any)["edit"].(map[string]any)
			if command["permission"] != edit {
				t.Errorf("policy group used as authorization point: %v", command["permission"])
			}
		}
		for _, ref := range ar.ProtocolPageCapabilityRefs(projected.Pages[0]) {
			if ref.Name != detail && ref.Name != tc.action {
				t.Errorf("projected unavailable capability %s for %q", ref.Name, tc.action)
			}
		}
	}
}
