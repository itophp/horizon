package identity

import (
	"context"
	"errors"
	"testing"
	"time"

	genidentity "horizon/foundation/gen/identity"
	"horizon/foundation/kernel/capability/contracts"
	"horizon/internal/repository/dbgen"
)

func TestAuthorizationRequiresFreshResourceAttributes(t *testing.T) {
	p, err := newPrincipal(&genidentity.AccountRecord{ID: 5}, "tenant-test", "", []*genidentity.PermissionGrant{
		{Permission: "identity.accounts.read", Effect: "allow", Scope: "ALL"},
	}, []string{"identity.accounts.read"})
	if err != nil {
		t.Fatal(err)
	}
	base := AuthorizationInput{Principal: p, Action: "identity.accounts.read", Permission: "identity.accounts.read", Resource: "account", ResourceID: 8, Environment: contracts.OriginHumanUI}
	base.ApplyCapabilityFields(contracts.Definition{Name: base.Action, Entity: base.Resource})
	rules := []authorizationRule{
		{Action: base.Action, Resource: base.Resource, Effect: "require_attribute", Attribute: "environment.origin", Equals: "human-ui"},
		{Action: base.Action, Resource: base.Resource, Effect: "require_attribute", Attribute: "resource.classification", Equals: "public"},
	}
	for _, scenario := range []struct {
		name, value, reason string
		age                 time.Duration
		err                 error
		origin              contracts.Origin
	}{
		{name: "allowed", value: "public", reason: "allowed"},
		{name: "mismatch", value: "restricted", reason: "attribute_mismatch"},
		{name: "stale", value: "public", age: time.Minute, reason: "attribute_unavailable"},
		{name: "failure", value: "public", err: errors.New("not reachable"), reason: "attribute_unavailable"},
		{name: "member agent", value: "public", origin: contracts.OriginAgent, reason: "allowed"},
		{name: "member agent restricted record", value: "restricted", origin: contracts.OriginAgent, reason: "attribute_mismatch"},
		{name: "different origin", value: "public", origin: contracts.OriginAPI, reason: "attribute_mismatch"},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			service := &Service{}
			if err := service.RegisterResourceAttributeProvider("account", func(ctx context.Context, _ *dbgen.Queries, tenant string, resource int64) (ResourceAttributes, error) {
				if tenant != "tenant-test" || resource != 8 {
					t.Fatalf("untrusted provider context: %s/%d", tenant, resource)
				}
				if _, ok := ctx.Deadline(); !ok {
					t.Fatal("provider deadline is missing")
				}
				return ResourceAttributes{ObservedAt: time.Now().Add(-scenario.age), Values: map[string]string{"classification": scenario.value}}, scenario.err
			}); err != nil {
				t.Fatal(err)
			}
			input := base
			if scenario.origin != "" {
				input.Environment = scenario.origin
			}
			decision := decideWithAttributes(input, 7, rules, service.authorizationResourceResolver(t.Context(), nil, input))
			if decision.Reason != scenario.reason || decision.Allowed != (scenario.reason == "allowed") || decision.PolicyVersion != 7 {
				t.Fatalf("unexpected authorization decision: %+v", decision)
			}
		})
	}
	denied := append(append([]authorizationRule{}, rules...), authorizationRule{Action: base.Action, Resource: base.Resource, Effect: "deny"})
	service := &Service{}
	if got := decideWithAttributes(base, 7, denied, service.authorizationResourceResolver(t.Context(), nil, base)); got.Allowed || got.Reason != "policy_deny" {
		t.Fatalf("explicit deny failed to take precedence: %+v", got)
	}
}

func TestAuthorizationOriginBoundaries(t *testing.T) {
	member := &Principal{Account: &genidentity.AccountRecord{ID: 5}, TenantID: "tenant-test"}
	machine := *member
	machine.machine = &machineContext{credentialID: "machine", issuer: member, delegation: &agentDelegation{}}
	worker := *member
	worker.systemCapability = "test.read@1.0.0"
	for _, tc := range []struct {
		name      string
		principal *Principal
		remote    bool
		tag       string
		alias     bool
	}{
		{name: "member", principal: member, alias: true},
		{name: "remote", principal: member, remote: true},
		{name: "delegated machine", principal: &machine},
		{name: "worker", principal: &worker},
		{name: "protocol", principal: member, tag: contracts.TagInteractionProtocol},
		{name: "MCP control", principal: member, tag: contracts.TagRemoteMCPRequired},
	} {
		t.Run(tc.name, func(t *testing.T) {
			d := contracts.Definition{Name: "test.read", Entity: "test", Tags: []string{tc.tag}}
			for _, origin := range []contracts.Origin{contracts.OriginHumanUI, contracts.OriginAgent, contracts.OriginCapability,
				contracts.OriginAPI, contracts.OriginEvent, contracts.OriginAutomation, contracts.OriginWorkflow, contracts.OriginApproval} {
				input := AuthorizationInput{Principal: tc.principal, Action: d.Name, Resource: d.Entity, Environment: origin, RemoteCredential: tc.remote}
				input.ApplyCapabilityFields(d)
				// Machine issuer checks substitute the delegating member after the original credential is bound.
				if tc.principal == &machine {
					input.Principal = member
				}
				for _, expected := range []contracts.Origin{contracts.OriginHumanUI, contracts.OriginAgent, origin} {
					rule := authorizationRule{Action: d.Name, Resource: d.Entity, Effect: "require_attribute", Attribute: "environment.origin", Equals: string(expected)}
					want := expected == origin || (tc.alias && (origin == contracts.OriginHumanUI || origin == contracts.OriginAgent))
					got := decideWithAttributes(input, 3, []authorizationRule{rule}, nil)
					if got.Allowed != want || (!want && got.Reason != "attribute_mismatch") || input.Environment != origin {
						t.Fatalf("%s subject to %s: %+v, want allowed=%t", origin, expected, got, want)
					}
				}
			}
		})
	}
}
