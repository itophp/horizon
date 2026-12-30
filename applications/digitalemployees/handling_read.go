package digitalemployees

import (
	"context"
	"horizon/foundation/kernel/capability/contracts"
	db "horizon/internal/repository/dbgen/digitalemployeedb"
)

func readTrial(ctx context.Context, q *db.Queries, tenant string, actor int64, name, state string, taskID int64, keyword string, size, offset int32) ([]map[string]any, int64, error) {
	out := make([]map[string]any, 0, size)
	switch name {
	case prefix + "task.list":
		if state == "all" {
			state = ""
		}
		total, err := q.TaskCount(ctx, db.TaskCountParams{TenantID: tenant, FilterState: state})
		if err != nil {
			return nil, 0, err
		}
		tasks, err := q.HandlingTasks(ctx, db.HandlingTasksParams{TenantID: tenant, ActorID: actor, FilterState: state, PageSize: size, PageOffset: offset})
		if err != nil {
			return nil, 0, err
		}
		for _, t := range tasks {
			row := map[string]any{"id": t.ID, "itemId": t.ItemID, "dutyId": t.DutyID, "employeeName": t.EmployeeName, "version": t.Version,
				"objectRef": t.ObjectRef, "eventKey": t.EventKey, "sample": t.Sample, "part": t.Part, "kind": t.Kind, "state": t.State, "revision": t.Revision,
				"automatic": t.Automatic, "mine": t.Mine, "available": t.Available, "createdAt": timestamp(t.CreatedAt)}
			if t.Note != "" {
				row["note"] = t.Note
			}
			if t.ParentID.Valid {
				row["parentId"] = t.ParentID.Int64
			}
			if t.ReceiptID.Valid {
				row["receiptId"] = t.ReceiptID.Int64
			}
			out = append(out, row)
		}
		return out, total, nil
	case prefix + "task.targets":
		src, err := q.TargetSource(ctx, db.TargetSourceParams{TenantID: tenant, ID: taskID})
		if err != nil {
			return nil, 0, err
		}
		if src.OwnerID.Valid && src.OwnerID.Int64 != actor {
			return nil, 0, contracts.Problem("forbidden")
		}
		if !src.Enabled || src.Kind != "customer" || (src.State != "open" && src.State != "held") {
			return nil, 0, contracts.Problem("conflict")
		}
		total, err := q.TargetCount(ctx, db.TargetCountParams{TenantID: tenant, Keyword: keyword})
		if err != nil {
			return nil, 0, err
		}
		targets, err := q.FollowupTargets(ctx, db.FollowupTargetsParams{TenantID: tenant, Keyword: keyword, PageSize: size, PageOffset: offset})
		if err != nil {
			return nil, 0, err
		}
		for _, t := range targets {
			out = append(out, map[string]any{"id": t.ID, "employeeName": t.EmployeeName, "version": t.Version, "goal": t.Goal, "taskId": src.ID, "revision": src.Revision})
		}
		return out, total, nil
	case prefix + "receipt.list":
		total, err := q.ReceiptCount(ctx, tenant)
		if err != nil {
			return nil, 0, err
		}
		receipts, err := q.TrialReceipts(ctx, db.TrialReceiptsParams{TenantID: tenant, PageSize: size, PageOffset: offset})
		if err != nil {
			return nil, 0, err
		}
		for _, r := range receipts {
			out = append(out, map[string]any{"id": r.ID, "objectRef": r.ObjectRef, "part": r.Part, "sample": r.Sample, "eventKey": r.EventKey,
				"automatic": r.Automatic, "createdAt": timestamp(r.CreatedAt), "taskId": r.TaskID})
		}
		return out, total, nil
	default:
		return nil, 0, contracts.Problem("not_found")
	}
}
