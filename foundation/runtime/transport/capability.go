package transport

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"time"

	gen "horizon/foundation/gen/capability"
	"horizon/foundation/kernel/approval"
	"horizon/foundation/kernel/audit"
	"horizon/foundation/kernel/capability/contracts"
	"horizon/foundation/kernel/capability/gateway"
	"horizon/foundation/kernel/capability/registry"
	"horizon/foundation/system/governance"
	"horizon/foundation/system/identity"

	"goa.design/goa/v3/security"
)

// capabilityAdapter is the HTTP face of the invocation gateway. It projects
// contracts and audit rows; it never executes business logic itself.
type capabilityAdapter struct {
	gateway  *gateway.Gateway
	registry *registry.Registry
}

func newCapability(g *gateway.Gateway, r *registry.Registry) *capabilityAdapter {
	return &capabilityAdapter{gateway: g, registry: r}
}

func (a *capabilityAdapter) APIKeyAuth(ctx context.Context, _ string, scheme *security.APIKeyScheme) (context.Context, error) {
	principal, err := identity.Current(ctx)
	if err != nil || (principal.MachineCredentialID() != "") != (scheme.Name == "machine_credential") {
		return ctx, capabilityProblem(contracts.Problem("unauthenticated"))
	}
	return ctx, nil
}

func capabilityProblem(err error) error {
	if err == nil {
		return nil
	}
	return &gen.IAMProblem{Code: capabilityErrorCode(err), Issue: issueProjection(governance.PublicIssue(err))}
}

func issueProjection(issue *contracts.ValidationIssue) *gen.ValidationIssue {
	if issue == nil {
		return nil
	}
	out := &gen.ValidationIssue{Reason: issue.Reason}
	if issue.Field != "" {
		out.Field = &issue.Field
	}
	if issue.Constraint != "" {
		out.Constraint = &issue.Constraint
	}
	return out
}

func capabilityErrorCode(err error) string {
	if err == nil {
		return ""
	}
	var coded *contracts.Error
	if errors.As(err, &coded) {
		return coded.Code
	}
	return governance.Code(err)
}

func stamp(value time.Time) string {
	if value.IsZero() {
		return ""
	}
	return value.UTC().Format(time.RFC3339)
}

func (a *capabilityAdapter) Definitions(ctx context.Context, _ *gen.DefinitionsPayload) ([]*gen.CapabilityContract, error) {
	definitions, err := a.gateway.Definitions(ctx)
	if err != nil {
		return nil, capabilityProblem(err)
	}
	out := make([]*gen.CapabilityContract, 0, len(definitions))
	for _, definition := range definitions {
		layer, kind, effect := string(definition.Layer), string(definition.Kind), string(definition.Effect)
		retry := definition.RetrySafe
		anonymous := definition.AllowsAnonymous()
		out = append(out, &gen.CapabilityContract{
			Layer: &layer, Kind: &kind, Effect: &effect, Reads: definition.Reads, Writes: definition.Writes, RetrySafe: &retry,
			AnonymousCallable: &anonymous,
			Authorization:     string(definition.AuthorizationMode()),
			Name:              definition.Name, Version: definition.Version, Title: definition.Title,
			Description: definition.Description, Domain: definition.Domain, Entity: definition.Entity,
			Permission: definition.Authority(), Risk: string(definition.Risk), Approval: string(definition.Approval),
			Idempotent: definition.Idempotency.Required, ReadOnly: definition.ReadOnly,
			Executor: definition.Executor, Tags: definition.Tags, SuccessEvents: definition.SuccessEvents,
			InputSchema: definition.Input.JSON(), OutputSchema: schemaOrEmpty(definition.Output),
		})
	}
	return out, nil
}

func schemaOrEmpty(schema *contracts.Schema) any {
	if schema == nil {
		return map[string]any{}
	}
	return schema.JSON()
}

func (a *capabilityAdapter) Invoke(ctx context.Context, payload *gen.InvokePayload) (*gen.CapabilityResult, error) {
	input, ok := payload.Input.(map[string]any)
	if !ok {
		return nil, capabilityProblem(contracts.Invalid("type", "input", "object"))
	}
	correlation, causation := "", ""
	if payload.CorrelationID != nil {
		correlation = *payload.CorrelationID
	}
	if correlation == "" {
		correlation, _ = ctx.Value(requestCorrelationKey{}).(string)
	}
	if payload.CausationID != nil {
		causation = *payload.CausationID
	}
	version := ""
	if payload.Version != nil {
		version = *payload.Version
	}
	key := ""
	if payload.IdempotencyKey != nil {
		key = *payload.IdempotencyKey
	}
	var runtimeRef *contracts.RuntimeReference
	if payload.Runtime != nil {
		runtimeRef = &contracts.RuntimeReference{ApplicationID: payload.Runtime.ApplicationID, PageID: payload.Runtime.PageID, MetadataVersion: payload.Runtime.MetadataVersion, InstallationRevision: payload.Runtime.InstallationRevision}
		if payload.Runtime.ApplicationVersion != nil {
			runtimeRef.ApplicationVersion = *payload.Runtime.ApplicationVersion
		}
		if payload.Runtime.DefinitionDigest != nil {
			runtimeRef.DefinitionDigest = *payload.Runtime.DefinitionDigest
		}
		if payload.Runtime.CatalogRevision != nil {
			runtimeRef.CatalogRevision = *payload.Runtime.CatalogRevision
		}
	}
	result, err := a.gateway.Invoke(ctx, gateway.Request{
		Runtime: runtimeRef,
		Name:    payload.Name, Version: version, Input: input, IdempotencyKey: key,
		Origin: contracts.OriginHumanUI, CorrelationID: correlation, CausationID: causation,
	})
	if err != nil {
		return nil, capabilityProblem(err)
	}
	return resultProjection(result), nil
}

func (a *capabilityAdapter) InvokeAnonymous(ctx context.Context, payload *gen.InvokeAnonymousPayload) (*gen.CapabilityResult, error) {
	input, ok := payload.Input.(map[string]any)
	if !ok {
		return nil, capabilityProblem(contracts.Invalid("type", "input", "object"))
	}
	key := ""
	if payload.IdempotencyKey != nil {
		key = *payload.IdempotencyKey
	}
	correlation, _ := ctx.Value(requestCorrelationKey{}).(string)
	result, err := a.gateway.InvokeAnonymous(ctx, payload.Name, payload.Version, input, key, correlation)
	if err != nil {
		return nil, capabilityProblem(err)
	}
	return resultProjection(result), nil
}

func (a *capabilityAdapter) InvokeMachine(ctx context.Context, payload *gen.InvokeMachinePayload) (*gen.CapabilityResult, error) {
	input, ok := payload.Input.(map[string]any)
	if !ok {
		return nil, capabilityProblem(contracts.Invalid("type", "input", "object"))
	}
	key := ""
	if payload.IdempotencyKey != nil {
		key = *payload.IdempotencyKey
	}
	correlation, _ := ctx.Value(requestCorrelationKey{}).(string)
	principal, err := identity.Current(ctx)
	if err != nil || principal.MachineCredentialID() == "" {
		return nil, capabilityProblem(contracts.Problem("unauthenticated"))
	}
	origin := contracts.OriginAPI
	if principal.AgentDelegationID() != "" {
		origin = contracts.OriginAgent
	}
	result, err := a.gateway.Invoke(ctx, gateway.Request{
		Name: payload.Name, Version: payload.Version, Input: input, IdempotencyKey: key,
		Origin: origin, CorrelationID: correlation,
	})
	if err != nil {
		return nil, capabilityProblem(err)
	}
	return resultProjection(result), nil
}

func (a *capabilityAdapter) Invocations(ctx context.Context, payload *gen.InvocationsPayload) ([]*gen.CapabilityInvocation, error) {
	items, err := a.gateway.Invocations(ctx, payload.Limit)
	if err != nil {
		return nil, capabilityProblem(err)
	}
	out := make([]*gen.CapabilityInvocation, 0, len(items))
	for i := range items {
		out = append(out, invocationProjection(&items[i]))
	}
	return out, nil
}

func (a *capabilityAdapter) Invocation(ctx context.Context, payload *gen.InvocationPayload) (*gen.CapabilityInvocation, error) {
	item, err := a.gateway.Invocation(ctx, payload.InvocationID)
	if err != nil {
		return nil, capabilityProblem(err)
	}
	return invocationProjection(item), nil
}

func (a *capabilityAdapter) Approvals(ctx context.Context, _ *gen.ApprovalsPayload) ([]*gen.CapabilityApproval, error) {
	items, err := a.gateway.Approvals(ctx)
	if err != nil {
		return nil, capabilityProblem(err)
	}
	principal, err := identity.Current(ctx)
	if err != nil {
		return nil, capabilityProblem(err)
	}
	out := make([]*gen.CapabilityApproval, 0, len(items))
	for i := range items {
		fields, protected := a.gateway.SecureApprovalFields(&items[i], principal)
		if protected && len(fields) == 0 {
			continue
		}
		card := a.approvalProjection(&items[i], principal.Account.ID)
		card.SecureFields = fields
		out = append(out, card)
	}
	return out, nil
}

func (a *capabilityAdapter) Decide(ctx context.Context, payload *gen.DecidePayload) (*gen.CapabilityResult, error) {
	note := ""
	if payload.Note != nil {
		note = *payload.Note
	}
	result, err := a.gateway.DecideWithSecureInput(ctx, payload.ID, payload.Approve, note, payload.SecureInput)
	if err != nil {
		return nil, capabilityProblem(err)
	}
	return resultProjection(result), nil
}

func (a *capabilityAdapter) Events(ctx context.Context, payload *gen.EventsPayload) ([]*gen.CapabilityEvent, error) {
	items, err := a.gateway.Events(ctx, payload.Limit)
	if err != nil {
		return nil, capabilityProblem(err)
	}
	out := make([]*gen.CapabilityEvent, 0, len(items))
	for i := range items {
		event := &items[i]
		deliveries := make([]*gen.EventDelivery, 0, len(event.Deliveries))
		for _, d := range event.Deliveries {
			deliveries = append(deliveries, &gen.EventDelivery{Consumer: d.Consumer, Version: d.Version, Status: d.Status, Attempts: d.Attempts, ErrorCode: d.ErrorCode})
		}
		executions := make([]*gen.EventExecution, 0, len(event.Executions))
		for _, x := range event.Executions {
			calls := make([]*gen.EventInvocation, 0, len(x.Invocations))
			for _, i := range x.Invocations {
				call := &gen.EventInvocation{InvocationID: i.InvocationID, Capability: i.Capability, Version: i.Version, Status: i.Status, ErrorCode: i.ErrorCode, IssueReason: i.IssueReason, ApprovalID: i.ApprovalID, ApprovalStatus: i.ApprovalStatus, Receipts: i.Receipts}
				if i.ApprovalExpiresAt != nil {
					expiry := stamp(*i.ApprovalExpiresAt)
					call.ApprovalExpiresAt = &expiry
				}
				calls = append(calls, call)
			}
			executions = append(executions, &gen.EventExecution{Policy: x.Policy, Version: x.Version, Status: x.Status, Attempts: x.Attempts, ErrorCode: x.ErrorCode, ReviewReason: x.ReviewReason, RunID: x.RunID, RunStatus: x.RunStatus, Invocations: calls})
		}
		out = append(out, &gen.CapabilityEvent{
			DeliveryProtocol: event.DeliveryProtocol, Deliveries: deliveries, Executions: executions,
			EventID: event.EventID, Type: event.Type, AggregateType: event.AggregateType,
			AggregateID: event.AggregateID, Payload: event.Payload, InvocationID: event.InvocationID,
			CorrelationID: event.CorrelationID, CausationID: event.CausationID, Depth: event.Depth,
			CreatedAt: stamp(event.CreatedAt), AiStatus: event.AIStatus, AiPolicy: event.AIPolicy,
			AiRunID: event.AIRunID,
		})
	}
	return out, nil
}

func resultProjection(result *contracts.Result) *gen.CapabilityResult {
	out := &gen.CapabilityResult{
		InvocationID: result.InvocationID, Status: string(result.Status), Data: result.Data,
		EventIds: result.EventIDs, ErrorCode: result.ErrorCode, Issue: issueProjection(result.Issue), TraceID: result.TraceID,
		Replayed: result.Replayed,
	}
	if result.ApprovalID != 0 {
		id := result.ApprovalID
		out.ApprovalID = &id
	}
	return out
}

func invocationProjection(item *audit.Invocation) *gen.CapabilityInvocation {
	return &gen.CapabilityInvocation{
		InvocationID: item.InvocationID, Capability: item.Capability, Version: item.Version,
		Origin: item.Origin, Status: item.Status, Input: rawJSON(item.Input), InputDigest: item.Digest,
		Result: rawJSON(item.Result), ErrorCode: item.ErrorCode, ApprovalID: item.ApprovalID,
		CorrelationID: item.CorrelationID, CausationID: item.CausationID, TriggerDepth: item.Depth,
		DurationMs: int(item.Duration.Milliseconds()), TraceID: item.TraceID,
		CreatedAt: stamp(item.CreatedAt), FinishedAt: stamp(item.FinishedAt),
	}
}

func rawJSON(raw json.RawMessage) any {
	if len(raw) == 0 {
		return nil
	}
	var decoded any
	if err := json.Unmarshal(raw, &decoded); err != nil {
		return nil
	}
	return decoded
}

func (a *capabilityAdapter) approvalProjection(card *approval.Approval, owner int64) *gen.CapabilityApproval {
	return &gen.CapabilityApproval{
		ID: card.ID, InvocationID: card.InvocationID, Capability: card.Capability, Version: card.Version,
		Risk: card.Risk, Approval: card.Kind, Status: card.Status, Arguments: a.redact(card),
		RequestedAt: stamp(card.RequestedAt), ExpiresAt: stamp(card.ExpiresAt), DecidedAt: stamp(card.DecidedAt),
		DecisionNote: card.Note, ExecutionCode: card.ExecutionCode, Mine: card.AccountID == owner,
	}
}

// redact re-projects the reviewed payload through the capability allowlist so a
// message body or any other unbounded field never reaches the response.
func (a *capabilityAdapter) redact(card *approval.Approval) any {
	definition, ok := a.registry.Resolve(card.Capability, card.Version)
	if !ok {
		return map[string]any{}
	}
	var envelope approval.SealedArguments
	if json.Unmarshal(card.Arguments, &envelope) == nil && envelope.Ciphertext != "" {
		return definition.Definition.Redact(envelope.Projection)
	}
	if slices.Contains(definition.Definition.Tags, contracts.TagSealedApprovalInput) {
		return map[string]any{}
	}
	input := contracts.Input{}
	if err := json.Unmarshal(card.Arguments, &input); err != nil {
		return map[string]any{}
	}
	return definition.Definition.Redact(input)
}
