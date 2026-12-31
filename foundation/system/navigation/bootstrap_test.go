package navigation

import (
	"context"
	"slices"
	"testing"

	genidentity "horizon/foundation/gen/identity"
	"horizon/foundation/kernel/capability/contracts"
	"horizon/foundation/kernel/capability/registry"
	"horizon/foundation/system/identity"
	"horizon/internal/repository/dbgen"
)

func TestNavigationVersionsPreserveManagementGrant(t *testing.T) {
	r := registry.New(New(nil).Entries())
	if r.Err() != nil {
		t.Fatal(r.Err())
	}
	management, ok := r.Resolve("navigation.menu.read", version)
	if !ok || management.Definition.AuthorizationMode() != contracts.AuthorizationAuthorized || management.Definition.Authority() != "navigation.menu.read" {
		t.Fatalf("management grant changed: %+v", management.Definition)
	}
	startup, ok := r.Resolve("navigation.menu.read", BootstrapVersion)
	if !ok || startup.Definition.AuthorizationMode() != contracts.AuthorizationAuthenticated || startup.Definition.Authority() != "" ||
		!startup.Definition.AllowsOrigin(contracts.OriginAgent) || startup.Definition.AllowsAnonymous() {
		t.Fatalf("unexpected startup authority: %+v", startup.Definition)
	}
	member := &identity.Principal{TenantID: "current", Account: &genidentity.AccountRecord{ID: 1}}
	if !member.MayInvoke(startup.Definition) || member.MayInvoke(management.Definition) {
		t.Fatal("a member without grants must only have access to the bootstrap version")
	}
	caller := contracts.Caller{Grants: []string{"navigation.menu.read"}}
	found := r.DiscoverAutomated(caller)
	if !slices.ContainsFunc(found, func(d contracts.Definition) bool { return d.Key() == startup.Definition.Key() }) ||
		!slices.EqualFunc(found, r.Discover(caller), func(a, b contracts.Definition) bool { return a.Key() == b.Key() }) {
		t.Fatal("member navigation must resolve the same versions through both channels")
	}
}

func TestReadBootstrapProjectsTheNavigationContract(t *testing.T) {
	m := New(nil)
	m.AttachRuntimeNavigation(func(_ context.Context, p *identity.Principal, _ dbgen.DBTX) (Bootstrap, error) {
		if p.TenantID != "current" {
			t.Fatalf("unexpected trusted tenant: %q", p.TenantID)
		}
		return Bootstrap{
			Items:  []MenuItem{{Key: "app/list", Route: "/app"}},
			Routes: []Route{{ApplicationID: "app", PageID: "detail", Route: "/app/:id"}},
		}, nil
	})
	if _, err := m.readBootstrap(t.Context(), nil); contracts.Code(err) != "unauthenticated" {
		t.Fatalf("accepted an unauthenticated request: %v", err)
	}
	p := &identity.Principal{TenantID: "current", Account: &genidentity.AccountRecord{ID: 1}}
	result, err := m.readBootstrap(identity.WithPrincipal(t.Context(), p), nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := bootstrapDefinition().Output.ValidateValue(result.Data); err != nil {
		t.Fatal(err)
	}
}

func TestConsoleMenuOrderKeepsTheDefaultOrderForUnrankedItems(t *testing.T) {
	result := Bootstrap{Items: []MenuItem{{Key: "first"}, {Key: "second"}, {Key: "third"}}}
	completeBootstrap(&result, map[string]int{"third": 1, "missing": 2}, func(string) bool { return false })
	var keys []string
	for _, item := range result.Items {
		keys = append(keys, item.Key)
	}
	if !slices.Equal(keys, []string{"third", "first", "second"}) {
		t.Fatal(keys)
	}
}
