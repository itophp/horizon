package orchestration

import (
	"context"
	"encoding/json"
	"errors"
	"github.com/jackc/pgx/v5/pgtype"
	"horizon/foundation/system/governance"
	"slices"
	"strings"

	"github.com/jackc/pgx/v5"
	"horizon/foundation/kernel/capability/contracts"
	"horizon/foundation/kernel/capability/gateway"
	"horizon/foundation/system/identity"
	"horizon/internal/repository/dbgen"
)

// ValidatePlanReference accepts only registered immutable workflow references.
// An unconditional or mutually exclusive native result preserves the I/O contract.
func (e *Engine) ValidatePlanReference(ctx context.Context, target contracts.Definition, ref string) (string, error) {
	return e.ValidatePlanWithQueries(ctx, dbgen.New(e.Core.Pool), target, ref)
}
func (e *Engine) ValidatePlanWithQueries(ctx context.Context, q *dbgen.Queries, target contracts.Definition, ref string) (string, error) {
	d, ok := e.definitions[ref]
	if !ok || e.registry == nil {
		return "", contracts.Problem("unavailable")
	}
	if e.privateWorkflow(d) {
		return "", contracts.Problem("forbidden")
	}
	if err := d.ValidateWithGraphs(e.registry, e.graphs); err != nil {
		return "", contracts.Invalid("workflowDefinition", "", "")
	}
	if target.TransientResult || target.Layer != contracts.LayerAtomic || !target.AllowsOrigin(contracts.OriginWorkflow) {
		return "", contracts.Invalid("workflowTarget", "", "")
	}
	if contracts.Digest(contracts.Input{"schema": d.Input}) != contracts.Digest(contracts.Input{"schema": target.Input}) {
		return "", contracts.Invalid("planInputSchema", "", "")
	}
	p, err := identity.Current(ctx)
	if err != nil {
		return "", err
	}
	result := []string{}
	for _, s := range d.Steps {
		if s.Agent != nil {
			if !e.planAgentToolsAllowed(s, p, target.Key()) {
				return "", contracts.Problem("forbidden")
			}
			continue
		}
		if s.Graph != nil {
			graph, err := e.graphDefinition(s.Graph)
			if err != nil {
				return "", err
			}
			if err = e.authorizeGraph(ctx, graph); err != nil {
				return "", err
			}
			continue
		}
		entry, ok := e.registry.Resolve(s.Capability, s.Version)
		if !ok || s.Compensation != nil || entry.Definition.TransientResult || !p.MayInvoke(entry.Definition) || !entry.Definition.AllowsOrigin(contracts.OriginWorkflow) || slices.Contains(entry.Definition.Tags, "internal-only") || slices.Contains(entry.Definition.Tags, "system-only") {
			return "", contracts.Problem("forbidden")
		}
		if target.ReadOnly && !entry.Definition.ReadOnly {
			return "", contracts.Invalid("readOnlyPlan", "", "")
		}
		if s.CallMode == "invoke_native" {
			if entry.Definition.Key() != target.Key() || s.Poll != nil || s.MaxAttempts > 1 {
				return "", contracts.Invalid("nativeStep", "", "")
			}
			result = append(result, s.ID)
		} else if entry.Definition.Key() == target.Key() {
			return "", contracts.Invalid("recursiveTarget", "", "")
		}
	}
	if len(result) == 0 {
		return "", contracts.Invalid("nativeStepMissing", "", "")
	}
	// Result must follow every node; deterministic specs already validate edges.
	deps := map[string][]string{}
	for _, s := range d.Steps {
		deps[s.ID] = append(deps[s.ID], s.DependsOn...)
		for _, m := range s.Input {
			if m.From != "input" {
				deps[s.ID] = append(deps[s.ID], m.From)
			}
		}
		if s.When != nil {
			deps[s.ID] = append(deps[s.ID], s.When.From)
		}
	}
	var visits func(string, string) bool
	visits = func(node, want string) bool {
		for _, dep := range deps[node] {
			if dep == want || visits(dep, want) {
				return true
			}
		}
		return false
	}
	if len(result) > 1 {
		var group *When
		for _, s := range d.Steps {
			if slices.Contains(result, s.ID) {
				if s.When == nil {
					return "", contracts.Invalid("resultCondition", "", "")
				}
				if group == nil {
					group = s.When
				} else if group.From != s.When.From || group.Field != s.When.Field {
					return "", contracts.Invalid("resultConditionSource", "", "")
				}
			}
		}
	}
	for _, s := range d.Steps {
		if slices.Contains(result, s.ID) {
			continue
		}
		covered := false
		for _, id := range result {
			if visits(id, s.ID) {
				covered = true
			}
		}
		if !covered {
			return "", contracts.Invalid("stepDisconnected", "", "")
		}
	}
	if err = e.planDependencies(ctx, q, p.TenantID, target.Key(), ref, map[string]bool{}); err != nil {
		return "", err
	}
	return d.Hash(), nil
}

func (e *Engine) planAgentToolsAllowed(step Step, p *identity.Principal, target string) bool {
	if step.Agent.Output == nil || !p.Can("assistant:use") {
		return false
	}
	for _, key := range step.Agent.Tools {
		name, version, _ := strings.Cut(key, "@")
		entry, ok := e.registry.Resolve(name, version)
		d := entry.Definition
		if !ok || key == target || !d.ReadOnly || d.TransientResult || d.Layer != contracts.LayerAtomic ||
			d.Risk != contracts.RiskLow || d.Approval != contracts.ApprovalAuto || !d.AllowsOrigin(contracts.OriginAgent) ||
			!p.MayInvoke(d) ||
			slices.Contains(d.Tags, "system-only") || slices.Contains(d.Tags, "internal-only") {
			return false
		}
		if p.MachineCredentialID() != "" && (!gateway.MachineDirectEntry(entry) || !p.MachineAllowsCapability(d, contracts.OriginAgent)) {
			return false
		}
	}
	return true
}

func (e *Engine) StartPlanTx(ctx context.Context, tx pgx.Tx, b contracts.ExecutionBinding, in contracts.Input) (int64, error) {
	p, err := identity.Current(ctx)
	if err != nil {
		return 0, err
	}
	if b.Plan.Mode == "graph" {
		if p.MachineCredentialID() != "" {
			return 0, contracts.Problem("forbidden")
		}
		return e.startGraphPlanTx(ctx, tx, b, in)
	}
	d, ok := e.definitions[b.Plan.ImplementationRef]
	if !ok || d.Hash() != b.Plan.WorkflowHash {
		return 0, contracts.Problem("unavailable")
	}
	target, ok := e.registry.Resolve(b.Plan.CapabilityID, b.Plan.CapabilityVersion)
	if !ok {
		return 0, contracts.Problem("unavailable")
	}
	if b.Plan.OwnedWorkflow {
		if err := e.checkOwnedStart(ctx, tx, p, target.Definition, b); err != nil {
			return 0, err
		}
		name, version, _ := strings.Cut(b.Plan.ImplementationRef, "@")
		out, err := e.startTx(ctx, tx, contracts.Input{"flow": name, "version": version, "input": map[string]any(in)}, runCapabilityOwned, "")
		if err != nil {
			return 0, err
		}
		id, ok := out.Data.(map[string]any)["runId"].(int64)
		if !ok {
			return 0, contracts.Invalid("type", "runId", "integer")
		}
		return id, nil
	}
	hash, err := e.ValidatePlanWithQueries(ctx, dbgen.New(tx), target.Definition, b.Plan.ImplementationRef)
	if err != nil {
		return 0, err
	}
	if hash != b.Plan.WorkflowHash {
		return 0, contracts.Invalid("planHash", "", "")
	}
	result := []string{}
	for _, s := range d.Steps {
		if p.MachineCredentialID() != "" && s.Agent == nil {
			entry, registered := e.registry.Resolve(s.Capability, s.Version)
			if !registered || s.Graph != nil || s.Compensation != nil ||
				!gateway.MachineDirectEntry(entry) || !p.MachineAllowsCapability(entry.Definition, contracts.OriginWorkflow) {
				return 0, contracts.Problem("forbidden")
			}
		}
		if s.CallMode == "invoke_native" {
			result = append(result, s.ID)
		}
	}
	name, version, _ := strings.Cut(b.Plan.ImplementationRef, "@")
	out, err := e.startTx(ctx, tx, contracts.Input{"flow": name, "version": version, "input": map[string]any(in)}, runReplacement, strings.Join(result, ","))
	if err != nil {
		return 0, err
	}
	id, ok := out.Data.(map[string]any)["runId"].(int64)
	if !ok {
		return 0, contracts.Invalid("type", "runId", "integer")
	}
	return id, nil
}

// workflowFailure is the public projection shared by workflow detail and the
// parent capability's idempotent replay.
type workflowFailure struct {
	Issue *contracts.ValidationIssue `json:"issue,omitempty"`
}

func (e *Engine) failRun(ctx context.Context, row dbgen.OrchCandidatesRow, cause error) error {
	code := governance.Code(cause)
	issue := governance.PublicIssue(cause)
	return e.Core.Transaction(ctx, func(q *dbgen.Queries) error {
		// Cancellation uses the same run-first lock order. A competing terminal
		// transition keeps its checkpoint and parent invocation unchanged.
		n, err := q.OrchSetStatus(ctx, dbgen.OrchSetStatusParams{TenantID: row.TenantID, AccountID: row.AccountID, ID: row.ID, Status: "failed", ErrorCode: code})
		if err != nil || n == 0 {
			return err
		}
		var failure []byte
		if issue != nil {
			failure, err = json.Marshal(workflowFailure{Issue: issue})
			if err != nil {
				return err
			}
			store := checkpointStore{core: e.Core, q: q}
			if err = store.Set(ctx, "failure", failure); err != nil {
				return err
			}
		}
		parent, err := q.ExecutionRootForRun(ctx, dbgen.ExecutionRootForRunParams{TenantID: row.TenantID, AccountID: row.AccountID, RunID: pgtype.Int8{Int64: row.ID, Valid: true}})
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		_, err = q.ExecutionFinishWorkflow(ctx, dbgen.ExecutionFinishWorkflowParams{TenantID: row.TenantID, AccountID: row.AccountID, InvocationID: parent, Status: string(contracts.StatusFailed), ErrorCode: code, Result: failure})
		return err
	})
}

func (e *Engine) planDependencies(ctx context.Context, q *dbgen.Queries, tenant, owner, ref string, path map[string]bool) error {
	if path[owner] || len(path) >= gateway.MaxDepth {
		return contracts.Invalid("planDependencyDepth", "", "")
	}
	path[owner] = true
	defer delete(path, owner)
	d, ok := e.definitions[ref]
	if !ok {
		return contracts.Problem("unavailable")
	}
	for _, s := range d.Steps {
		if s.CallMode == "invoke_native" || s.Graph != nil || s.Agent != nil {
			continue
		}
		var id string
		var version int64
		entry, ok := e.registry.Resolve(s.Capability, s.Version)
		if !ok {
			return contracts.Invalid("unknownCapability", "", "")
		}
		if s.CallMode == "invoke_pinned_plan" {
			id = s.PlanID
			version = s.PlanVersion
		} else {
			if path[s.Capability+"@"+s.Version] {
				return contracts.Invalid("planCycle", "", "")
			}
			b, err := q.ExecutionGetBinding(ctx, dbgen.ExecutionGetBindingParams{TenantID: tenant, Capability: s.Capability, CapabilityVersion: s.Version})
			if errors.Is(err, pgx.ErrNoRows) {
				if ref, owned := entry.Definition.WorkflowExecutorRef(); owned {
					if err = e.planDependencies(ctx, q, tenant, entry.Definition.Key(), ref, path); err != nil {
						return err
					}
				}
				continue
			}
			if err != nil {
				return err
			}
			id = b.PlanID
			version = b.PlanVersion
		}
		planTenant := tenant
		if id == contracts.DefaultExecutionBinding(entry.Definition).Plan.PlanID {
			planTenant = ""
		}
		plan, err := q.ExecutionGetPlan(ctx, dbgen.ExecutionGetPlanParams{TenantID: planTenant, PlanID: id, Version: version})
		if err != nil {
			return err
		}
		if plan.Status != "published" || plan.Capability != s.Capability || plan.CapabilityVersion != s.Version {
			return contracts.Invalid("planIncompatible", "", "")
		}
		if plan.Mode == "workflow" {
			definition, ok := e.definitions[plan.ImplementationRef]
			if !ok || definition.Hash() != plan.WorkflowHash {
				return contracts.Invalid("planHash", "", "")
			}
			if err = e.planDependencies(ctx, q, tenant, entry.Definition.Key(), plan.ImplementationRef, path); err != nil {
				return err
			}
		}
	}
	return nil
}
