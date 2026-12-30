package orchestration

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"horizon/foundation/kernel/capability/contracts"
	"horizon/foundation/kernel/capability/gateway"
	"horizon/foundation/kernel/workflow/spec"
	"horizon/foundation/system/identity"
	"horizon/internal/repository/dbgen"
)

const workflowRun = "orchestration.workflow.run@1.0.0"

func humanDesigner(p *identity.Principal) bool {
	return p.Account.ID > 0 && p.MachineCredentialID() == "" && p.AgentDelegationID() == ""
}

// Use the same direct business entry for admission and historical evidence.
// The fixed compile/save steps still require the original workflow context.
func (e *Engine) designRequest(name, version string, origin contracts.Origin) bool {
	if name+"@"+version != workflowRun {
		return false
	}
	entry, ok := e.registry.Resolve(name, version)
	return ok && entry.Definition.BusinessOrigin(origin) == contracts.OriginHumanUI
}

// CurrentDesign is available only within a pinned standalone design flow.
// Neither the origin nor the user-supplied workflow arguments prove step identity.
func CurrentDesign(ctx context.Context) (string, bool) {
	s, err := current(ctx)
	if err != nil || s.Manifest.kind() != runStandalone || s.Manifest.PlanCapability != workflowRun ||
		s.Manifest.MachineCredentialID != "" || s.Manifest.AgentDelegationID != "" {
		return "", false
	}
	target := spec.RuntimeDesignTarget(s.Manifest.Definition)
	return target, target != ""
}

// DesignParent returns only the already checked target of a read tool.
func DesignParent(ctx context.Context) (string, string, bool) {
	state, err := current(ctx)
	target, ok := CurrentDesign(ctx)
	if err != nil || !ok || !state.AgentTools || target != "propose" {
		return "", "", false
	}
	id, _ := state.Manifest.Input["applicationId"].(string)
	version, _ := state.Manifest.Input["baseVersion"].(string)
	return id, version, true
}

// CheckDesignStep also binds a fixed (non-model) step to the original
// principal and catalog revision at the point of use, including after resume.
func CheckDesignStep(ctx context.Context, q *dbgen.Queries, p *identity.Principal, step string) (string, error) {
	target, trusted := CurrentDesign(ctx)
	state, err := current(ctx)
	meta, ok := gateway.CurrentInvocation(ctx)
	task, present := gateway.CurrentTaskReference(ctx)
	if !trusted || err != nil || !ok || !present || !humanDesigner(p) || state.AgentTools || state.fixedStep != step ||
		state.ID != task.RunID || state.Tenant != p.TenantID || state.Account != p.Account.ID ||
		task.IdentityBindingID != p.IdentityBindingID || meta.Origin != contracts.OriginWorkflow ||
		meta.CausationID != state.Manifest.Parent || meta.CorrelationID != state.Manifest.Correlation {
		return "", contracts.Problem("forbidden")
	}
	stamp, err := authorityStamp(ctx, q, p)
	if err != nil {
		return "", err
	}
	if stamp != state.Manifest.AuthorityStamp {
		return "", contracts.Problem("context_changed")
	}
	return target, nil
}

// DesignEvidence is the only projection of the encrypted design checkpoints
// made available to Runtime. Prompts, model answers and node bodies stay here.
type DesignEvidence struct {
	Target, Status, Diagnostic                               string
	ApplicationID, Version, ParentVersion, Slug, Correlation string
	Validated                                                *bool
}

func (e *Engine) DesignEvidence(ctx context.Context, q *dbgen.Queries, p *identity.Principal, id int64) (DesignEvidence, error) {
	var out DesignEvidence
	if !humanDesigner(p) || !p.CanPermanent("application.runtime.definition.receipt") {
		return out, contracts.Problem("forbidden")
	}
	row, err := q.AIGetRun(ctx, dbgen.AIGetRunParams{TenantID: p.TenantID, AccountID: p.Account.ID, ID: id})
	if errors.Is(err, pgx.ErrNoRows) || err == nil && (row.Agent != "orchestration" || row.IdentityBindingID != p.IdentityBindingID || row.Origin != string(contracts.OriginWorkflow)) {
		return out, contracts.Problem("not_found")
	}
	if err != nil {
		return out, err
	}
	ctx = context.WithValue(ctx, executionKey{}, execution{ID: id, Tenant: p.TenantID, Account: p.Account.ID})
	store := checkpointStore{core: e.Core, q: q}
	raw, found, err := store.Get(ctx, "manifest")
	if err != nil {
		return out, err
	}
	if !found {
		return out, contracts.Problem("not_found")
	}
	m, err := loadManifest(raw)
	if err != nil {
		return out, err
	}
	target := spec.RuntimeDesignTarget(m.Definition)
	if target == "" || m.kind() != runStandalone || m.PlanCapability != workflowRun || m.MachineCredentialID != "" || m.AgentDelegationID != "" ||
		row.InstructionVersion != m.Hash || row.Question != m.Definition.Name || row.CorrelationID != m.Correlation || row.CausationID != m.Parent {
		return out, contracts.Problem("not_found")
	}
	out.Target, out.Status, out.Correlation = target, row.Status, m.Correlation
	out.Slug, _ = m.Input["slug"].(string)
	out.ApplicationID, _ = m.Input["applicationId"].(string)
	out.ParentVersion, _ = m.Input["baseVersion"].(string)
	if row.Status == "failed" {
		failureRaw, exists, err := store.Get(ctx, "failure")
		if err != nil {
			return out, err
		}
		if exists {
			var failure workflowFailure
			if err = json.Unmarshal(failureRaw, &failure); err != nil {
				return out, err
			}
			if failure.Issue != nil {
				out.Diagnostic = failure.Issue.Reason
			}
		}
		if row.ErrorCode == "conflict" || row.ErrorCode == "context_changed" {
			out.Diagnostic = row.ErrorCode
		}
	}
	invocation := func(invID string) (dbgen.CapGetInvocationRow, error) {
		return q.CapGetInvocation(ctx, dbgen.CapGetInvocationParams{TenantID: p.TenantID, AccountID: p.Account.ID, Binding: p.IdentityBindingID, InvocationID: invID})
	}
	start, err := invocation(m.Parent)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return out, err
	}
	accepted := struct{ Data struct{ RunID int64 } }{}
	if !e.designRequest(start.Capability, start.CapabilityVersion, contracts.Origin(start.Origin)) || start.Status != "succeeded" ||
		start.CorrelationID != m.Correlation || start.InputDigest != contracts.Digest(contracts.Input{"flow": m.Definition.Name, "version": m.Definition.Version, "input": m.Input}) ||
		json.Unmarshal(start.Result, &accepted) != nil || accepted.Data.RunID != id {
		return out, nil
	}
	const prefix = "application.runtime.definition."
	// The save receipt might not have reached the checkpoint after commit.
	// Resolve only its original idempotency key. Never invoke a replacement.
	write, err := q.CapFindIdempotent(ctx, dbgen.CapFindIdempotentParams{TenantID: p.TenantID, Capability: prefix + target, IdempotencyKey: fmt.Sprintf("orch:%d:save:0", id)})
	if errors.Is(err, pgx.ErrNoRows) {
		return out, nil
	}
	if err != nil {
		return out, err
	}
	if write.AccountID != p.Account.ID || write.IdentityBindingID != p.IdentityBindingID || write.AgentDelegationID != "" ||
		write.MachineCredentialID != "" || write.MembershipRevokedSinceInvocation {
		return out, contracts.Problem("forbidden")
	}
	check := func(step, operation, invID string) (contracts.Input, dbgen.CapGetInvocationRow, bool, error) {
		inv, err := invocation(invID)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, inv, false, nil
		}
		if err != nil {
			return nil, inv, false, err
		}
		raw, exists, err := store.Get(ctx, "args:"+step+":0")
		if err != nil || !exists {
			return nil, inv, false, err
		}
		var args contracts.Input
		if err = json.Unmarshal(raw, &args); err != nil {
			return nil, inv, false, err
		}
		valid := inv.Status == "succeeded" && inv.Capability == prefix+operation && inv.CapabilityVersion == "1.0.0" &&
			inv.Origin == string(contracts.OriginWorkflow) && inv.CorrelationID == m.Correlation && inv.CausationID == m.Parent &&
			inv.InputDigest == contracts.Digest(args)
		return args, inv, valid, nil
	}
	args, saved, ok, err := check("save", target, write.InvocationID)
	if err != nil || !ok {
		return out, err
	}
	var result struct {
		Data struct{ ApplicationID, Version string }
	}
	if json.Unmarshal(saved.Result, &result) != nil || result.Data.Version == "" || result.Data.ApplicationID == "" {
		return out, nil
	}
	if target == "propose" {
		if args["applicationId"] != out.ApplicationID || args["baseVersion"] != out.ParentVersion || args["revision"] != m.Input["revision"] || result.Data.ApplicationID != out.ApplicationID {
			return out, nil
		}
	} else if args["slug"] != out.Slug {
		return out, nil
	}
	var compiled receipt
	raw, found, err = store.Get(ctx, "node:compile:0")
	if err != nil || !found {
		return out, err
	}
	if json.Unmarshal(raw, &compiled) != nil || compiled.Status != "succeeded" {
		return out, nil
	}
	_, _, ok, err = check("compile", "compile", compiled.Invocation)
	if err != nil || !ok {
		return out, err
	}
	field := "changes"
	if target == "create" {
		field = "definition"
	}
	if compiled.Data[field] == nil || contracts.Digest(contracts.Input{field: args[field]}) != contracts.Digest(contracts.Input{field: compiled.Data[field]}) {
		return out, nil
	}
	raw, found, err = store.Get(ctx, "node:save:0")
	if err != nil {
		return out, err
	}
	if found {
		var node receipt
		if json.Unmarshal(raw, &node) != nil || node.Status != "succeeded" || node.Invocation != write.InvocationID ||
			node.Data["applicationId"] != result.Data.ApplicationID || node.Data["version"] != result.Data.Version {
			return out, nil
		}
	}
	out.ApplicationID, out.Version = result.Data.ApplicationID, result.Data.Version
	raw, found, err = store.Get(ctx, "node:validate:0")
	if err != nil || !found {
		return out, err
	}
	var node receipt
	if json.Unmarshal(raw, &node) != nil || node.Status != "succeeded" {
		return out, nil
	}
	validation, _, ok, err := check("validate", "validate", node.Invocation)
	if err != nil || !ok {
		return out, err
	}
	if validation["applicationId"] == out.ApplicationID && validation["version"] == out.Version {
		if valid, ok := node.Data["valid"].(bool); ok {
			out.Validated = &valid
		}
	}
	return out, nil
}

// CheckDesignBudget accounts for JSON escaping in both the real node receipt
// and the downstream argument checkpoint before the write can be scheduled.
func CheckDesignBudget(ctx context.Context, data map[string]any, save contracts.Input) error {
	meta, ok := gateway.CurrentInvocation(ctx)
	if !ok {
		return contracts.Problem("forbidden")
	}
	for _, value := range []any{receipt{Invocation: meta.InvocationID, Status: "succeeded", Data: data}, save} {
		raw, err := json.Marshal(value)
		if err != nil {
			return err
		}
		if len(raw) > maxCheckpointBytes {
			return contracts.Invalid("maxBytes", "checkpoint", "4194304")
		}
	}
	return nil
}
