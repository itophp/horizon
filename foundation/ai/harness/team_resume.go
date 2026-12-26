package harness

import (
	"context"
	"encoding/json"
	"maps"
	"slices"

	"horizon/foundation/ai/configuration"
	aicontext "horizon/foundation/ai/context"
	"horizon/foundation/kernel/capability/contracts"
	"horizon/foundation/system/governance"
	"horizon/foundation/system/identity"
	"horizon/internal/repository/dbgen"
)

const dependencyPending = "dependency_pending"

// Resolve all models together before persisting work that may cross requests.
// Store configuration digests only. Resolve credentials again at execution.
func pinTeam(ctx context.Context, core *governance.Core, q *dbgen.Queries, tenant string, profile configuration.Agent) (governance.AIModel, map[string]string, error) {
	members, err := configuration.ResolveTeam(ctx, q, tenant, profile)
	if err != nil {
		return governance.AIModel{}, nil, err
	}
	profiles := []string{profile.ModelProfile}
	for _, member := range profile.SubAgents {
		profiles = append(profiles, members[member.Ref].ModelProfile)
	}
	models, err := core.ResolveTeamModelsTx(ctx, q, tenant, profiles)
	if err != nil {
		return governance.AIModel{}, nil, err
	}
	pins := make(map[string]string, len(members))
	for ref, child := range members {
		pins[ref] = modelConfiguration(models[child.ModelProfile])
	}
	return models[profile.ModelProfile], pins, nil
}

// A fixed workflow has exactly one node per version. Across approval turns
// display the newest attempt for each node. Dynamic delegations are distinct,
// even when the manager asked the same specialist twice.
func listTeam(ctx context.Context, q *dbgen.Queries, p *identity.Principal, runID int64, profile configuration.Agent) ([]dbgen.AIListBranchesRow, error) {
	workflow := profile.Collaboration == "workflow"
	rows, err := q.AIListBranches(ctx, dbgen.AIListBranchesParams{
		TenantID: p.TenantID, AccountID: p.Account.ID, RunID: runID, DepartmentID: p.Account.DepartmentID, BindingID: p.IdentityBindingID,
		SubjectID: p.SubjectID, OrganizationID: p.ActingOrganization.OrganizationID, Portal: p.ActingOrganization.Portal, Workflow: workflow,
	})
	if err != nil {
		return nil, err
	}
	latest := map[string]int64{}
	denied := false
	for i := range rows {
		b := &rows[i]
		latest[b.AgentRef] = b.ID
		if b.Status != StatusAwaitingApproval || b.ErrorCode == dependencyPending {
			continue
		}
		switch contracts.Status(b.ApprovalStatus) {
		case contracts.StatusSucceeded:
			b.Status = StatusCompleted
		case contracts.StatusFailed, contracts.StatusCancelled:
			b.Status, b.ErrorCode = StatusFailed, b.ApprovalError
			if b.ErrorCode == "cancelled" {
				b.Status = StatusCancelled
			}
			denied = true
		}
	}
	if workflow {
		rows = slices.DeleteFunc(rows, func(row dbgen.AIListBranchesRow) bool { return latest[row.AgentRef] != row.ID })
		// The existing approval machinery switches the entire turn to
		// restricted recovery after a denial. Do not schedule more nodes.
		for i := range rows {
			if (denied || rows[i].Stopped) && rows[i].ErrorCode == dependencyPending {
				rows[i].Status, rows[i].ErrorCode = StatusFailed, "dependency_failed"
			}
		}
	}
	return rows, nil
}

func (s *Service) resumeTeam(ctx context.Context, p *identity.Principal, parent *Run, profile configuration.Agent, pins map[string]string, previousStamp string, plan *taskPlan, block *aicontext.Context) error {
	rows, err := listTeam(ctx, s.Q, p, parent.ID, profile)
	if err != nil {
		return err
	}
	if !slices.ContainsFunc(rows, func(b dbgen.AIListBranchesRow) bool { return b.ErrorCode == dependencyPending }) {
		return nil
	}
	if profile.Collaboration != "workflow" || len(rows) != len(profile.SubAgents) {
		return contracts.Problem("context_changed")
	}
	_, fresh, err := pinTeam(ctx, s.Core, s.Q, p.TenantID, profile)
	if err != nil {
		return err
	}
	if !maps.Equal(fresh, pins) {
		return contracts.Problem("context_changed")
	}

	// Approval may itself change a resource revision. In that case the
	// public approval receipt can still be used, but no cached model report.
	stamp, err := s.authorityStamp(ctx)
	if err != nil {
		return err
	}
	block.TeamAuthority = stamp

	// Only blocked nodes may execute. A missing receipt is never evidence
	// of a successful write, even if an approval was accepted.
	plan.branches = make(map[string]branchResult, len(rows))
	for _, row := range rows {
		if _, ok := pins[row.AgentRef]; !ok {
			return contracts.Problem("context_changed")
		}
		if row.ErrorCode == dependencyPending {
			continue
		}
		result := branchResult{ID: row.ID, Ref: row.AgentRef, Status: row.Status, ErrorCode: row.ErrorCode}
		switch row.Status {
		case StatusCompleted:
			if row.ApprovedCall == "" && previousStamp != stamp {
				return contracts.Problem("context_changed")
			}
			result.Report = &specialistReport{Summary: row.Summary}
			if json.Unmarshal(row.InvocationIds, &result.Report.Evidence) != nil || json.Unmarshal(row.Limitations, &result.Report.Limitations) != nil {
				return contracts.Problem("context_changed")
			}
			if row.ApprovedCall != "" {
				result.Report.Summary = "The approved action succeeded."
				result.Report.Evidence = []string{row.ApprovedCall}
			}
		case StatusFailed, StatusCancelled:
		default:
			return contracts.Problem("context_changed")
		}
		plan.branches[row.AgentRef] = result
	}
	block.Collaboration, block.TeamModels = profile.Collaboration, pins
	return nil
}
