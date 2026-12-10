package orchestration

import (
	"bytes"
	"context"
	"encoding/json"
	"strconv"

	"github.com/jackc/pgx/v5"
	"horizon/foundation/kernel/capability/contracts"
	"horizon/foundation/kernel/capability/gateway"
	"horizon/foundation/system/identity"
	"horizon/internal/repository/dbgen"
)

func (e *Engine) privateWorkflow(d Definition) bool {
	_, owned := e.owners[d.Name+"@"+d.Version]
	return owned || len(d.Result) != 0 || len(d.ResultAlternatives) != 0 || len(d.SuccessEvents) != 0
}

func (e *Engine) checkOwnedStart(ctx context.Context, tx pgx.Tx, p *identity.Principal, target contracts.Definition, binding contracts.ExecutionBinding) error {
	if p.Account.ID == 0 || p.MachineCredentialID() != "" {
		return contracts.Problem("forbidden")
	}
	meta, present := gateway.CurrentInvocation(ctx)
	plan := binding.Plan
	owner := e.owners[plan.ImplementationRef]
	if !present || !meta.InTransaction || meta.InvocationID == "" ||
		meta.Capability != target.Name || meta.Version != target.Version ||
		meta.ExecutionBinding != binding || owner.Key() != target.Key() || owner.WorkflowHash != plan.WorkflowHash {
		return contracts.Problem("forbidden")
	}
	return e.planDependencies(ctx, dbgen.New(tx), p.TenantID, target.Key(), plan.ImplementationRef, map[string]bool{})
}

func loadManifest(raw []byte) (manifest, error) {
	var m manifest
	if json.Unmarshal(raw, &m) != nil || m.Format != 1 || m.Hash != m.Definition.Hash() {
		return manifest{}, contracts.Invalid("workflow_manifest_invalid", "", "")
	}
	switch m.kind() {
	case runCapabilityOwned:
		if m.PlanResult != "" {
			return manifest{}, contracts.Invalid("workflow_manifest_invalid", "", "")
		}
		// Preserve exact numeric arguments for the original input digest and
		// resource comparison during approval and task authorization.
		var owned struct {
			Input contracts.Input
		}
		if err := decodeCheckpoint(raw, &owned, true); err != nil {
			return manifest{}, contracts.Invalid("workflow_manifest_invalid", "", "")
		}
		m.Input = owned.Input
	case runReplacement:
		if m.PlanResult == "" {
			return manifest{}, contracts.Invalid("workflow_manifest_invalid", "", "")
		}
	case runStandalone:
		if m.PlanResult != "" {
			return manifest{}, contracts.Invalid("workflow_manifest_invalid", "", "")
		}
	default:
		return manifest{}, contracts.Invalid("workflow_manifest_invalid", "", "")
	}
	return m, nil
}

func decodeCheckpoint(raw []byte, target any, exactNumbers bool) error {
	if !exactNumbers {
		return json.Unmarshal(raw, target)
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	return decoder.Decode(target)
}

func (e *Engine) checkOwnedManifest(m manifest) error {
	owner, exists := e.owners[m.Definition.Name+"@"+m.Definition.Version]
	if m.kind() != runCapabilityOwned || !exists || owner.Key() != m.PlanCapability ||
		owner.WorkflowHash != m.Hash || m.Parent == "" || m.MachineCredentialID != "" {
		return contracts.Problem("version_mismatch")
	}
	return nil
}

// OwnedWorkflowInput reopens the trusted start input when a child approval
// resumes without the worker's in-memory execution context.
func (e *Engine) OwnedWorkflowInput(ctx context.Context, run int64, parent string) (contracts.Input, error) {
	task, ok := gateway.CurrentTaskReference(ctx)
	p, err := identity.Current(ctx)
	if !ok || err != nil || run <= 0 || task.RunID != run || task.TenantID != p.TenantID ||
		task.AccountID != p.Account.ID || task.IdentityBindingID != p.IdentityBindingID {
		return nil, contracts.Problem("forbidden")
	}
	q := e.Core.Q
	row, err := q.AIGetRun(ctx, dbgen.AIGetRunParams{TenantID: task.TenantID, AccountID: task.AccountID, ID: run})
	if err != nil || row.Agent != "orchestration" || row.IdentityBindingID != task.IdentityBindingID ||
		row.CausationID != parent || (row.Status != "running" && row.Status != "awaiting_approval") {
		return nil, contracts.Problem("forbidden")
	}
	ctx = context.WithValue(ctx, executionKey{}, execution{ID: run, Tenant: task.TenantID, Account: task.AccountID})
	raw, found, err := (checkpointStore{core: e.Core, q: q}).Get(ctx, "manifest")
	if err != nil {
		return nil, err
	}
	if !found {
		return nil, contracts.Problem("forbidden")
	}
	m, err := loadManifest(raw)
	if err != nil {
		return nil, err
	}
	if m.Parent != parent || m.Hash != row.InstructionVersion {
		return nil, contracts.Problem("forbidden")
	}
	if err := e.checkOwnedManifest(m); err != nil {
		return nil, err
	}
	return m.Input, nil
}

func ownedResult(d Definition, values map[string]any) (contracts.Input, []contracts.Event, error) {
	data := contracts.Input{}
	read := func(mapping Mapping) (any, bool) {
		step, _ := values[mapping.From].(map[string]any)
		value, exists := step[mapping.Field]
		return value, exists
	}
	for field, mapping := range d.Result {
		if value, exists := read(mapping); exists {
			data[field] = value
		}
	}
	for field, choices := range d.ResultAlternatives {
		selected := false
		for _, mapping := range choices {
			if _, ran := values[mapping.From].(map[string]any); !ran {
				continue
			}
			if selected {
				return nil, nil, contracts.Invalid("workflow_result_branch_conflict", "result."+field, "")
			}
			selected = true
			if value, exists := read(mapping); exists {
				data[field] = value
			}
		}
		if !selected {
			return nil, nil, contracts.Invalid("required", "result."+field, "")
		}
	}
	events := make([]contracts.Event, 0, len(d.SuccessEvents))
	for _, mapping := range d.SuccessEvents {
		id, exists := read(mapping.AggregateID)
		if !exists {
			return nil, nil, contracts.Invalid("required", "successEvents."+mapping.Type+".aggregateId", "")
		}
		// Render numeric IDs from their exact decimal JSON representation.
		aggregateID, stringID := id.(string)
		if !stringID {
			raw, err := json.Marshal(id)
			if err != nil {
				return nil, nil, contracts.Invalid("type", "successEvents."+mapping.Type+".aggregateId", "string or integer")
			}
			value, err := strconv.ParseInt(string(raw), 10, 64)
			if err != nil {
				return nil, nil, contracts.Invalid("type", "successEvents."+mapping.Type+".aggregateId", "string or integer")
			}
			aggregateID = strconv.FormatInt(value, 10)
		}
		payload := make(map[string]any, len(mapping.Payload))
		for field, source := range mapping.Payload {
			value, exists := read(source)
			if !exists {
				return nil, nil, contracts.Invalid("required", "successEvents."+mapping.Type+".payload."+field, "")
			}
			payload[field] = value
		}
		events = append(events, contracts.Event{Type: mapping.Type, AggregateType: mapping.AggregateType, AggregateID: aggregateID, Payload: payload})
	}
	return data, events, nil
}

func (e *Engine) completeOwnedRun(ctx context.Context, row dbgen.OrchCandidatesRow, m manifest, data contracts.Input, events []contracts.Event) error {
	tx, err := e.Core.Pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	q := dbgen.New(tx)
	// Cancellation and failure take the same run-first lock. A competing
	// terminal transition leaves both the parent result and outbox untouched.
	changed, err := q.OrchSetStatus(ctx, dbgen.OrchSetStatusParams{TenantID: row.TenantID, AccountID: row.AccountID, ID: row.ID, Status: "completed"})
	if err != nil || changed == 0 {
		return err
	}
	if err = e.gateway.CompleteOwnedWorkflowTx(ctx, tx, m.Parent, m.Input, data, events); err != nil {
		return err
	}
	return tx.Commit(ctx)
}
