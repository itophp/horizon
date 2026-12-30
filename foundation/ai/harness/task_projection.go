package harness

import (
	"context"
	"time"

	"horizon/foundation/kernel/approval"
	"horizon/foundation/kernel/capability/contracts"
	"horizon/foundation/system/governance"
	"horizon/foundation/system/identity"
	"horizon/internal/repository/dbgen"
)

type taskQuery struct {
	RunID, BeforeID int64
	Ref             string
	Limit           int32
}

func (m *TaskModule) list(ctx context.Context, in contracts.Input) (contracts.Output, error) {
	q := taskQuery{Limit: 20}
	if err := contracts.Bind(in, &q); err != nil {
		return contracts.Output{}, err
	}
	rows, err := m.project(ctx, q, false)
	if err != nil {
		return contracts.Output{}, err
	}
	data := map[string]any{"items": rows}
	if len(rows) > int(q.Limit) {
		data["items"] = rows[:q.Limit]
		data["nextBeforeId"] = rows[q.Limit-1]["runId"]
	}
	return contracts.Output{Data: data}, nil
}

func (m *TaskModule) detail(ctx context.Context, in contracts.Input) (contracts.Output, error) {
	var q taskQuery
	if err := contracts.Bind(in, &q); err != nil {
		return contracts.Output{}, err
	}
	if (q.RunID == 0) == (q.Ref == "") {
		return contracts.Output{}, contracts.Invalid("required", "runId", "runId or ref")
	}
	q.Limit = 1
	rows, err := m.project(ctx, q, true)
	if err != nil {
		return contracts.Output{}, err
	}
	if len(rows) == 0 {
		return contracts.Output{}, contracts.Problem("not_found")
	}
	return contracts.Output{Data: rows[0]}, nil
}

func taskScope(p *identity.Principal, q taskQuery) dbgen.AITaskListParams {
	return dbgen.AITaskListParams{TenantID: p.TenantID, AccountID: p.Account.ID, DepartmentID: p.Account.DepartmentID,
		BindingID: p.IdentityBindingID, SubjectID: p.SubjectID, OrganizationID: p.ActingOrganization.OrganizationID, Portal: p.ActingOrganization.Portal,
		RunID: q.RunID, BeforeID: q.BeforeID, WaitRef: q.Ref, MaxRows: q.Limit + 1}
}

func (m *TaskModule) project(ctx context.Context, q taskQuery, detail bool) ([]map[string]any, error) {
	p, err := taskOwner(ctx)
	if err != nil {
		return nil, err
	}
	if m.Core == nil || m.Core.Q == nil || m.Gateway == nil {
		return nil, contracts.Problem("unavailable")
	}
	human := taskHuman(ctx, p)
	if !human && q.Ref != "" {
		return nil, contracts.Problem("forbidden")
	}
	rows, err := m.Core.Q.AITaskList(ctx, taskScope(p, q))
	if err != nil {
		return nil, err
	}
	out := make([]map[string]any, 0, len(rows))
	if len(rows) == 0 {
		return out, nil
	}
	ids := make([]int64, 0, len(rows))
	task := map[int64]map[string]any{}
	for _, r := range rows {
		ids = append(ids, r.RunID)
		item := map[string]any{"rootRunId": r.RootRunID, "runId": r.RunID, "revision": r.Revision,
			"status": r.Status, "runStatus": r.RunStatus, "createdAt": r.CreatedAt.Time.UTC().Format(time.RFC3339),
			"canCancel": p.TokenHash != "" && r.Status == "waiting", "items": []map[string]any{}}
		if r.ParentID > 0 {
			item["parentRunId"] = r.ParentID
		}
		if r.ChildID > 0 {
			item["childRunId"] = r.ChildID
		}
		if r.ErrorCode != "" {
			item["errorCode"] = r.ErrorCode
		}
		if human && r.SessionID != "" {
			item["sessionId"] = r.SessionID
		}
		if r.PageExpiry.Valid {
			state := "waiting"
			if r.PageClaimed {
				state = "executing"
			}
			if !r.PageExpiry.Time.After(time.Now()) {
				state = "expired"
			}
			addSource(item, map[string]any{"kind": "page", "status": state, "expiresAt": r.PageExpiry.Time.UTC().Format(time.RFC3339), "canAct": false})
		}
		task[r.RunID] = item
		out = append(out, item)
	}
	waits, err := m.Core.Q.AITaskWaits(ctx, dbgen.AITaskWaitsParams{TenantID: p.TenantID, RunIds: ids})
	if err != nil {
		return nil, err
	}
	// If one outstanding handoff has expired, none of its siblings can
	// advance the task, even before the cleanup worker has seen it.
	now := time.Now()
	for _, w := range waits {
		turn := task[w.RunID]
		if turn["status"] == "waiting" && w.Status == "waiting" && !w.ExpiresAt.Time.After(now) {
			turn["status"], turn["errorCode"], turn["canCancel"] = "expired", "expired", false
		}
	}
	cards, err := m.Core.Q.AITaskApprovals(ctx, dbgen.AITaskApprovalsParams{TenantID: p.TenantID, RunIds: ids})
	if err != nil {
		return nil, err
	}
	for _, card := range cards {
		source := map[string]any{"kind": "approval", "status": card.Status, "decision": card.ApprovalStatus,
			"expiresAt": card.ExpiresAt.Time.UTC().Format(time.RFC3339), "canAct": false}
		if card.Protected {
			source["kind"] = "secure_input"
		}
		if card.ApprovalStatus == "pending" && !card.ExpiresAt.Time.After(now) {
			source["decision"] = "expired"
		}
		if human {
			source["approvalId"] = card.ApprovalID
			source["invocationId"] = card.InvocationID
			authorized := m.visible(p, card.Capability, card.CapabilityVersion)
			if authorized {
				source["capability"] = card.Capability
			}
			if card.ErrorCode != "" {
				source["errorCode"] = card.ErrorCode
			}
			if authorized && task[card.RunID]["status"] == "waiting" && source["decision"] == "pending" && card.Approval == string(contracts.ApprovalConfirm) {
				source["canAct"] = true
				if card.Protected {
					original, err := approval.NewStore(m.Core.Pool).Get(ctx, p.TenantID, card.ApprovalID)
					if err != nil {
						return nil, err
					}
					fields, protected := m.Gateway.SecureApprovalFields(original, p)
					source["canAct"] = protected && len(fields) > 0
				}
			}
		}
		addSource(task[card.RunID], source)
	}
	flows, err := m.Core.Q.AITaskWorkflows(ctx, dbgen.AITaskWorkflowsParams{TenantID: p.TenantID, RunIds: ids})
	if err != nil {
		return nil, err
	}
	for _, f := range flows {
		source := map[string]any{"kind": "workflow", "status": f.Status, "canAct": false}
		if human {
			source["workflowRunId"] = f.WorkflowRunID
			source["invocationId"] = f.InvocationID
		}
		addSource(task[f.RunID], source)
	}
	for _, w := range waits {
		turn := task[w.RunID]
		status := w.Status
		if status == "waiting" && turn["status"] == "expired" {
			status = "expired"
		}
		source := map[string]any{"kind": w.Kind, "status": status, "expiresAt": w.ExpiresAt.Time.UTC().Format(time.RFC3339), "canAct": false}
		if human {
			source["ref"] = w.Ref.String()
			source["revision"] = w.Revision
			authorized := m.visible(p, w.Capability, w.CapabilityVersion)
			source["canAct"] = authorized && status == "waiting" && turn["status"] == "waiting"
			if authorized {
				source["capability"] = w.Capability
				if w.ProofInvocation.Valid {
					source["proofId"] = w.ProofInvocation.String
				}
				if detail && w.Kind != clarification {
					source["resourceRef"] = w.ResourceRef
				}
				if detail && w.Kind == clarification && source["canAct"] == true {
					options, err := m.choices(ctx, p, w)
					if err != nil {
						source["canAct"] = false
						source["errorCode"] = governance.Code(err)
					} else {
						source["choices"] = options
						source["canAct"] = len(options) > 0
					}
				}
			}
		}
		addSource(turn, source)
	}
	return out, nil
}

func (m *TaskModule) visible(p *identity.Principal, name, version string) bool {
	if m.Catalog == nil {
		return false
	}
	e, ok := m.Catalog.Resolve(name, version)
	return ok && p.MayInvoke(e.Definition)
}

func addSource(turn, source map[string]any) {
	turn["items"] = append(turn["items"].([]map[string]any), source)
}
