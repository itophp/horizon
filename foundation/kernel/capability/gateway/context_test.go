package gateway

import (
	"context"
	"horizon/foundation/kernel/capability/contracts"
	"strings"
	"testing"
)

func TestRemoteCredentialRecheck(t *testing.T) {
	digest := strings.Repeat("a", 64)
	for _, key := range []string{"mcp:" + digest[:32], "mcp:1::" + digest, "mcp:1:binding:" + digest, "app:7:" + digest} {
		if !remoteInvocation("", key) || remoteInvocation("inv_parent", key) {
			t.Fatal("wrong credential boundary for a pre-existing approval")
		}
	}
	if !remoteInvocation(remoteCredentialCause, "") || remoteInvocation("", "app:local") || remoteInvocation("", "mcp:local") {
		t.Fatal("remote marker changed a local Agent's origin")
	}
}

func TestAuthorizationOriginPreservesInitiatorWithoutChangingChildOrigin(t *testing.T) {
	for _, origin := range []contracts.Origin{contracts.OriginHumanUI, contracts.OriginAgent, contracts.OriginAPI, contracts.OriginEvent} {
		for _, root := range []InvocationContext{{Origin: origin}, {Origin: contracts.OriginApproval, authorizationOrigin: origin}} {
			root.Capability, root.Version = "parent", "1.0.0"
			ctx := withInvocation(t.Context(), root)
			if parent, _ := CurrentInvocation(ctx); parent.AuthorizationOrigin() != origin || parent.Origin != root.Origin {
				t.Fatal("approval changed the initiating adapter")
			}
			child := withInvocation(ctx, InvocationContext{Origin: contracts.OriginCapability, authorizationOrigin: contracts.OriginHumanUI})
			got, ok := CurrentInvocation(child)
			if !ok || got.AuthorizationOrigin() != origin || got.Origin != contracts.OriginCapability || got.ParentCapability != "parent@1.0.0" {
				t.Fatalf("child did not inherit %s: %+v", origin, got)
			}
		}
	}
}

func TestNestedInvocationCannotResetPolicyOrDepth(t *testing.T) {
	ctx := withInvocation(context.Background(), InvocationContext{InvocationID: "parent", CorrelationID: "trace", Depth: 7, IdempotencyKey: "stable"})
	r := Request{Origin: contracts.OriginApproval, TriggerDepth: 0, CorrelationID: "forged"}
	if err := inheritRequest(ctx, &r); err != nil {
		t.Fatal(err)
	}
	if r.TriggerDepth != 8 || r.CausationID != "parent" || r.CorrelationID != "trace" || r.Origin != contracts.OriginCapability {
		t.Fatalf("untrusted child metadata survived: %+v", r)
	}
	if ChildKey(ctx, "first") != ChildKey(ctx, "first") || ChildKey(ctx, "first") == ChildKey(ctx, "second") {
		t.Fatal("unstable or colliding child key")
	}
	other := withInvocation(context.Background(), InvocationContext{Capability: "other", IdempotencyKey: "stable"})
	if ChildKey(ctx, "first") == ChildKey(other, "first") {
		t.Fatal("different parent capabilities shared a child key")
	}
	ctx = withInvocation(ctx, InvocationContext{InTransaction: true})
	if inheritRequest(ctx, &r) == nil {
		t.Fatal("nested transactional invocation accepted")
	}
}
