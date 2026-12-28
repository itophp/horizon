// Package executionplan persists execution choices without owning capability
// definitions, authorization, business transactions or workflow execution.
package executionplan

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"horizon/foundation/kernel/capability/contracts"
	"horizon/internal/repository/dbgen"
)

func ContractHash(d contracts.Definition) string {
	return contracts.Digest(contracts.Input{"key": d.Key(), "input": d.Input, "output": d.Output})
}

func Seed(ctx context.Context, q *dbgen.Queries, d contracts.Definition) error {
	plan := contracts.DefaultExecutionBinding(d).Plan
	if plan.OwnedWorkflow && !d.HasResolvedWorkflow() {
		return contracts.Problem("unavailable")
	}
	contractHash := ContractHash(d)
	inserted, err := q.ExecutionSeedDefault(ctx, dbgen.ExecutionSeedDefaultParams{
		PlanID: plan.PlanID, Capability: d.Name, CapabilityVersion: d.Version, Name: d.Title,
		Mode: plan.Mode, ImplementationRef: plan.ImplementationRef, ContractHash: contractHash, WorkflowHash: plan.WorkflowHash,
	})
	if err != nil || inserted != 0 {
		return err
	}
	// A separate read sees a conflicting row even when another transaction
	// committed the original insert while this statement was waiting.
	stored, err := q.ExecutionGetPlan(ctx, dbgen.ExecutionGetPlanParams{PlanID: plan.PlanID, Version: int64(plan.Version)})
	if err != nil {
		return err
	}
	return checkDefaultPlan(stored, plan, d)
}

func checkDefaultPlan(stored dbgen.CapExecutionPlan, plan contracts.ExecutionPlan, d contracts.Definition) error {
	if Plan(stored) != plan || (plan.OwnedWorkflow && (!d.HasResolvedWorkflow() || stored.ContractHash != ContractHash(d))) {
		return fmt.Errorf("capability %s: %w", d.Key(), contracts.Invalid("planIncompatible", "executor", "an unchanged published default execution plan"))
	}
	return nil
}

// Resolve returns an immutable value, never a mutable registry entry. Database
// failures fail closed; only absence of an override selects the platform plan.
func Resolve(ctx context.Context, q *dbgen.Queries, tenant string, d contracts.Definition) (contracts.ExecutionBinding, error) {
	b := contracts.DefaultExecutionBinding(d)
	if b.Plan.OwnedWorkflow && !d.HasResolvedWorkflow() {
		return contracts.ExecutionBinding{}, contracts.Problem("unavailable")
	}
	params := dbgen.ExecutionDefaultAndBindingParams{TenantID: tenant, PlanID: b.Plan.PlanID}
	row, err := q.ExecutionDefaultAndBinding(ctx, params)
	if errors.Is(err, pgx.ErrNoRows) {
		// The server seeds the registry at startup. Standalone Gateways can
		// still register a new declaration on its first invocation.
		if err = Seed(ctx, q, d); err != nil {
			return contracts.ExecutionBinding{}, err
		}
		row, err = q.ExecutionDefaultAndBinding(ctx, params)
	}
	if err != nil {
		return contracts.ExecutionBinding{}, err
	}
	if err = checkDefaultPlan(row.CapExecutionPlan, b.Plan, d); err != nil {
		return contracts.ExecutionBinding{}, err
	}
	if row.BindingRevision == 0 {
		return b, nil
	}
	plan, err := q.ExecutionGetPlan(ctx, dbgen.ExecutionGetPlanParams{TenantID: row.BoundTenantID, PlanID: row.BoundPlanID, Version: row.BoundPlanVersion})
	if err != nil {
		return b, err
	}
	if plan.Status != "published" || plan.Capability != d.Name || plan.CapabilityVersion != d.Version || plan.ContractHash != ContractHash(d) || !Executable(plan, d) {
		return b, contracts.Problem("unavailable")
	}
	b.ScopeType = "tenant"
	b.ScopeID = tenant
	b.BindingID = d.Key() + ".tenant:" + tenant
	b.Revision = row.BindingRevision
	b.Plan = Plan(plan)
	return b, nil
}
func Plan(p dbgen.CapExecutionPlan) contracts.ExecutionPlan {
	result := contracts.ExecutionPlan{PlanID: p.PlanID, CapabilityID: p.Capability, CapabilityVersion: p.CapabilityVersion, Version: int(p.Version), Mode: p.Mode, ImplementationRef: p.ImplementationRef, Status: p.Status}
	// Platform plans are seeded only from declarations. Tenant Workflow plans
	// implement an alternative and keep the legacy native-result behavior.
	result.OwnedWorkflow = p.TenantID == "" && p.Mode == "workflow" && p.PlanID == p.Capability+"@"+p.CapabilityVersion+".default"
	// The existing workflow_hash column stores the pinned Eino implementation digest.
	if p.Mode == "graph" {
		result.GraphHash = p.WorkflowHash
	} else {
		result.WorkflowHash = p.WorkflowHash
	}
	return result
}

func Decode(raw []byte, d contracts.Definition) (contracts.ExecutionBinding, error) {
	var b contracts.ExecutionBinding
	if err := json.Unmarshal(raw, &b); err != nil {
		return b, contracts.Problem("unavailable")
	}
	if (b.Plan.Mode != "direct" && b.Plan.Mode != "workflow" && b.Plan.Mode != "graph") || b.Plan.CapabilityID != d.Name || b.Plan.CapabilityVersion != d.Version || (b.Plan.Mode == "direct" && b.Plan.ImplementationRef != d.Key()) || (b.Plan.Mode == "workflow" && b.Plan.WorkflowHash == "") || (b.Plan.Mode == "graph" && b.Plan.GraphHash == "") || b.Plan.Status != "published" || b.Plan.Version < 1 {
		return b, contracts.Problem("unavailable")
	}
	expected := contracts.DefaultExecutionBinding(d).Plan
	if b.Plan.OwnedWorkflow != expected.OwnedWorkflow || (expected.OwnedWorkflow && (!d.HasResolvedWorkflow() || b.Plan != expected)) {
		return b, contracts.Problem("unavailable")
	}
	return b, nil
}

func Executable(p dbgen.CapExecutionPlan, d contracts.Definition) bool {
	if expected := contracts.DefaultExecutionBinding(d).Plan; expected.OwnedWorkflow {
		return d.HasResolvedWorkflow() && Plan(p) == expected
	}
	if Plan(p).OwnedWorkflow {
		return false
	}
	return p.Mode == "direct" && p.ImplementationRef == d.Key() ||
		!d.TransientResult && (p.Mode == "workflow" || p.Mode == "graph") && p.WorkflowHash != ""
}
