package gateway

import (
	"context"
	"testing"

	gen "horizon/foundation/gen/identity"
	"horizon/foundation/kernel/capability/contracts"
	"horizon/foundation/kernel/capability/registry"
	"horizon/foundation/system/identity"
)

func TestMemberDiscoveryRequiresWorkspaceAccount(t *testing.T) {
	d := contracts.Definition{
		Name: "widget.mine", Version: "1.0.0", Authorization: contracts.AuthorizationAuthenticated,
		Layer: contracts.LayerAtomic, ReadOnly: true, Risk: contracts.RiskLow, Approval: contracts.ApprovalAuto,
		Input: contracts.Object(nil), Output: contracts.Object(nil), Executor: "go:widget.mine",
	}
	catalog := registry.New([]registry.Entry{{Definition: d, Handler: contracts.Handler{
		Execute: func(context.Context, contracts.Input) (contracts.Output, error) {
			t.Fatal("catalog discovery executed a capability")
			return contracts.Output{}, nil
		},
	}}})
	if err := catalog.Err(); err != nil {
		t.Fatal(err)
	}
	g := New(Options{Registry: catalog})
	for want, accountID := range []int64{0, 42} {
		p, err := identity.NewPrincipal(&gen.AccountRecord{ID: accountID}, "tenant-a", nil)
		if err != nil {
			t.Fatal(err)
		}
		ctx := identity.WithPrincipal(t.Context(), p)
		for _, discover := range []func(context.Context) ([]contracts.Definition, error){
			g.Definitions, g.AgentDefinitions,
			func(ctx context.Context) ([]contracts.Definition, error) {
				return g.AgentDefinitionsFor(ctx, []string{d.Key()})
			},
		} {
			items, err := discover(ctx)
			if err != nil || len(items) != want {
				t.Fatalf("member discovery for account %d returned %d items: %v", accountID, len(items), err)
			}
		}
	}
}

func TestFieldPoliciesRejectWritesAndProjectNestedOutputWithoutMutation(t *testing.T) {
	principal, err := identity.NewPrincipal(&gen.AccountRecord{ID: 9}, "tenant-a", nil)
	if err != nil {
		t.Fatal(err)
	}
	d := contracts.Definition{InputAccess: []contracts.FieldAccess{{Path: "items.secret", Permission: "article.decide"}}, OutputAccess: []contracts.FieldAccess{{Path: "items.secret", Permission: "article.decide"}}}
	input := contracts.Input{"items": []any{map[string]any{"name": "allowed", "secret": "private"}}}
	if err = checkInputAccess(principal, d, input); err == nil {
		t.Fatal("unauthorized nested write accepted")
	}
	projected, err := projectOutput(principal, d, map[string]any(input))
	if err != nil {
		t.Fatal(err)
	}
	item := projected.(map[string]any)["items"].([]any)[0].(map[string]any)
	if _, ok := item["secret"]; ok {
		t.Fatal("secret exposed")
	}
	if !hasPath(input, []string{"items", "secret"}) {
		t.Fatal("original result mutated")
	}
	if _, err = projectOutput(principal, d, func() {}); err == nil {
		t.Fatal("invalid output silently accepted")
	}
}
