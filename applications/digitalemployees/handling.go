package digitalemployees

import (
	"context"
	"errors"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"horizon/foundation/kernel/capability/contracts"
	db "horizon/internal/repository/dbgen/digitalemployeedb"
)

// Called only for a newly accepted checkpoint, while the originating duty is locked.
// Retain a human hold across updates to the same attachment or order.
func planTrialTasks(ctx context.Context, q *db.Queries, tenant string, duty, item int64, sample string) error {
	old, err := q.SupersedeTasks(ctx, db.SupersedeTasksParams{TenantID: tenant, ItemID: item})
	if err != nil {
		return err
	}
	add := func(kind string, part int64) error {
		input := db.AddTrialTaskParams{TenantID: tenant, ItemID: item, DutyID: duty, Kind: kind, Part: part}
		for _, prev := range old {
			if !prev.ParentID.Valid && prev.Part == part {
				input.OwnerID = prev.OwnerID
			}
		}
		_, err := q.AddTrialTask(ctx, input)
		return err
	}
	switch sample {
	case "H01":
		return add("intake", 1)
	case "H02":
		if err := add("intake", 1); err != nil {
			return err
		}
		return add("verify", 2)
	case "H03", "H06":
		return add("verify", 1)
	case "H05", "C01":
		return add("customer", 0)
	case "F01", "F02", "F04", "F05", "F06", "F07":
		return add("order", 0)
	case "H04", "H07", "F03":
		return nil
	default:
		return contracts.Invalid("enum", "sample", "")
	}
}

func refID(id int64) pgtype.Int8 { return pgtype.Int8{Int64: id, Valid: true} }

func authorizeIntake(ctx context.Context, q *db.Queries, tenant string, actor int64, name string, c command) (int64, error) {
	d, err := q.LockDuty(ctx, db.LockDutyParams{TenantID: tenant, ID: c.ID})
	if err != nil {
		return 0, err
	}
	if name == prefix+"automation.approve" {
		if !d.Enabled || d.Source != "mail" {
			return 0, contracts.Problem("conflict")
		}
		return q.ApproveIntake(ctx, db.ApproveIntakeParams{TenantID: tenant, DutyID: d.ID, ApprovedBy: actor})
	}
	id, err := q.RevokeIntake(ctx, db.RevokeIntakeParams{TenantID: tenant, DutyID: d.ID, ID: c.ApprovalID, RevokedBy: refID(actor)})
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, contracts.Problem("conflict")
	}
	if err != nil {
		return 0, err
	}
	return id, q.InvalidateQueue(ctx, db.InvalidateQueueParams{TenantID: tenant, DutyID: d.ID})
}

// Lock the source first. Child assignments only go from mail to order and never
// the other way around. All effects of a newer checkpoint take the same lock.
func handleTrial(ctx context.Context, q *db.Queries, tenant string, actor int64, d contracts.Definition, c command) (int64, string, error) {
	name := d.Name
	event := d.SuccessEvents[0]
	if name == prefix+"automation.approve" || name == prefix+"automation.revoke" {
		id, err := authorizeIntake(ctx, q, tenant, actor, name, c)
		return id, event, err
	}
	auto := name == autoFile
	route, err := q.TaskRoute(ctx, db.TaskRouteParams{TenantID: tenant, ID: c.ID})
	if err != nil {
		return 0, "", err
	}
	enabled := true
	if auto {
		// A busy duty stays queued. Do not wait behind a human transaction
		// while unrelated tenants also have work on this page.
		if route.SourceID != route.DutyID {
			return c.ID, d.SuccessEvents[1], nil
		}
		_, err = q.TryLockAutomaticDuty(ctx, db.TryLockAutomaticDutyParams{TenantID: tenant, ID: route.SourceID})
		if errors.Is(err, pgx.ErrNoRows) {
			return c.ID, d.SuccessEvents[1], nil
		}
		if err != nil {
			return 0, "", err
		}
	} else {
		source, err := q.LockDuty(ctx, db.LockDutyParams{TenantID: tenant, ID: route.SourceID})
		if err != nil {
			return 0, "", err
		}
		enabled = source.Enabled
	}
	if route.DutyID != route.SourceID {
		target, err := q.LockDuty(ctx, db.LockDutyParams{TenantID: tenant, ID: route.DutyID})
		if err != nil {
			return 0, "", err
		}
		enabled = enabled && target.Enabled
	}
	t, err := q.LockHandlingTask(ctx, db.LockHandlingTaskParams{TenantID: tenant, ID: c.ID})
	if err != nil {
		return 0, "", err
	}
	current := enabled && t.CurrentKey == t.EventKey && t.Revision == c.Revision
	if auto {
		if !current || !t.Approved || t.State != "open" || t.OwnerID.Valid || t.Kind != "intake" || t.Part != 1 || t.Sample != "H01" || t.Action != "propose_intake" {
			return t.ID, d.SuccessEvents[1], nil
		}
	} else if !current || (t.State != "open" && t.State != "held") {
		return 0, "", contracts.Problem("conflict")
	} else if t.OwnerID.Valid && t.OwnerID.Int64 != actor {
		return 0, "", contracts.Problem("forbidden")
	}
	next := db.UpdateHandlingTaskParams{TenantID: tenant, ID: t.ID, Revision: t.Revision, OwnerID: t.OwnerID}
	result := t.ID
	switch name {
	case prefix + "task.take":
		if t.State != "open" {
			return 0, "", contracts.Problem("conflict")
		}
		next.State, next.OwnerID = "held", refID(actor)
	case prefix + "task.release":
		if t.State != "held" {
			return 0, "", contracts.Problem("conflict")
		}
		next.State, next.OwnerID = "open", pgtype.Int8{}
	case prefix + "task.file", autoFile:
		if t.Kind != "intake" || t.Part != 1 || (t.Sample != "H01" && t.Sample != "H02") {
			return 0, "", contracts.Problem("conflict")
		}
		receipt, created, err := fileAttachment(ctx, q, tenant, actor, t, auto)
		if err != nil {
			return 0, "", err
		}
		next.State, next.ReceiptID = "done", refID(receipt)
		if auto {
			next.ApprovalID = t.ApprovalID
		}
		if !created {
			event = prefix + "task.receiptReused"
			if auto {
				event = prefix + "automation.receiptReused"
			}
		}
	case prefix + "task.forward":
		if t.Kind != "customer" {
			return 0, "", contracts.Problem("conflict")
		}
		target, err := q.LockTargetDuty(ctx, db.LockTargetDutyParams{TenantID: tenant, ID: c.TargetDutyID})
		if err != nil {
			return 0, "", err
		}
		if !target.Enabled {
			return 0, "", contracts.Problem("conflict")
		}
		result, err = q.AddTrialTask(ctx, db.AddTrialTaskParams{TenantID: tenant, DutyID: target.ID, ItemID: t.ItemID, Kind: "followup", ParentID: refID(t.ID)})
		if err != nil {
			return 0, "", err
		}
		next.State = "waiting"
	case prefix + "task.complete", prefix + "task.decline":
		next.State = "declined"
		if name == prefix+"task.complete" {
			if t.Kind == "intake" {
				return 0, "", contracts.Problem("conflict")
			}
			next.State = "done"
		}
		note := strings.TrimSpace(c.Note)
		if note != "" {
			next.Note = pgtype.Text{String: note, Valid: true}
		}
		if t.ParentID.Valid {
			n, err := q.ReturnFollowup(ctx, db.ReturnFollowupParams{TenantID: tenant, ID: t.ParentID.Int64, Note: note})
			if err != nil {
				return 0, "", err
			}
			if n != 1 {
				return 0, "", contracts.Problem("conflict")
			}
		}
	default:
		return 0, "", contracts.Problem("not_found")
	}
	_, err = q.UpdateHandlingTask(ctx, next)
	return result, event, err
}

// A replay can arrive under a different duty. The ledger's unique business key
// resolves this race in the same transaction as the task and the Outbox event.
func fileAttachment(ctx context.Context, q *db.Queries, tenant string, actor int64, t db.LockHandlingTaskRow, automatic bool) (int64, bool, error) {
	id, err := q.CreateTrialReceipt(ctx, db.CreateTrialReceiptParams{TenantID: tenant, ItemID: t.ItemID, ObjectRef: t.ObjectRef,
		Part: t.Part, Sample: t.Sample, EventKey: t.EventKey, Automatic: automatic, ActorID: actor})
	if !errors.Is(err, pgx.ErrNoRows) {
		return id, true, err
	}
	id, err = q.ExistingTrialReceipt(ctx, db.ExistingTrialReceiptParams{TenantID: tenant, ObjectRef: t.ObjectRef, Part: t.Part})
	return id, false, err
}
