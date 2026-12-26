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
	if !projected[allowed.Key()] || projected[untagged.Key()] {
		t.Fatal("unexpected caller-scoped action projection")
	}
	app.Source = "tenant:preferences"
	if module.allowedEventTargets(reader, app)[allowed.Key()] {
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
