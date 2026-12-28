package gateway

import (
	"fmt"
	"testing"

	gen "horizon/foundation/gen/identity"
	"horizon/foundation/kernel/capability/contracts"
	"horizon/foundation/system/identity"
)

func TestInvocationCallerMatchesDiscoveryForCurrentAuthority(t *testing.T) {
	service := identity.New(nil, false)
	definitions := []contracts.Definition{
		{Name: "widget.read", Version: "1.0.0", Permission: "widgets:read"},
		{Name: "widget.detail", Version: "1.0.0", Permission: "widgets:read"},
		{Name: "widget.public", Version: "1.0.0"},
	}
	service.BindCapabilityDefinitions(definitions)
	p, err := service.NewPrincipal(&gen.AccountRecord{ID: 3, IsAdmin: true}, "tenant", []*gen.PermissionGrant{
		{Permission: "widget.read", Effect: "allow"},
		{Permission: "widget.detail", Effect: "allow"},
		{Permission: "widget.detail", Effect: "deny"},
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, d := range definitions {
		got := invocationCaller(p, d)
		if got.Allowed(d.Authority()) != callerOf(p).Allowed(d.Authority()) || got.TenantID != p.TenantID || got.AccountID != p.Account.ID || !got.RestrictAdmin {
			t.Fatalf("caller disagrees with discovery for %s", d.Name)
		}
	}
}

func BenchmarkFreshInvocationCaller(b *testing.B) {
	service := identity.New(nil, false)
	definitions := make([]contracts.Definition, 348)
	grants := make([]*gen.PermissionGrant, len(definitions))
	for i := range definitions {
		name := fmt.Sprintf("example.action.%d", i)
		definitions[i] = contracts.Definition{Name: name, Permission: "example:read", Version: "1.0.0"}
		grants[i] = &gen.PermissionGrant{Permission: name, Effect: "allow", Scope: "ALL"}
	}
	service.BindCapabilityDefinitions(definitions)
	target := definitions[len(definitions)-1]
	b.ReportAllocs()
	for b.Loop() {
		p, err := service.NewPrincipal(&gen.AccountRecord{ID: 3}, "tenant", grants)
		if err != nil {
			b.Fatal(err)
		}
		caller := invocationCaller(p, target)
		if !p.MayInvoke(target) || !caller.Allowed(target.Authority()) {
			b.Fatal("missing grant")
		}
	}
}
