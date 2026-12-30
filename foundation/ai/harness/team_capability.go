package harness

import (
	"context"
	"encoding/json"
	"slices"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"

	"horizon/foundation/ai/configuration"
	"horizon/foundation/kernel/capability/contracts"
	"horizon/foundation/kernel/capability/registry"
	"horizon/internal/repository/dbgen"
)

func teamTreeSchema() *contracts.Schema {
	count := contracts.Int(0, 1<<53-1)
	branch := contracts.Object(map[string]*contracts.Schema{
		"id": taskID(), "agentRef": contracts.Text(), "name": contracts.Text(), "model": contracts.Text(),
		"status": contracts.Text(), "summary": contracts.Text(), "errorCode": contracts.Text(), "canCancel": contracts.Bool(),
		"promptTokens": count, "completionTokens": count, "durationMs": count, "toolCalls": count,
		"evidenceCount": count, "limitations": {Type: "array", Items: contracts.Text()},
		"createdAt": contracts.Text(), "dependsOn": {Type: "array", Items: contracts.Text()},
	}, "id", "agentRef", "name", "model", "status", "canCancel", "promptTokens", "completionTokens", "durationMs", "toolCalls", "createdAt", "dependsOn")
	return contracts.Object(map[string]*contracts.Schema{
		"runId": taskID(), "status": contracts.Text(), "promptTokens": count, "completionTokens": count, "durationMs": count,
		"items": {Type: "array", Items: branch},
	}, "runId", "status", "promptTokens", "completionTokens", "durationMs", "items")
}

func (m *TaskModule) teamEntries() []registry.Entry {
	base := func(name, title, description string) contracts.Definition {
		return contracts.Definition{Name: name, Version: taskVersion, Title: title, Description: description, Domain: "ai", Entity: branchEntity, Authorization: contracts.AuthorizationAuthenticated,
			Layer: contracts.LayerAtomic, Executor: "go:" + name, AllowedOrigins: []contracts.Origin{contracts.OriginHumanUI, contracts.OriginAgent},
			Tags:     []string{contracts.TagSessionRequired, contracts.OrganizationScopedTag, contracts.TagAssistantRequired},
			Approval: contracts.ApprovalAuto}
	}
	get := base("ai.team.get", "Inspect my specialist tasks", "Read the current user's team progress, including individual specialist outcomes and usage.")
	get.Risk, get.ReadOnly, get.TransientResult = contracts.RiskLow, true, true
	get.Input = contracts.Object(map[string]*contracts.Schema{"runId": taskID()}, "runId")
	get.Output = teamTreeSchema()
	cancel := base("ai.team.cancel", "Stop a specialist task", "Stop a running specialist before it starts a write.")
	cancel.Risk, cancel.Effect = contracts.RiskMedium, contracts.EffectIrreversible
	cancel.Idempotency = contracts.Idempotency{Required: true, Scope: "tenant+account+key"}
	cancel.Input = contracts.Object(map[string]*contracts.Schema{"runId": taskID(), "id": taskID()}, "runId", "id")
	cancel.Output = contracts.Object(map[string]*contracts.Schema{"runId": taskID(), "id": taskID(), "status": contracts.Text()}, "runId", "id", "status")
	cancel.SuccessEvents = []string{"ai.team.cancelled"}
	return []registry.Entry{
		{Definition: get, Handler: contracts.Handler{Execute: m.getTeam}},
		{Definition: cancel, Handler: contracts.Handler{ExecuteTx: m.stopBranch}},
	}
}

func (m *TaskModule) getTeam(ctx context.Context, in contracts.Input) (contracts.Output, error) {
	var req struct{ RunID int64 }
	if err := contracts.Bind(in, &req); err != nil {
		return contracts.Output{}, err
	}
	p, err := interactiveTaskOwner(ctx)
	if err != nil {
		return contracts.Output{}, err
	}
	if m.Service == nil {
		return contracts.Output{}, contracts.Problem("unavailable")
	}
	run, err := m.Service.visibleRun(ctx, p, req.RunID)
	if err != nil {
		return contracts.Output{}, err
	}
	profile, ok, err := configuration.ResolveAgent(ctx, m.Core, p.TenantID, "", run.Agent+"@"+run.InstructionVersion)
	if err != nil {
		return contracts.Output{}, err
	}
	if !ok || len(profile.SubAgents) == 0 {
		return contracts.Output{}, contracts.Problem("not_found")
	}
	members, err := configuration.ResolveTeam(ctx, m.Core.Q, p.TenantID, profile)
	if err != nil {
		return contracts.Output{}, err
	}
	rows, err := listTeam(ctx, m.Core.Q, p, run.ID, profile)
	if err != nil {
		return contracts.Output{}, err
	}
	// Match the run detail after a decision without loading tool payloads on polls.
	if run.Status == StatusAwaitingApproval {
		cards, err := m.Core.Q.AITaskApprovals(ctx, dbgen.AITaskApprovalsParams{TenantID: p.TenantID, RunIds: []int64{run.ID}})
		if err != nil {
			return contracts.Output{}, err
		}
		if len(cards) > 0 && !slices.ContainsFunc(cards, func(card dbgen.AITaskApprovalsRow) bool { return invocationPending(card.Status) }) {
			run.Status = StatusCompleted
		}
	}
	leadRef := "ai:" + strconv.FormatInt(run.ID, 10)
	refs := []string{leadRef}
	for _, row := range rows {
		refs = append(refs, branchRef(row.ID))
	}
	measured, err := m.Core.Q.AITeamUsage(ctx, dbgen.AITeamUsageParams{
		TenantID: p.TenantID, AccountID: p.Account.ID, DepartmentID: p.Account.DepartmentID,
		BindingID: p.IdentityBindingID, OrganizationID: p.ActingOrganization.OrganizationID, Portal: p.ActingOrganization.Portal, Refs: refs,
	})
	if err != nil {
		return contracts.Output{}, err
	}
	meters := make(map[string]dbgen.AITeamUsageRow, len(measured))
	for _, meter := range measured {
		meters[meter.RunRef] = meter
	}
	deps := map[string][]string{}
	for _, a := range profile.SubAgents {
		deps[a.Ref] = append([]string{}, a.DependsOn...)
	}
	items := make([]map[string]any, 0, len(rows))
	for _, b := range rows {
		agent, found := members[b.AgentRef]
		if !found {
			return contracts.Output{}, contracts.Problem("context_changed")
		}
		meter := meters[branchRef(b.ID)]
		item := map[string]any{"id": b.ID, "agentRef": b.AgentRef, "name": agent.Name, "model": b.Model, "status": b.Status,
			"promptTokens": max(meter.PromptTokens, int64(b.PromptTokens)), "completionTokens": max(meter.CompletionTokens, int64(b.CompletionTokens)), "durationMs": b.DurationMs,
			"createdAt": b.CreatedAt.Time.UTC().Format(time.RFC3339), "toolCalls": b.ToolCalls,
			"dependsOn": deps[b.AgentRef], "canCancel": b.RunID == run.ID && b.Status == StatusRunning && !b.WriteStarted}
		if b.ErrorCode != "" && b.ErrorCode != dependencyPending {
			item["errorCode"] = b.ErrorCode
		}
		if b.Summary != "" {
			var refs, limitations []string
			if err := json.Unmarshal(b.InvocationIds, &refs); err != nil {
				return contracts.Output{}, err
			}
			if err := json.Unmarshal(b.Limitations, &limitations); err != nil {
				return contracts.Output{}, err
			}
			item["summary"] = b.Summary
			item["limitations"] = limitations
			item["evidenceCount"] = len(refs)
		} else if b.ApprovedCall != "" && b.Status == StatusCompleted {
			item["evidenceCount"] = 1
		}
		items = append(items, item)
	}
	lead := meters[leadRef]
	elapsed := run.Duration
	if run.Status == StatusRunning {
		elapsed = max(0, time.Since(run.CreatedAt))
	}
	return contracts.Output{Data: map[string]any{"runId": run.ID, "status": run.Status,
		"promptTokens": max(lead.PromptTokens, int64(run.PromptTokens)), "completionTokens": max(lead.CompletionTokens, int64(run.CompletionTokens)),
		"durationMs": elapsed.Milliseconds(), "items": items}}, nil
}

func (m *TaskModule) stopBranch(ctx context.Context, tx pgx.Tx, in contracts.Input) (contracts.Output, error) {
	p, err := interactiveTaskOwner(ctx)
	if err != nil {
		return contracts.Output{}, err
	}
	var req struct{ RunID, ID int64 }
	if err = contracts.Bind(in, &req); err != nil {
		return contracts.Output{}, err
	}
	n, err := dbgen.New(tx).AIStopBranch(ctx, dbgen.AIStopBranchParams{TenantID: p.TenantID, AccountID: p.Account.ID, RunID: req.RunID, ID: req.ID,
		DepartmentID: p.Account.DepartmentID, BindingID: p.IdentityBindingID, SubjectID: p.SubjectID,
		OrganizationID: p.ActingOrganization.OrganizationID, Portal: p.ActingOrganization.Portal})
	if err != nil {
		return contracts.Output{}, err
	}
	if n != 1 {
		return contracts.Output{}, contracts.Problem("not_found")
	}
	return contracts.Output{Data: map[string]any{"runId": req.RunID, "id": req.ID, "status": StatusCancelled},
		Events: []contracts.Event{{Type: "ai.team.cancelled", AggregateType: branchEntity, AggregateID: strconv.FormatInt(req.ID, 10)}}}, nil
}
