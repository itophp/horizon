package harness

import (
	"context"
	"encoding/json"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"

	"horizon/foundation/kernel/capability/contracts"
	"horizon/foundation/kernel/capability/gateway"
	"horizon/foundation/system/identity"
	"horizon/internal/repository/dbgen"
)

type taskChoice struct {
	ID    int64  `json:"id"`
	Label string `json:"label"`
	Hint  string `json:"hint,omitempty"`
}

func (m *TaskModule) choiceSource(ctx context.Context, q *dbgen.Queries, p *identity.Principal, runID int64, invocation string) (contracts.Definition, contracts.Input, error) {
	row, err := q.AITaskSource(ctx, dbgen.AITaskSourceParams{TenantID: p.TenantID, AccountID: p.Account.ID, RunID: runID, InvocationID: invocation})
	if err != nil {
		return contracts.Definition{}, nil, taskError(err)
	}
	e, ok := m.Catalog.Resolve(row.Capability, row.CapabilityVersion)
	d := e.Definition
	if !ok || d.Choice.Key == "" || !p.MayInvoke(d) {
		return contracts.Definition{}, nil, contracts.Problem("forbidden")
	}
	// Only a declared projection with a completely replayable audit input is
	// eligible. Truncated/redacted inputs must never broaden a later query.
	var in contracts.Input
	if json.Unmarshal(row.Input, &in) != nil || contracts.Digest(in) != row.InputDigest || d.Input.Validate(in) != nil {
		return contracts.Definition{}, nil, contracts.Problem("context_changed")
	}
	return d, in, nil
}

// Always repeat the original pinned read outside a write transaction. The
// Gateway re-evaluates installation, scope, resources and field visibility.
func (m *TaskModule) choices(ctx context.Context, p *identity.Principal, w dbgen.AITaskWaitsRow) ([]taskChoice, error) {
	d, in, err := m.choiceSource(ctx, m.Core.Q, p, w.RunID, w.SourceInvocation)
	if err != nil {
		return nil, err
	}
	if d.Name != w.Capability || d.Version != w.CapabilityVersion {
		return nil, contracts.Problem("context_changed")
	}
	r, err := m.Gateway.Invoke(ctx, gateway.Request{Name: d.Name, Version: d.Version, Input: in, Origin: contracts.OriginAgent})
	if err != nil {
		return nil, err
	}
	if r.Status != contracts.StatusSucceeded {
		return nil, contracts.Problem("context_changed")
	}
	var result struct{ Items []map[string]json.RawMessage }
	raw, err := json.Marshal(r.Data)
	if err != nil || json.Unmarshal(raw, &result) != nil {
		return nil, contracts.Problem("context_changed")
	}
	out := make([]taskChoice, 0, len(result.Items))
	for _, item := range result.Items {
		var c taskChoice
		if json.Unmarshal(item[d.Choice.Key], &c.ID) != nil || c.ID <= 0 || json.Unmarshal(item[d.Choice.Label], &c.Label) != nil {
			return nil, contracts.Problem("context_changed")
		}
		if hint := item[d.Choice.Hint]; d.Choice.Hint != "" && len(hint) > 0 && json.Unmarshal(hint, &c.Hint) != nil {
			return nil, contracts.Problem("context_changed")
		}
		out = append(out, c)
	}
	return out, nil
}

type selection struct {
	RunID, Revision, ChoiceID int64
	Ref                       string
}
type verifiedSelection struct{}
type selectionProof struct {
	Arg  selection
	Wait dbgen.AITaskWaitsRow
}

func (m *TaskModule) choose(ctx context.Context, in contracts.Input) (contracts.Output, error) {
	p, err := taskOwner(ctx)
	if err != nil {
		return contracts.Output{}, err
	}
	if !taskHuman(ctx, p) {
		return contracts.Output{}, contracts.Problem("forbidden")
	}
	var a selection
	if err := contracts.Bind(in, &a); err != nil {
		return contracts.Output{}, err
	}
	rows, err := m.Core.Q.AITaskList(ctx, taskScope(p, taskQuery{RunID: a.RunID, Ref: a.Ref, Limit: 1}))
	if err != nil {
		return contracts.Output{}, err
	}
	if len(rows) != 1 {
		return contracts.Output{}, contracts.Problem("not_found")
	}
	if rows[0].Status != "waiting" {
		return contracts.Output{}, contracts.Problem("conflict")
	}
	waits, err := m.Core.Q.AITaskWaits(ctx, dbgen.AITaskWaitsParams{TenantID: p.TenantID, RunIds: []int64{a.RunID}})
	if err != nil {
		return contracts.Output{}, err
	}
	for _, w := range waits {
		if w.Ref.String() != a.Ref || w.Kind != clarification {
			continue
		}
		if w.Status != "waiting" || w.Revision != a.Revision || !w.ExpiresAt.Time.After(time.Now()) {
			return contracts.Output{}, contracts.Problem("conflict")
		}
		options, err := m.choices(ctx, p, w)
		if err != nil {
			return contracts.Output{}, err
		}
		if !slices.ContainsFunc(options, func(c taskChoice) bool { return c.ID == a.ChoiceID }) {
			return contracts.Output{}, contracts.Invalid("enum", "choiceId", "current options")
		}
		ctx = context.WithValue(ctx, verifiedSelection{}, selectionProof{Arg: a, Wait: w})
		result, err := m.Gateway.Invoke(ctx, gateway.Request{Name: taskRecord, Version: taskVersion, Origin: contracts.OriginCapability,
			IdempotencyKey: gateway.ChildKey(ctx, "selection"), Input: in})
		if err != nil {
			return contracts.Output{}, err
		}
		if result.Status != contracts.StatusSucceeded {
			return contracts.Output{}, contracts.Problem("conflict")
		}
		return taskResult(a.RunID, a.Revision+1, "resolved", "ai.task.choice.submitted"), nil
	}
	return contracts.Output{}, contracts.Problem("not_found")
}

func (m *TaskModule) record(ctx context.Context, tx pgx.Tx, in contracts.Input) (contracts.Output, error) {
	proof, ok := ctx.Value(verifiedSelection{}).(selectionProof)
	inv, called := gateway.CurrentInvocation(ctx)
	var a selection
	if !ok || !called || inv.Origin != contracts.OriginCapability || contracts.Bind(in, &a) != nil || a != proof.Arg {
		return contracts.Output{}, contracts.Problem("forbidden")
	}
	p, err := taskOwner(ctx)
	if err != nil {
		return contracts.Output{}, err
	}
	w := proof.Wait
	err = recordDecision(ctx, dbgen.New(tx), p, dbgen.AIResolveTaskWaitParams{
		TenantID: p.TenantID, RunID: a.RunID, Ref: a.Ref, Revision: a.Revision, Kind: clarification,
		ResourceRef: w.ResourceRef, Capability: w.Capability, CapabilityVersion: w.CapabilityVersion,
		ChoiceID: a.ChoiceID, InvocationID: inv.InvocationID})
	if err != nil {
		return contracts.Output{}, err
	}
	return taskResult(a.RunID, a.Revision+1, "resolved", "ai.task.choice.recorded"), nil
}
