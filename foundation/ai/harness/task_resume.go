package harness

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"horizon/foundation/ai/tools"
	"horizon/foundation/kernel/audit"
	"horizon/foundation/kernel/capability/contracts"
	"horizon/foundation/system/identity"
	"horizon/internal/repository/dbgen"
)

type taskDecision struct {
	Kind       string          `json:"kind"`
	Status     string          `json:"status"`
	Source     string          `json:"sourceInvocation"`
	Target     string          `json:"target,omitempty"`
	Parameters contracts.Input `json:"parameters,omitempty"`
}

type taskPlan struct {
	state     dbgen.AITaskStateRow
	decisions []taskDecision
	// Only concrete dependencies are eligible after partial settlement.
	strict   bool
	reads    map[string][]int64
	steps    map[string][]contracts.Input
	previous map[string]bool
	branches map[string]branchResult
	claim    int32
	terminal string
}

func (s *Service) taskPlan(ctx context.Context, p *identity.Principal, parent *Run, attempt int32) (*taskPlan, error) {
	row, err := s.Core.Q.AITaskState(ctx, dbgen.AITaskStateParams{TenantID: p.TenantID, RunID: parent.ID})
	if errors.Is(err, pgx.ErrNoRows) && attempt == 0 {
		// Existing, pre-index approvals remain available at their original endpoint.
		if parent.SessionID == "" {
			return nil, contracts.Problem("not_found")
		}
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if p.SubjectID != row.SubjectID || p.ActingOrganization.OrganizationID != row.OrganizationID || p.ActingOrganization.Portal != row.Portal {
		return nil, contracts.Problem("not_found")
	}
	return &taskPlan{state: row, claim: attempt, reads: map[string][]int64{}, steps: map[string][]contracts.Input{}, previous: map[string]bool{}}, nil
}

func (s *Service) taskDependencies(ctx context.Context, p *identity.Principal, parent *Run, plan *taskPlan, settled []audit.Invocation, defs []contracts.Definition) (bool, error) {
	if plan == nil {
		return len(settled) > 0, nil
	}
	module := TaskModule{Core: s.Core, Catalog: s.registry, Gateway: s.gateway}
	waits, err := s.Core.Q.AITaskWaits(ctx, dbgen.AITaskWaitsParams{TenantID: p.TenantID, RunIds: []int64{parent.ID}})
	if err != nil {
		return false, err
	}
	if expiredTaskWait(waits) {
		return false, s.expireTaskWaits(ctx)
	}
	flows, err := s.Core.Q.AITaskWorkflows(ctx, dbgen.AITaskWorkflowsParams{TenantID: p.TenantID, RunIds: []int64{parent.ID}})
	if err != nil {
		return false, err
	}
	for _, flow := range flows {
		switch flow.Status {
		case StatusCompleted, StatusFailed, StatusCancelled:
			plan.decisions = append(plan.decisions, taskDecision{Kind: "workflow", Source: flow.InvocationID, Status: flow.Status})
			if flow.Status != StatusCompleted {
				plan.strict = true
			}
		default:
			return false, nil
		}
	}
	if len(waits) == 0 && len(settled) == 0 && len(flows) == 0 {
		return false, nil
	}
	calls, err := s.Core.Q.AITaskPreviousCalls(ctx, dbgen.AITaskPreviousCallsParams{TenantID: p.TenantID, RootRunID: plan.state.RootRunID, AccountID: p.Account.ID})
	if err != nil {
		return false, err
	}
	for _, call := range calls {
		if call.Status != "succeeded" && call.Status != "failed" && call.Status != "cancelled" {
			return false, nil
		}
		plan.previous[call.Capability+":"+call.InputDigest] = true
		if call.Status != "succeeded" {
			plan.strict = true
		}
	}
	for _, inv := range settled {
		if inv.Status != "succeeded" {
			plan.strict = true
			continue
		}
		for _, d := range defs {
			if d.Name != inv.Capability || d.Version != inv.Version {
				continue
			}
			if id := publicRecordID(d, inv); id > 0 {
				plan.reads[d.Entity] = append(plan.reads[d.Entity], id)
			}
			break
		}
	}
	for _, w := range waits {
		if w.Status != "resolved" {
			return false, nil
		}
		if w.ProofStatus != "succeeded" || !w.ProofInvocation.Valid {
			return false, contracts.Problem("context_changed")
		}
		proof := taskDecision{Kind: w.Kind, Source: w.SourceInvocation, Status: w.ProofStatus}
		// Personal handoffs are evidence, never a transferable grant. A
		// clarification authorizes only its declared resource and option.
		plan.strict = true
		switch w.Kind {
		case clarification:
			d, in, err := module.choiceSource(ctx, s.Core.Q, p, parent.ID, w.SourceInvocation)
			if err != nil {
				return false, err
			}
			if !slices.ContainsFunc(defs, func(allowed contracts.Definition) bool { return allowed.Key() == d.Key() }) {
				return false, contracts.Problem("forbidden")
			}
			options, err := module.choices(ctx, p, w)
			if err != nil {
				return false, err
			}
			if !w.ChoiceID.Valid || !slices.ContainsFunc(options, func(c taskChoice) bool { return c.ID == w.ChoiceID.Int64 }) {
				return false, contracts.Problem("context_changed")
			}
			proof.Parameters = contracts.Input{d.Choice.Scope: in[d.Choice.Scope], d.Choice.Key: w.ChoiceID.Int64}
			if slices.ContainsFunc(defs, func(allowed contracts.Definition) bool { return allowed.Key() == d.Choice.Target }) {
				proof.Target = d.Choice.Target
				plan.steps[proof.Target] = append(plan.steps[proof.Target], proof.Parameters)
				if len(waits) == 1 && len(settled) == 0 && len(flows) == 0 {
					plan.terminal = proof.Target
				}
			} else {
				proof.Status = "forbidden"
				proof.Parameters = nil
			}
		case accessReview:
			if w.ReviewOutcome == "" {
				return false, contracts.Problem("context_changed")
			}
			proof.Status = w.ReviewOutcome
		case deviceSignOut:
		default:
			return false, contracts.Problem("context_changed")
		}
		plan.decisions = append(plan.decisions, proof)
	}
	return true, nil
}

func publicRecordID(d contracts.Definition, inv audit.Invocation) int64 {
	if d.Output == nil || d.Output.HasConfidentialFields() || d.Output.BusinessData {
		return 0
	}
	field := d.Output.Properties["id"]
	if field == nil || field.HasSensitiveFields() || field.Type != "integer" {
		return 0
	}
	var r struct{ Data struct{ ID int64 } }
	if json.Unmarshal(inv.Result, &r) == nil && r.Data.ID > 0 {
		return r.Data.ID
	}
	return 0
}

// A single scoped choice can itself change a resource scope stamp. End
// that turn at the Gateway. A second request with the old model context
// would be unsafe. Only the re-authorized, exact receipt can be returned.
func (plan *taskPlan) directTools() map[string]bool {
	if plan == nil || plan.terminal == "" {
		return nil
	}
	name, _, _ := strings.Cut(plan.terminal, "@")
	d := contracts.Definition{Name: name}
	return map[string]bool{d.ToolName(): true}
}

func (s *Service) receiptPrincipal(ctx context.Context, p *identity.Principal) (*identity.Principal, error) {
	fresh, err := s.refreshAuthority(ctx, p)
	if err != nil {
		return nil, err
	}
	if fresh.SubjectID != p.SubjectID || fresh.TenantID != p.TenantID || fresh.Account.ID != p.Account.ID ||
		fresh.IdentityBindingID != p.IdentityBindingID || fresh.Account.DepartmentID != p.Account.DepartmentID ||
		fresh.ActingOrganization.OrganizationID != p.ActingOrganization.OrganizationID ||
		fresh.ActingOrganization.Portal != p.ActingOrganization.Portal || !fresh.Can("assistant:use") {
		return nil, contracts.Problem("context_changed")
	}
	return fresh, nil
}

// A write can change the caller's own scope. Stop before replaying the old
// context to the model. Only acknowledge a single committed direct action
// still visible to this session, without reusing its input, output or history.
func (s *Service) committedWriteReceipt(ctx context.Context, p *identity.Principal, run *Run) (string, error) {
	if p.TokenHash == "" || run.Origin != string(contracts.OriginHumanUI) || run.plan != nil || run.CausationID != "" {
		return "", errAuthorityChanged
	}
	fresh, err := s.receiptPrincipal(ctx, p)
	if err != nil {
		return "", err
	}
	calls, err := s.audit.ListByCorrelation(ctx, fresh.TenantID, run.CorrelationID)
	if err != nil {
		return "", err
	}
	var write *audit.Invocation
	for i := range calls {
		inv := &calls[i]
		if !directTaskCall(*inv, run.ID) {
			continue
		}
		// Never present an earlier write as the outcome of a later step.
		if write != nil || inv.Status != string(contracts.StatusSucceeded) {
			return "", errAuthorityChanged
		}
		def, ok := s.registry.Resolve(inv.Capability, inv.Version)
		if !ok {
			return "", errAuthorityChanged
		}
		if !def.Definition.ReadOnly {
			write = inv
		}
	}
	if write == nil {
		return "", errAuthorityChanged
	}
	target := write.Capability + "@" + write.Version
	defs, err := s.gateway.AgentDefinitionsFor(identity.WithPrincipal(ctx, fresh), []string{target})
	if err != nil {
		return "", err
	}
	if len(defs) != 1 || defs[0].Key() != target {
		return "", errAuthorityChanged
	}
	owned, err := s.audit.Get(ctx, fresh.TenantID, fresh.Account.ID, fresh.IdentityBindingID, write.InvocationID)
	if err != nil {
		return "", err
	}
	run.Invocations = []audit.Invocation{{InvocationID: owned.InvocationID, Capability: owned.Capability, Version: owned.Version, Status: owned.Status}}
	return target + " · " + owned.Status + " · " + owned.InvocationID, nil
}

func (s *Service) selectionReceipt(ctx context.Context, p *identity.Principal, run *Run) (string, error) {
	fresh, err := s.receiptPrincipal(ctx, p)
	if err != nil {
		return "", err
	}
	target := run.plan.terminal
	defs, err := s.gateway.AgentDefinitionsFor(identity.WithPrincipal(ctx, fresh), []string{target})
	if err != nil {
		return "", err
	}
	if len(defs) != 1 || defs[0].Key() != target {
		return "", contracts.Problem("context_changed")
	}
	calls, err := s.audit.ListByCorrelation(ctx, run.TenantID, run.CorrelationID)
	if err != nil {
		return "", err
	}
	var receipt string
	for _, inv := range calls {
		if !directTaskCall(inv, run.ID) {
			continue
		}
		if receipt != "" || inv.Capability+"@"+inv.Version != target || inv.Digest != contracts.Digest(run.plan.steps[target][0]) {
			return "", contracts.Problem("context_changed")
		}
		switch contracts.Status(inv.Status) {
		case contracts.StatusSucceeded, contracts.StatusAwaitingApproval:
			receipt = target + " · " + inv.Status
		case contracts.StatusFailed, contracts.StatusCancelled:
			return "", contracts.Problem(inv.ErrorCode)
		default:
			return "", contracts.Problem("unavailable")
		}
	}
	if receipt == "" {
		return "", contracts.Problem("context_changed")
	}
	run.Invocations = calls
	return receipt, nil
}

func (plan *taskPlan) constrain(a *tools.Adapter) {
	if plan == nil {
		return
	}
	existing := a.Allow
	a.Allow = func(d contracts.Definition) bool {
		if existing != nil && !existing(d) {
			return false
		}
		if !plan.strict {
			return true
		}
		if d.ReadOnly {
			return len(plan.reads[d.Entity]) > 0 && slices.Contains(d.Input.Required, "id")
		}
		return len(plan.steps[d.Key()]) > 0
	}
	a.CheckInput = func(d contracts.Definition, in contracts.Input) bool {
		if !d.ReadOnly && plan.previous[d.Name+":"+contracts.Digest(in)] {
			return false
		}
		if !plan.strict {
			return true
		}
		if d.ReadOnly {
			var arg struct{ ID int64 }
			return len(in) == 1 && contracts.Bind(in, &arg) == nil && slices.Contains(plan.reads[d.Entity], arg.ID)
		}
		return slices.ContainsFunc(plan.steps[d.Key()], func(step contracts.Input) bool { return contracts.Digest(step) == contracts.Digest(in) })
	}
}

func (s *Service) visibleRuns(ctx context.Context, p *identity.Principal, runs []Run) ([]Run, error) {
	if len(runs) == 0 {
		return runs, nil
	}
	ids := make([]int64, len(runs))
	for i := range runs {
		ids[i] = runs[i].ID
	}
	hidden, err := s.Core.Q.AITaskHiddenRuns(ctx, dbgen.AITaskHiddenRunsParams{
		TenantID: p.TenantID, AccountID: p.Account.ID, DepartmentID: p.Account.DepartmentID, BindingID: p.IdentityBindingID,
		SubjectID: p.SubjectID, OrganizationID: p.ActingOrganization.OrganizationID, Portal: p.ActingOrganization.Portal, RunIds: ids})
	if err != nil {
		return nil, err
	}
	return slices.DeleteFunc(runs, func(r Run) bool { return slices.Contains(hidden, r.ID) }), nil
}

func (s *Store) bindTaskChild(ctx context.Context, q *dbgen.Queries, p *identity.Principal, parent *Run, next *Run, plan *taskPlan) error {
	if plan == nil {
		return nil
	}
	t, err := q.AILockTask(ctx, taskLock(p, parent.ID))
	if err != nil {
		return taskError(err)
	}
	if t.Status != "waiting" || t.Revision != plan.state.Revision || (plan.claim > 0 && plan.claim != t.Attempts) {
		return contracts.Problem("conflict")
	}
	next.taskParent, next.taskRoot, next.plan = parent.ID, t.RootRunID, plan
	return updateTask(ctx, q, p.TenantID, parent.ID, t.Revision, "resumed", "")
}

func (s *Service) expireTaskWaits(ctx context.Context) error {
	return pgx.BeginFunc(ctx, s.Core.Pool, func(tx pgx.Tx) error {
		q := dbgen.New(tx)
		list, err := q.AIExpireTaskWaits(ctx)
		if err != nil {
			return err
		}
		for _, t := range list {
			if err = stopTask(ctx, q, t.TenantID, t.AccountID, t.RunID, t.Revision, "expired"); err != nil {
				return err
			}
		}
		return nil
	})
}

// Parent run IDs form the only valid causation link for direct Agent calls.
func directTaskCall(inv audit.Invocation, id int64) bool {
	return inv.Origin == string(contracts.OriginAgent) && inv.CausationID == "run:"+strconv.FormatInt(id, 10)
}

func expiredTaskWait(items []dbgen.AITaskWaitsRow) bool {
	return slices.ContainsFunc(items, func(w dbgen.AITaskWaitsRow) bool { return w.Status == "waiting" && !w.ExpiresAt.Time.After(time.Now()) })
}
