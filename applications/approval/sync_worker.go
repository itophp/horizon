package approval

import (
	"bytes"
	"context"

	"encoding/json"
	"errors"

	"log/slog"

	"time"

	"github.com/jackc/pgx/v5"
	"horizon/applications/approval/port"
	gen "horizon/foundation/gen/identity"
	c "horizon/foundation/kernel/capability/contracts"
	"horizon/foundation/kernel/capability/gateway"
	"horizon/foundation/system/governance"
	"horizon/foundation/system/identity"
	db "horizon/internal/repository/dbgen/approvaldb"
)

type syncSignal = port.Notice
type syncRead struct {
	Target db.ApprovalSyncTargetRow
	Detail syncDetail
	Status string
}
type signalKey struct{}
type readKey struct{}

func syncResult(id, status, event, aggregate string) c.Output {
	data := map[string]any{"instanceId": id, "syncStatus": status}
	return c.Output{Data: data, Events: []c.Event{{Type: event, AggregateType: "approval_instance", AggregateID: aggregate, Payload: data}}}
}

func queueSync(ctx context.Context, q *db.Queries, tenant string, s syncSignal) error {
	payload, err := json.Marshal(map[string]string{"number": s.Number})
	if err != nil {
		return err
	}
	_, err = q.ApprovalQueueSync(ctx, db.ApprovalQueueSyncParams{TenantID: tenant, ConnectionKey: s.Connection, EventKey: s.EventKey, Payload: payload})
	return err
}

func (p Plugin) queueRefresh(ctx context.Context, tx pgx.Tx, in c.Input) (c.Output, error) {
	actor, err := syncActor(ctx, "instance.refresh", false)
	if err != nil {
		return c.Output{}, err
	}
	if !actor.Can("approval.instance.get") {
		return c.Output{}, c.Problem("forbidden")
	}
	meta, ok := gateway.CurrentInvocation(ctx)
	if !ok || meta.IdempotencyKey != in["requestId"] {
		return c.Output{}, c.Invalid("contractMismatch", "requestId", "")
	}
	q := db.New(tx)
	row, s, err := ownedInstance(ctx, q, actor, in["instanceId"].(string))
	if err != nil {
		return c.Output{}, err
	}
	if !row.ExternalNo.Valid || s.SubmissionStatus != "accepted" {
		return c.Output{}, c.Problem("conflict")
	}
	if ok, e := p.canSync(ctx, tx, row.TenantID); e != nil {
		return c.Output{}, e
	} else if !ok {
		return c.Output{}, c.Problem("unavailable")
	}
	if _, err = p.Config.ForKey(ctx, tx, row.TenantID, row.ConnectionKey); err != nil {
		return c.Output{}, c.Problem("unavailable")
	}
	event := "manual:" + meta.InvocationID
	if err = queueSync(ctx, q, row.TenantID, syncSignal{Connection: row.ConnectionKey, Number: row.ExternalNo.String, EventKey: event}); err != nil {
		return c.Output{}, err
	}
	if _, err = q.ApprovalPersistSync(ctx, db.ApprovalPersistSyncParams{TenantID: row.TenantID, ID: row.ID, Patch: []byte(`{"syncStatus":"pending"}`)}); err != nil {
		return c.Output{}, err
	}
	return syncResult(row.ID, "pending", "approval.sync.requested", row.ID), nil
}

func (p Plugin) receiveSync(ctx context.Context, tx pgx.Tx, in c.Input) (c.Output, error) {
	actor, err := p.backgroundActor(ctx, tx, "sync.receive")
	if err != nil {
		return c.Output{}, err
	}
	s, ok := ctx.Value(signalKey{}).(syncSignal)
	if !ok || s.EventKey != in["eventKey"] {
		return c.Output{}, c.Problem("forbidden")
	}
	if _, err = p.Config.ForKey(ctx, tx, actor.TenantID, s.Connection); err != nil {
		return c.Output{}, c.Problem("forbidden")
	}
	if err = queueSync(ctx, db.New(tx), actor.TenantID, s); err != nil {
		return c.Output{}, err
	}
	result := syncResult("", "pending", "approval.sync.received", s.EventKey)
	result.Events[0].AggregateType = "approval_inbox"
	return result, nil
}

func (p Plugin) applySync(ctx context.Context, tx pgx.Tx, in c.Input) (c.Output, error) {
	actor, err := p.backgroundActor(ctx, tx, "sync.apply")
	if err != nil {
		return c.Output{}, err
	}
	read, ok := ctx.Value(readKey{}).(syncRead)
	if !ok || read.Target.ID != in["instanceId"] {
		return c.Output{}, c.Problem("forbidden")
	}
	q := db.New(tx)
	row, err := q.ApprovalLockTarget(ctx, db.ApprovalLockTargetParams{TenantID: actor.TenantID, ID: read.Target.ID})
	if err != nil {
		return c.Output{}, err
	}
	// Compare against the exact version read before making the external call.
	// A concurrent refresh or a changed binding must be read again.
	if row.ExternalNo != read.Target.ExternalNo || row.ConnectionKey != read.Target.ConnectionKey || !bytes.Equal(row.Snapshot, read.Target.Snapshot) {
		return c.Output{}, c.Problem("conflict")
	}
	var prev instanceSnapshot
	if err = json.Unmarshal(row.Snapshot, &prev); err != nil {
		return c.Output{}, err
	}
	// Even identical successful reads within one second advance the revision.
	patch := map[string]any{"syncStatus": read.Status, "syncRevision": prev.SyncRevision + 1}
	result := syncResult(row.ID, read.Status, syncCompleted, row.ID)
	if read.Status == "failed" || read.Status == "denied" {
		patch["syncAttempts"] = prev.Attempts + 1
		patch["retryAt"] = time.Now().UTC().Add(time.Second * 10 << min(8, prev.Attempts))
		result.Events[0].Type = "approval.sync.failed"
	} else {
		d := read.Detail
		seen, err := observeInbox(prev, d)
		if err != nil {
			return c.Output{}, err
		}
		patch["inboxSeen"] = seen
		d.Sequence = prev.Detail.Sequence
		if prev.Detail.BusinessStatus != d.BusinessStatus {
			d.Sequence++
			meta, _ := gateway.CurrentInvocation(ctx)
			result.Events = append(result.Events, c.Event{Type: statusChanged, AggregateType: "approval_instance", AggregateID: row.ID, Payload: map[string]any{"instanceId": row.ID, "previousStatus": prev.Detail.BusinessStatus, "businessStatus": d.BusinessStatus, "sequence": d.Sequence, "correlationId": meta.CorrelationID}})
		}
		patch["detail"] = d
		patch["syncAttempts"] = 0
		patch["retryAt"] = nil
		if err = q.ApprovalFinishSync(ctx, db.ApprovalFinishSyncParams{TenantID: row.TenantID, ConnectionKey: row.ConnectionKey, Number: row.ExternalNo.String, LastID: read.Target.Pending}); err != nil {
			return c.Output{}, err
		}
	}
	data, err := json.Marshal(patch)
	if err != nil {
		return c.Output{}, err
	}
	if _, err = q.ApprovalPersistSync(ctx, db.ApprovalPersistSyncParams{ID: row.ID, TenantID: row.TenantID, Patch: data}); err != nil {
		return c.Output{}, err
	}
	return result, nil
}

func (p Plugin) reconcileSync(ctx context.Context, tx pgx.Tx, in c.Input) (c.Output, error) {
	actor, err := p.backgroundActor(ctx, tx, "sync.reconcile")
	if err != nil {
		return c.Output{}, err
	}
	q := db.New(tx)
	cursor := in["cursor"].(string)
	meta, _ := gateway.CurrentInvocation(ctx)
	if page, ok := ctx.Value(scanKey{}).(scanPage); ok {
		return page.save(ctx, q, actor.TenantID, meta.InvocationID)
	}
	for {
		rows, err := q.ApprovalCompensationTargets(ctx, db.ApprovalCompensationTargetsParams{TenantID: actor.TenantID, CursorID: cursor})
		if err != nil {
			return c.Output{}, err
		}
		if len(rows) == 0 {
			break
		}
		for _, row := range rows {
			cursor = row.ID
			if err = queueSync(ctx, q, actor.TenantID, syncSignal{Connection: row.ConnectionKey, Number: row.ExternalNo.String, EventKey: "poll:" + meta.InvocationID + ":" + row.ID}); err != nil {
				return c.Output{}, err
			}
		}
	}
	result := syncResult("", "pending", "approval.sync.scheduled", meta.InvocationID)
	result.Events[0].AggregateType = "approval_inbox"
	return result, nil
}

func invokeSync(ctx context.Context, gw *gateway.Gateway, tenant, name, key string, input c.Input) error {
	actor, err := identity.NewPrincipal(&gen.AccountRecord{ID: 0, Status: "active"}, tenant, []*gen.PermissionGrant{{Permission: name, Effect: "allow", Scope: "ALL"}})
	if err != nil {
		return err
	}
	result, err := gw.Invoke(identity.WithPrincipal(ctx, actor), gateway.Request{Name: name, Version: "1.0.0", Input: input, IdempotencyKey: key, Origin: c.OriginEvent})
	if err != nil {
		return err
	}
	if result == nil {
		return c.Problem("unavailable")
	}
	if result.Status != c.StatusSucceeded {
		return result.Problem()
	}
	return nil
}

// ReceiveNotice passes only the verified transport signal to the system action.
func (p Plugin) ReceiveNotice(ctx context.Context, gw *gateway.Gateway, tenant string, n port.Notice) error {
	return invokeSync(context.WithValue(ctx, signalKey{}, n), gw, tenant, "approval.sync.receive", n.EventKey, c.Input{"eventKey": n.EventKey})
}

func (p Plugin) syncOne(ctx context.Context, gw *gateway.Gateway, tenant, id string) error {
	target, err := db.New(p.Core.Pool).ApprovalSyncTarget(ctx, db.ApprovalSyncTargetParams{TenantID: tenant, ID: id})
	if err != nil {
		return err
	}
	if target.Pending == 0 {
		return nil
	}
	var snapshot instanceSnapshot
	if err = json.Unmarshal(target.Snapshot, &snapshot); err != nil {
		return err
	}
	read := syncRead{Target: target, Status: "failed"}
	conn, err := p.Config.ForKey(ctx, p.Core.Pool, tenant, target.ConnectionKey)
	if err == nil && conn.Revision() == snapshot.ConfigRevision {
		read.Detail, read.Status, err = conn.ReadDetail(ctx, target.ExternalNo.String, port.Expected{Participants: snapshot.ExternalParticipants, ExternalTemplateID: snapshot.ExternalTemplateID, Nodes: snapshot.Nodes}, target.ApplicantID)
		if err != nil && read.Status != "denied" {
			read.Status = "failed"
		}
	}
	token, err := governance.Token()
	if err != nil {
		return err
	}
	return invokeSync(context.WithValue(ctx, readKey{}, read), gw, tenant, "approval.sync.apply", "apply:"+token, c.Input{"instanceId": id})
}

// SyncPending reads only locally issued numbers, including notifications
// received before the external receipt. It never imports an unassociated order.
func (p Plugin) SyncPending(ctx context.Context, gw *gateway.Gateway, tenant string) error {
	if ok, e := p.canSync(ctx, p.Core.Pool, tenant); e != nil || !ok {
		return e
	}
	return p.syncPending(ctx, gw, tenant)
}

func (p Plugin) syncPending(ctx context.Context, gw *gateway.Gateway, tenant string) error {
	ids, err := db.New(p.Core.Pool).ApprovalPendingSync(ctx, tenant)
	if err != nil {
		return err
	}
	var failures []error
	for _, id := range ids {
		if err := p.syncOne(ctx, gw, tenant, id); err != nil {
			failures = append(failures, err)
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
	}
	return errors.Join(failures...)
}

// Reconcile schedules pending orders and one resumable submission window
// for the tenant. The periodic worker supplies its tick as the upper bound.
func (p Plugin) Reconcile(ctx context.Context, gw *gateway.Gateway, tenant string, now time.Time) error {
	key := "reconcile:" + now.UTC().Truncate(time.Minute).Format(time.RFC3339)
	if err := invokeSync(ctx, gw, tenant, "approval.sync.reconcile", key, c.Input{"cursor": ""}); err != nil {
		return err
	}
	return p.scanApprovals(ctx, gw, tenant, now)
}

func (p Plugin) runApprovalSync(ctx context.Context, gw *gateway.Gateway) {
	ticker := time.NewTicker(3 * time.Second)
	defer ticker.Stop()
	var next time.Time
	for {
		select {
		case <-ctx.Done():
			return
		case now := <-ticker.C:
			tenants, err := p.Config.SyncTenants(ctx)
			if err != nil {
				slog.Error("approval sync tenant lookup failed", "code", c.Code(err))
				continue
			}
			for _, tenant := range tenants {
				installed, err := p.canSync(ctx, p.Core.Pool, tenant)
				if err != nil {
					slog.Error("approval sync installation check failed", "code", c.Code(err))
					continue
				}
				if !installed {
					continue
				}
				if !now.Before(next) {
					if err := p.Reconcile(ctx, gw, tenant, now); err != nil {
						slog.Error("approval reconciliation failed", "code", c.Code(err))
					}
				}
				if err := p.syncPending(ctx, gw, tenant); err != nil {
					slog.Error("approval sync failed", "code", c.Code(err))
				}
			}
			if !now.Before(next) {
				next = now.Add(time.Minute)
			}
		}
	}
}
