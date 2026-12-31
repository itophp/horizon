package gateway

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strconv"
	"strings"

	"horizon/foundation/kernel/capability/contracts"
	"horizon/foundation/kernel/capability/registry"
	"horizon/foundation/kernel/executionplan"
	"horizon/foundation/kernel/outbox"
	"horizon/foundation/system/identity"
	"horizon/internal/repository/dbgen"

	"github.com/jackc/pgx/v5"
)

type ownedWorkflowRuntime interface {
	OwnedWorkflowInput(context.Context, int64, string) (contracts.Input, error)
}

type ownedWorkflowStepKey struct{}

type ownedWorkflowStep struct {
	task   TaskReference
	parent string
	input  contracts.Input
}

type ownedWorkflowInvocation struct {
	entry         registry.Entry
	binding       contracts.ExecutionBinding
	principal     *identity.Principal
	origin        contracts.Origin
	correlationID string
	causationID   string
	depth         int
}

// AuthorizeOwnedWorkflow verifies the original capability before a durable run starts or resumes.
func (g *Gateway) AuthorizeOwnedWorkflow(ctx context.Context, parent string, input contracts.Input) error {
	p, err := identity.Current(ctx)
	if err != nil {
		return err
	}
	task, _ := CurrentTaskReference(ctx)
	_, err = g.authorizeOwnedWorkflow(ctx, dbgen.New(g.pool), p, ownedWorkflowStep{task, parent, input}, false, false, nil)
	return err
}

// InvokeOwnedWorkflowStep carries the authorized owner through the normal Gateway
// pipeline. Only explicitly private steps inherit the parent's capability origin.
func (g *Gateway) InvokeOwnedWorkflowStep(ctx context.Context, parent string, input contracts.Input, request Request) (*contracts.Result, error) {
	p, err := identity.Current(ctx)
	if err != nil {
		return nil, err
	}
	task, _ := CurrentTaskReference(ctx)
	step := ownedWorkflowStep{task, parent, input}
	owner, err := g.authorizeOwnedWorkflow(ctx, dbgen.New(g.pool), p, step, false, false, nil)
	if err != nil {
		return nil, err
	}
	child, ok := g.registry.Resolve(request.Name, request.Version)
	if !ok || request.Version == "" || !strings.HasPrefix(request.IdempotencyKey, workflowKeyPrefix(task.RunID)) {
		return nil, contracts.Problem("forbidden")
	}
	request.Origin = contracts.OriginWorkflow
	request.CorrelationID = owner.correlationID
	request.CausationID = parent
	request.TriggerDepth = owner.depth + 1
	var selection *contracts.ExecutionBinding
	if slices.Contains(child.Definition.Tags, "internal-only") {
		if err := checkOwnedPrivateStep(owner.entry.Definition, input, child.Definition, request.Input); err != nil {
			return nil, err
		}
		ctx = withInvocation(ctx, InvocationContext{Capability: owner.entry.Definition.Name, Version: owner.entry.Definition.Version,
			InvocationID: parent, CorrelationID: owner.correlationID, Depth: owner.depth, Origin: owner.origin, ExecutionBinding: owner.binding})
		direct := contracts.DefaultExecutionBinding(child.Definition)
		if direct.Plan.Mode != "direct" {
			return nil, contracts.Problem("forbidden")
		}
		selection = &direct
	}
	return g.invoke(context.WithValue(ctx, ownedWorkflowStepKey{}, step), request, selection)
}

func workflowKeyPrefix(runID int64) string {
	return "orch:" + strconv.FormatInt(runID, 10) + ":"
}

func checkOwnedWorkflowStepBinding(ctx context.Context, b contracts.ExecutionBinding) error {
	if _, ok := ctx.Value(ownedWorkflowStepKey{}).(ownedWorkflowStep); ok && b.Plan.Mode != "direct" {
		return contracts.Invalid("planIncompatible", "executor", "direct")
	}
	return nil
}

func checkOwnedPrivateStep(owner contracts.Definition, ownerInput contracts.Input, child contracts.Definition, childInput contracts.Input) error {
	if !slices.Contains(child.Tags, "parent:"+owner.Key()) || child.Permission != "" ||
		child.Installation != owner.Installation || child.Application != owner.Application || child.Entity != owner.Entity {
		return contracts.Problem("forbidden")
	}
	if owner.ResourceAttributeID == "" && child.ResourceAttributeID == "" {
		return nil
	}
	ownerID, ownerPresent := ownerInput[owner.ResourceAttributeID]
	childID, childPresent := childInput[child.ResourceAttributeID]
	if !ownerPresent || !childPresent || ownerID == nil || childID == nil ||
		contracts.Digest(contracts.Input{"resource": ownerID}) != contracts.Digest(contracts.Input{"resource": childID}) {
		return contracts.Problem("forbidden")
	}
	return nil
}

func (g *Gateway) authorizeOwnedWorkflow(ctx context.Context, q *dbgen.Queries, p *identity.Principal, step ownedWorkflowStep, lock, completing bool, decision *identity.AuthorizationDecision) (ownedWorkflowInvocation, error) {
	var owner ownedWorkflowInvocation
	task := step.task
	if task.RunID < 1 || task.TenantID != p.TenantID || task.AccountID != p.Account.ID || task.IdentityBindingID != p.IdentityBindingID ||
		p.Account.ID < 1 || p.MachineCredentialID() != "" || p.AgentDelegationID() != "" || g.identity == nil {
		return owner, contracts.Problem("forbidden")
	}
	row, err := q.ExecutionOwnedWorkflow(ctx, dbgen.ExecutionOwnedWorkflowParams{
		TenantID: task.TenantID, AccountID: task.AccountID, IdentityBindingID: task.IdentityBindingID, RunID: task.RunID, InvocationID: step.parent,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return owner, contracts.Problem("forbidden")
	}
	if err != nil {
		return owner, err
	}
	if (completing && row.RunStatus != "completed") || (!completing && row.RunStatus != "running" && row.RunStatus != "awaiting_approval") ||
		row.InputDigest != contracts.Digest(step.input) {
		return owner, contracts.Problem("forbidden")
	}
	current, err := g.identity.WithReadQueries(q).RefreshTaskPrincipal(ctx, p)
	if err != nil {
		return owner, contracts.Problem("forbidden")
	}
	var actor struct {
		ActingOrganizationID int64  `json:"actingOrganizationId"`
		Portal               string `json:"portal"`
	}
	if json.Unmarshal(row.ActorContext, &actor) != nil || actor.ActingOrganizationID != current.ActingOrganization.OrganizationID ||
		(actor.ActingOrganizationID != 0 && actor.Portal != current.ActingOrganization.Portal) {
		return owner, contracts.Problem("forbidden")
	}
	entry, ok := g.registry.Resolve(row.Capability, row.CapabilityVersion)
	if !ok {
		return owner, contracts.Problem("unavailable")
	}
	b, err := executionplan.Decode(row.Binding, entry.Definition)
	if err != nil || !b.Plan.OwnedWorkflow {
		return owner, contracts.Problem("unavailable")
	}
	d := entry.Definition
	origin := contracts.Origin(row.Origin)
	if !d.AllowsOrigin(origin) || !current.MayInvoke(d) || !invocationCaller(current, d).Allowed(d.Authority()) {
		return owner, contracts.Problem("forbidden")
	}
	if err := checkInputAccess(current, d, step.input); err != nil {
		return owner, err
	}
	request := Request{Name: d.Name, Version: d.Version, Input: step.input, Origin: origin, authorization: decision}
	if origin == contracts.OriginAgent {
		key := ""
		if row.CausationID == "" {
			trace, err := q.CapInvocationTrace(ctx, dbgen.CapInvocationTraceParams{TenantID: p.TenantID, InvocationID: step.parent})
			if err != nil {
				return owner, contracts.Problem("unavailable")
			}
			key = trace.IdempotencyKey
		}
		if remoteInvocation(row.CausationID, key) {
			ctx = WithRemoteCredential(ctx)
		}
	}
	if err := g.checkOwnEntry(ctx, q, current, entry, request, lock); err != nil {
		return owner, err
	}
	return ownedWorkflowInvocation{entry, b, current, origin, row.CorrelationID, row.CausationID, int(row.TriggerDepth)}, nil
}

func (g *Gateway) restoreOwnedWorkflowStep(ctx context.Context, p *identity.Principal, invocationID, parent string) (context.Context, error) {
	if parent == "" {
		return ctx, nil
	}
	run, err := dbgen.New(g.pool).ExecutionOwnedWorkflowForApproval(ctx, dbgen.ExecutionOwnedWorkflowForApprovalParams{
		TenantID: p.TenantID, AccountID: p.Account.ID, InvocationID: invocationID,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return ctx, nil
	}
	if err != nil {
		return ctx, err
	}
	runtime, ok := g.workflowPlans.(ownedWorkflowRuntime)
	if !ok {
		return ctx, contracts.Problem("unavailable")
	}
	task := TaskReference{RunID: run, TenantID: p.TenantID, AccountID: p.Account.ID, IdentityBindingID: p.IdentityBindingID}
	ctx = WithTaskReference(identity.WithPrincipal(ctx, p), task)
	input, err := runtime.OwnedWorkflowInput(ctx, run, parent)
	if err != nil {
		return ctx, err
	}
	return context.WithValue(ctx, ownedWorkflowStepKey{}, ownedWorkflowStep{task, parent, input}), nil
}

// CompleteOwnedWorkflowTx publishes the parent result and its events in the
// transaction that transitions the run to completed. The run lock serializes
// this path with cancellation and with a worker replay.
func (g *Gateway) CompleteOwnedWorkflowTx(ctx context.Context, tx pgx.Tx, parent string, input, data contracts.Input, events []contracts.Event) error {
	p, err := identity.Current(ctx)
	if err != nil {
		return err
	}
	q := dbgen.New(tx)
	task, _ := CurrentTaskReference(ctx)
	var decision identity.AuthorizationDecision
	owner, err := g.authorizeOwnedWorkflow(ctx, q, p, ownedWorkflowStep{task, parent, input}, true, true, &decision)
	if err != nil {
		return err
	}
	d := owner.entry.Definition
	if err := d.Output.ValidateValue(map[string]any(data)); err != nil {
		return err
	}
	projected, err := projectOutput(owner.principal, d, map[string]any(data), decision.MaskedOutput...)
	if err != nil {
		return err
	}
	ids, err := appendEvents(ctx, q, d, events, p.TenantID, outbox.Meta{
		InvocationID: parent, AccountID: p.Account.ID, IdentityBindingID: p.IdentityBindingID,
		CorrelationID: owner.correlationID, CausationID: owner.causationID, Depth: owner.depth,
	})
	if err != nil {
		return err
	}
	raw, err := json.Marshal(storedResult{ExecutionBinding: &owner.binding, Data: projected, EventIDs: ids})
	if err != nil {
		return err
	}
	changed, err := q.ExecutionFinishWorkflow(ctx, dbgen.ExecutionFinishWorkflowParams{
		TenantID: p.TenantID, AccountID: p.Account.ID, InvocationID: parent, Status: string(contracts.StatusSucceeded), Result: raw,
	})
	if err == nil && changed != 1 {
		return contracts.Problem("conflict")
	}
	return err
}
