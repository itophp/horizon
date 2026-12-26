package harness

import (
	"context"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"

	"horizon/foundation/kernel/capability/contracts"
	"horizon/foundation/kernel/capability/gateway"
	"horizon/foundation/system/identity"
	"horizon/internal/repository/dbgen"
)

func (m *TaskModule) request(ctx context.Context, tx pgx.Tx, in contracts.Input) (contracts.Output, error) {
	var arg struct {
		Kind, SourceInvocationID, DeviceID string
		ReviewID                           int64
	}
	if err := contracts.Bind(in, &arg); err != nil {
		return contracts.Output{}, err
	}
	p, err := taskOwner(ctx)
	if err != nil {
		return contracts.Output{}, err
	}
	task, ok := gateway.CurrentTaskReference(ctx)
	meta, called := gateway.CurrentInvocation(ctx)
	if !ok || !called || meta.Origin != contracts.OriginAgent || p.TokenHash == "" || task.RunID <= 0 ||
		task.AccountID != p.Account.ID || task.TenantID != p.TenantID || task.IdentityBindingID != p.IdentityBindingID {
		return contracts.Output{}, contracts.Problem("forbidden")
	}
	if (arg.Kind == clarification) != (arg.SourceInvocationID != "") || (arg.Kind == deviceSignOut) != (arg.DeviceID != "") || (arg.Kind == accessReview) != (arg.ReviewID > 0) {
		return contracts.Output{}, contracts.Invalid("contractMismatch", "kind", "one corresponding reference")
	}
	q := dbgen.New(tx)
	turn, err := q.AILockTask(ctx, taskLock(p, task.RunID))
	if err != nil {
		return contracts.Output{}, taskError(err)
	}
	if turn.Status != "running" || turn.RunStatus != StatusRunning {
		return contracts.Output{}, contracts.Problem("conflict")
	}
	req := dbgen.AICreateTaskWaitParams{TenantID: p.TenantID, RunID: task.RunID, Kind: arg.Kind, SourceInvocation: meta.InvocationID}
	if arg.Kind == clarification {
		def, _, err := m.choiceSource(ctx, q, p, task.RunID, arg.SourceInvocationID)
		if err != nil {
			return contracts.Output{}, err
		}
		req.SourceInvocation = arg.SourceInvocationID
		req.ResourceRef = arg.SourceInvocationID
		req.Capability, req.CapabilityVersion = def.Name, def.Version
	} else {
		req.Capability, req.CapabilityVersion, err = m.Core.Identity.TaskTarget(ctx, tx, arg.DeviceID, arg.ReviewID)
		if err != nil {
			return contracts.Output{}, err
		}
		req.ResourceRef = arg.DeviceID
		if arg.Kind == accessReview {
			req.ResourceRef = strconv.FormatInt(arg.ReviewID, 10)
		}
	}
	w, err := q.AICreateTaskWait(ctx, req)
	if err != nil {
		return contracts.Output{}, taskError(err)
	}
	out := taskResult(task.RunID, w.Revision, "waiting", "ai.task.requested")
	out.Data.(map[string]any)["expiresAt"] = w.ExpiresAt.Time.UTC().Format(time.RFC3339)
	return out, nil
}

// Complete is called only inside the real IAM transaction. The opaque reference
// is not a proof. A mismatched action or stale wait rolls back the original write.
func (m *TaskModule) Complete(ctx context.Context, tx pgx.Tx, ref string, revision int64, capability, resource string) error {
	p, err := taskOwner(ctx)
	if err != nil {
		return err
	}
	meta, ok := gateway.CurrentInvocation(ctx)
	if !ok || !taskHuman(ctx, p) || !meta.InTransaction || meta.Capability != capability {
		return contracts.Problem("forbidden")
	}
	q := dbgen.New(tx)
	rows, err := q.AITaskList(ctx, taskScope(p, taskQuery{Ref: ref, Limit: 1}))
	if err != nil {
		return err
	}
	if len(rows) != 1 {
		return contracts.Problem("not_found")
	}
	kind := deviceSignOut
	switch capability {
	case "identity.review.decide":
		kind = accessReview
	case "identity.session.revoke":
	default:
		return contracts.Problem("forbidden")
	}
	return recordDecision(ctx, q, p, dbgen.AIResolveTaskWaitParams{
		TenantID: p.TenantID, RunID: rows[0].RunID, Ref: ref, Revision: revision, Kind: kind, ResourceRef: resource,
		Capability: capability, CapabilityVersion: meta.Version, InvocationID: meta.InvocationID})
}

func recordDecision(ctx context.Context, q *dbgen.Queries, p *identity.Principal, params dbgen.AIResolveTaskWaitParams) error {
	t, err := q.AILockTask(ctx, taskLock(p, params.RunID))
	if err != nil {
		return taskError(err)
	}
	if t.Status != "waiting" {
		return contracts.Problem("conflict")
	}
	n, err := q.AIResolveTaskWait(ctx, params)
	if err != nil {
		return err
	}
	if n != 1 {
		return contracts.Problem("conflict")
	}
	// This row is also the durable resumption intent. The last proof and
	// eligibility become visible together. Page requests use the same fence.
	return updateTask(ctx, q, p.TenantID, params.RunID, t.Revision, "waiting", "")
}

func updateTask(ctx context.Context, q *dbgen.Queries, tenant string, id, revision int64, status, code string) error {
	n, err := q.AIUpdateTask(ctx, dbgen.AIUpdateTaskParams{TenantID: tenant, RunID: id, Revision: revision, NextStatus: status, ErrorCode: code})
	if err != nil {
		return err
	}
	if n != 1 {
		return contracts.Problem("conflict")
	}
	return nil
}

func (m *TaskModule) cancel(ctx context.Context, tx pgx.Tx, in contracts.Input) (contracts.Output, error) {
	p, err := taskOwner(ctx)
	if err != nil {
		return contracts.Output{}, err
	}
	if !taskHuman(ctx, p) {
		return contracts.Output{}, contracts.Problem("forbidden")
	}
	var req struct{ RunID, Revision int64 }
	if err := contracts.Bind(in, &req); err != nil {
		return contracts.Output{}, err
	}
	q := dbgen.New(tx)
	turn, err := q.AILockTask(ctx, taskLock(p, req.RunID))
	if err != nil {
		return contracts.Output{}, taskError(err)
	}
	if turn.Status != "waiting" || req.Revision != turn.Revision {
		return contracts.Output{}, contracts.Problem("conflict")
	}
	if err = stopTask(ctx, q, p.TenantID, p.Account.ID, req.RunID, turn.Revision, "cancelled"); err != nil {
		return contracts.Output{}, err
	}
	return taskResult(req.RunID, turn.Revision+1, "cancelled", "ai.task.cancelled"), nil
}

func stopTask(ctx context.Context, q *dbgen.Queries, tenant string, account, id, revision int64, status string) error {
	if err := updateTask(ctx, q, tenant, id, revision, status, status); err != nil {
		return err
	}
	if err := q.AIStopTaskWaits(ctx, dbgen.AIStopTaskWaitsParams{TenantID: tenant, RunID: id, Status: status}); err != nil {
		return err
	}
	return q.AIWithdrawPendingApprovals(ctx, dbgen.AIWithdrawPendingApprovalsParams{TenantID: tenant, AccountID: account, RunID: id})
}
