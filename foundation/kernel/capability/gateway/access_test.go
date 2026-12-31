package gateway

import (
	"context"
	"slices"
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

func TestMemberDiscoverySharesPrivateContextAndChecksSessionAndAssistant(t *testing.T) {
	var entries []registry.Entry
	var refs []string
	for _, tag := range []string{contracts.TagPrivateContext, contracts.TagSessionRequired, contracts.TagAssistantRequired} {
		d := contracts.Definition{
			Name: "widget." + tag, Version: "1.0.0", Authorization: contracts.AuthorizationAuthenticated, Tags: []string{tag},
			Layer: contracts.LayerAtomic, ReadOnly: true, Risk: contracts.RiskLow, Approval: contracts.ApprovalAuto,
			Input: contracts.Object(nil), Output: contracts.Object(nil), Executor: "go:widget.mine",
		}
		refs = append(refs, d.Key())
		entries = append(entries, registry.Entry{Definition: d, Handler: contracts.Handler{
			Execute: func(context.Context, contracts.Input) (contracts.Output, error) {
				t.Fatal("agent discovery executed a capability")
				return contracts.Output{}, nil
			},
		}})
	}
	catalog := registry.New(entries)
	if err := catalog.Err(); err != nil {
		t.Fatal(err)
	}
	g := New(Options{Registry: catalog})
	for _, tc := range []struct {
		session, assistant bool
		want               int
	}{{false, false, 1}, {true, false, 2}, {false, true, 2}, {true, true, 3}} {
		var grants []*gen.PermissionGrant
		if tc.assistant {
			grants = []*gen.PermissionGrant{{Permission: "assistant:use", Effect: "allow", Scope: "ALL"}}
		}
		p, err := identity.NewPrincipal(&gen.AccountRecord{ID: 42}, "tenant-a", grants)
		if err != nil {
			t.Fatal(err)
		}
		if tc.session {
			p.TokenHash = "session"
		}
		ctx := identity.WithPrincipal(t.Context(), p)
		for _, discover := range []func(context.Context) ([]contracts.Definition, error){
			g.Definitions, func(ctx context.Context) ([]contracts.Definition, error) { return g.DefinitionsFor(ctx, refs) },
			g.AgentDefinitions, func(ctx context.Context) ([]contracts.Definition, error) { return g.AgentDefinitionsFor(ctx, refs) },
		} {
			items, err := discover(ctx)
			if err != nil || len(items) != tc.want {
				t.Fatalf("agent discovery %+v got %d, %v", tc, len(items), err)
			}
			if len(items) == 0 || !slices.ContainsFunc(items, func(d contracts.Definition) bool { return d.Key() == refs[0] }) {
				t.Fatal("PrivateContext removed a business action")
			}
			for _, item := range items {
				if (item.Key() == refs[1] && !tc.session) || (item.Key() == refs[2] && !tc.assistant) {
					t.Fatalf("agent discovery %+v exposed %s", tc, item.Key())
				}
			}
		}
	}
}
