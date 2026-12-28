package applicationruntime

import (
	"fmt"
	"testing"

	gen "horizon/foundation/gen/identity"
	ar "horizon/foundation/kernel/applicationruntime"
	"horizon/foundation/kernel/capability/contracts"
	"horizon/foundation/system/identity"
)

func BenchmarkApplicationProjection(b *testing.B) {
	service := identity.New(nil, false)
	var definitions []contracts.Definition
	for _, entry := range service.Entries() {
		definitions = append(definitions, entry.Definition)
	}
	for i := len(definitions); i < 400; i++ {
		definitions = append(definitions, contracts.Definition{Name: fmt.Sprintf("unrelated.action.%d", i), Version: "1.0.0", Permission: "other:read"})
	}
	apps, _, err := ar.AssembleDeployment([]ar.ApplicationV2{identity.RuntimeProtocolApplication()}, identity.Entities(), definitions)
	if err != nil {
		b.Fatal(err)
	}
	service.BindCapabilityDefinitions(definitions)
	module := &Module{Applications: apps, Definitions: map[string]contracts.Definition{}}
	for _, d := range definitions {
		module.Definitions[d.Key()] = d
	}
	principal, err := service.NewPrincipal(&gen.AccountRecord{ID: 7}, "tenant", []*gen.PermissionGrant{{Permission: "identity.accounts.read", Effect: "allow"}})
	if err != nil {
		b.Fatal(err)
	}
	ctx := identity.WithPrincipal(b.Context(), principal)
	entry := module.Entries()[0]
	input := contracts.Input{"applicationId": "runtime-protocol"}
	b.ReportAllocs()
	for b.Loop() {
		if _, err := entry.Handler.Execute(ctx, input); err != nil {
			b.Fatal(err)
		}
	}
}
