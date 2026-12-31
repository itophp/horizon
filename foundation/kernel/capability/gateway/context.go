package gateway

import (
	"context"
	"horizon/foundation/kernel/capability/contracts"
	"slices"
)

type invocationKey struct{}

// InvocationContext is injected by Gateway, never decoded from business input.
type InvocationContext struct {
	// The immediate, versioned caller and inherited model boundary are
	// populated from the executing context, never from the request.
	ParentCapability    string
	ModelContext        bool
	ExecutionBinding    contracts.ExecutionBinding
	Runtime             *contracts.RuntimeReference
	CausationID         string
	Capability          string
	Version             string
	InvocationID        string
	CorrelationID       string
	Depth               int
	IdempotencyKey      string
	Origin              contracts.Origin
	authorizationOrigin contracts.Origin
	InTransaction       bool
}

// AuthorizationOrigin reports the initiating adapter for data projections,
// including after approval. Origin still describes the immediate invocation.
// This value does not grant a child permission to invoke its parent.
func (meta InvocationContext) AuthorizationOrigin() contracts.Origin {
	if meta.authorizationOrigin != "" {
		return meta.authorizationOrigin
	}
	return meta.Origin
}

func CurrentInvocation(ctx context.Context) (InvocationContext, bool) {
	meta, ok := ctx.Value(invocationKey{}).(InvocationContext)
	return meta, ok
}

func withInvocation(ctx context.Context, meta InvocationContext) context.Context {
	if parent, ok := CurrentInvocation(ctx); ok {
		meta.ParentCapability = parent.Capability + "@" + parent.Version
		meta.authorizationOrigin = parent.AuthorizationOrigin()
	}
	meta.ModelContext = modelContext(ctx)
	return context.WithValue(ctx, invocationKey{}, meta)
}

type remoteMCPKey struct{}

// WithRemoteMCP enables discovery of actions for an authenticated remote MCP
// client. The adapter separately supplies the credential scope to the executor.
func WithRemoteMCP(ctx context.Context) context.Context {
	return context.WithValue(ctx, remoteMCPKey{}, true)
}

func remoteMCP(ctx context.Context) bool {
	return ctx.Value(remoteMCPKey{}) == true
}

type remoteCredentialKey struct{}

// WithRemoteCredential marks bearer-token calls without granting access to
// the MCP app's separate invocation controls.
func WithRemoteCredential(ctx context.Context) context.Context {
	return context.WithValue(ctx, remoteCredentialKey{}, true)
}

func remoteCredential(ctx context.Context) bool {
	return remoteMCP(ctx) || ctx.Value(remoteCredentialKey{}) == true
}

type remoteTargetsKey struct{}

// WithRemoteTargets carries a scoped credential's authorized targets through
// dispatchers where the caller selects a provider or action at run time.
func WithRemoteTargets(ctx context.Context, refs []string) context.Context {
	return context.WithValue(ctx, remoteTargetsKey{}, refs)
}

func AllowsRemoteTarget(ctx context.Context, name, version string) bool {
	refs, scoped := ctx.Value(remoteTargetsKey{}).([]string)
	return !scoped || slices.Contains(refs, name+"@"+version)
}

type modelContextKey struct{}

// WithModelContext carries the model's data boundary into composed invocations.
func WithModelContext(ctx context.Context) context.Context {
	return context.WithValue(ctx, modelContextKey{}, true)
}

func modelContext(ctx context.Context) bool {
	active, _ := ctx.Value(modelContextKey{}).(bool)
	return active
}

// ChildKey identifies an action slot within this invocation. Retries of the
// outer invocation retain its key, while independent calls remain independent.
func ChildKey(ctx context.Context, slot string) string {
	meta, ok := CurrentInvocation(ctx)
	if !ok {
		return ""
	}
	parent := meta.IdempotencyKey
	if parent == "" {
		parent = meta.InvocationID
	}
	return contracts.Digest(contracts.Input{"capability": meta.Capability, "version": meta.Version, "parent": parent, "slot": slot})
}

func inheritRequest(ctx context.Context, r *Request) error {
	meta, ok := CurrentInvocation(ctx)
	if !ok {
		return nil
	}
	if meta.InTransaction {
		return contracts.Invalid("nestedTransaction", "", "")
	}
	// A nested caller cannot impersonate UI or an approved resumption.
	r.Origin = contracts.OriginCapability
	r.TriggerDepth = meta.Depth + 1
	r.CorrelationID = meta.CorrelationID
	r.CausationID = meta.InvocationID
	return nil
}
