package digitalemployees

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
	"horizon/foundation/ai/configuration"
	"horizon/foundation/kernel/capability/contracts"
	"horizon/foundation/kernel/capability/gateway"
	"horizon/foundation/system/governance"
	"horizon/foundation/system/identity"
	"horizon/internal/repository/dbgen"
	db "horizon/internal/repository/dbgen/digitalemployeedb"
)

func trialPrincipal(ctx context.Context, name string) (*identity.Principal, error) {
	p, err := identity.Current(ctx)
	if err != nil {
		return nil, contracts.Problem("unauthenticated")
	}
	meta, ok := gateway.CurrentInvocation(ctx)
	if !ok || meta.Capability != name || meta.ModelContext {
		return nil, contracts.Problem("forbidden")
	}
	if name == reviewDue || name == autoFile || name == advance {
		if p.Account.ID != 0 || meta.Origin != contracts.OriginEvent {
			return nil, contracts.Problem("forbidden")
		}
	} else if meta.Origin != contracts.OriginHumanUI || p.Account.ID == 0 || p.MachineCredentialID() != "" || !p.Can(name) {
		return nil, contracts.Problem("forbidden")
	}
	return p, nil
}

type command struct {
	ID, EmployeeID, Revision                          int64
	ApprovalID, TargetDutyID                          int64
	Note                                              string
	Name, Role, Owner, Scope                          string
	Source, Goal, Criteria, AgentRef                  string
	EventKey, ObjectRef, Sample, ObservedAt, ReviewAt string
}

func publicError(err error) error {
	if errors.Is(err, pgx.ErrNoRows) {
		return contracts.Problem("not_found")
	}
	var pg *pgconn.PgError
	if errors.As(err, &pg) && pg.Code == "23505" {
		return contracts.Problem("conflict")
	}
	return governance.PublicError(err)
}

func write(ctx context.Context, tx pgx.Tx, d contracts.Definition, in contracts.Input) (contracts.Output, error) {
	principal, err := trialPrincipal(ctx, d.Name)
	if err != nil {
		return contracts.Output{}, err
	}
	tenant := principal.TenantID
	var c command
	if err = contracts.Bind(in, &c); err != nil {
		return contracts.Output{}, err
	}
	for _, field := range d.Input.Required {
		if s, ok := in[field].(string); ok && strings.TrimSpace(s) == "" {
			return contracts.Output{}, contracts.Invalid("required", field, "")
		}
	}
	q := db.New(tx)
	var id int64
	changed := true
	event := d.SuccessEvents[0]
	switch d.Name {
	case prefix + "employee.create":
		id, err = q.CreateEmployee(ctx, db.CreateEmployeeParams{TenantID: tenant, Name: c.Name, Role: c.Role, Owner: c.Owner, Scope: c.Scope})
	case prefix + "employee.update":
		id, err = q.UpdateEmployee(ctx, db.UpdateEmployeeParams{TenantID: tenant, ID: c.ID, Name: c.Name, Role: c.Role, Owner: c.Owner, Scope: c.Scope, Revision: c.Revision})
		if errors.Is(err, pgx.ErrNoRows) {
			err = contracts.Problem("conflict")
		}
	case prefix + "duty.publish":
		// Serialize version allocation for this employee, including the first publish.
		if _, err = q.LockEmployee(ctx, db.LockEmployeeParams{TenantID: tenant, ID: c.EmployeeID}); err != nil {
			break
		}
		ref := strings.TrimSpace(c.AgentRef)
		if err = checkReference(ctx, tx, tenant, ref); err != nil {
			break
		}
		id, err = q.PublishDuty(ctx, db.PublishDutyParams{TenantID: tenant, EmployeeID: c.EmployeeID, Source: c.Source, Goal: c.Goal, Criteria: c.Criteria, AgentRef: ref})
	case prefix + "duty.enable", prefix + "duty.pause":
		var duty db.LockDutyRow
		if duty, err = q.LockDuty(ctx, db.LockDutyParams{TenantID: tenant, ID: c.ID}); err != nil {
			break
		}
		enable := d.Name == prefix+"duty.enable"
		if duty.Enabled == enable {
			err = contracts.Problem("conflict")
			break
		}
		if enable {
			if err = checkReference(ctx, tx, tenant, duty.AgentRef); err != nil {
				break
			}
		}
		id, err = q.SetDutyEnabled(ctx, db.SetDutyEnabledParams{TenantID: tenant, ID: c.ID, Enabled: enable})
		if err == nil && !enable {
			err = q.InvalidateQueue(ctx, db.InvalidateQueueParams{TenantID: tenant, DutyID: c.ID})
		}
	case prefix + "signal.receive":
		id, changed, err = receive(ctx, q, tenant, c)
	case reviewDue:
		// Lock the trigger before the item, just like receive. A superseded or
		// paused observation is a stale discovery, not a new review.
		if _, err = q.LockDueDuty(ctx, db.LockDueDutyParams{TenantID: tenant, ID: c.ID}); err == nil {
			id, err = q.ReviewDue(ctx, db.ReviewDueParams{TenantID: tenant, ID: c.ID, EventKey: c.EventKey})
		}
		if errors.Is(err, pgx.ErrNoRows) {
			id, changed, err = c.ID, false, nil
		}
	default:
		id, event, err = handleTrial(ctx, q, tenant, principal.Account.ID, d, c)
	}
	if err != nil {
		return contracts.Output{}, publicError(err)
	}
	out := contracts.Output{Data: map[string]any{"id": id}}
	// The Gateway requires one event for every successful mutation. Record
	// the duplicate or skipped attempt without replaying the business event.
	if !changed {
		event = d.SuccessEvents[1]
	}
	out.Events = []contracts.Event{{Type: event, AggregateType: d.Entity, AggregateID: strconv.FormatInt(id, 10), Payload: map[string]any{"id": id}}}
	return out, nil
}

// References are for traceability only. There is no agent execution or binding change.
func checkReference(ctx context.Context, tx pgx.Tx, tenant, ref string) error {
	if ref == "" {
		return nil
	}
	return configuration.ValidateAgentReferences(ctx, dbgen.New(tx), tenant, []string{ref})
}

// Runtime's datetime input supplies a wall clock explicitly labelled UTC+08:00.
// Offset-bearing API values retain their instant. Match PostgreSQL microsecond precision.
func instant(raw, field string) (pgtype.Timestamptz, error) {
	t, err := time.Parse(time.RFC3339Nano, raw)
	if err != nil {
		wall := time.FixedZone("UTC+08:00", 8*3600)
		if len(raw) == 16 {
			raw += ":00"
		}
		t, err = time.ParseInLocation("2006-01-02T15:04:05", raw, wall)
	}
	if err != nil {
		return pgtype.Timestamptz{}, contracts.Invalid("format", field, "date-time")
	}
	return pgtype.Timestamptz{Time: t.UTC().Truncate(time.Microsecond), Valid: true}, nil
}

func receive(ctx context.Context, q *db.Queries, tenant string, c command) (int64, bool, error) {
	duty, err := q.LockDuty(ctx, db.LockDutyParams{TenantID: tenant, ID: c.ID})
	if err != nil {
		return 0, false, err
	}
	if !duty.Enabled {
		return 0, false, contracts.Problem("conflict")
	}
	proposal, err := assess(duty.Source, c.Sample)
	if err != nil {
		return 0, false, contracts.Invalid("enum", "sample", duty.Source)
	}
	at, err := instant(c.ObservedAt, "observedAt")
	if err != nil {
		return 0, false, err
	}
	var next pgtype.Timestamptz
	if duty.Source == "order" && proposal.Action != "check_complete" {
		if c.ReviewAt == "" {
			return 0, false, contracts.Invalid("required", "reviewAt", "")
		}
		if next, err = instant(c.ReviewAt, "reviewAt"); err != nil {
			return 0, false, err
		}
		if next.Time.Before(at.Time) {
			return 0, false, contracts.Invalid("digitalEmployeeReviewTime", "reviewAt", "")
		}
	} else if duty.Source == "mail" && c.ReviewAt != "" {
		return 0, false, contracts.Invalid("contractMismatch", "reviewAt", "")
	}
	prior, err := q.PriorSignal(ctx, db.PriorSignalParams{TenantID: tenant, DutyID: duty.ID, EventKey: c.EventKey})
	if err == nil {
		if prior.ObjectRef != c.ObjectRef || prior.Sample != c.Sample || !prior.ObservedAt.Time.Equal(at.Time) || prior.ReviewAt.Valid != next.Valid || !prior.ReviewAt.Time.Equal(next.Time) {
			return 0, false, contracts.Problem("conflict")
		}
		return prior.ItemID, false, nil
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return 0, false, err
	}
	current, err := q.CurrentItem(ctx, db.CurrentItemParams{TenantID: tenant, DutyID: duty.ID, ObjectRef: c.ObjectRef})
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return 0, false, err
	}
	id := current.ID
	var gap pgtype.Int8
	if err == nil && !at.Time.After(current.ObservedAt.Time) {
		// Equal timestamps cannot prove a newer snapshot. Keep the observation
		// in history without moving the live checkpoint backwards.
		proposal = Finding{Action: "ignore", Reason: "late"}
	} else {
		if proposal.Gap != nil {
			gap = pgtype.Int8{Int64: *proposal.Gap, Valid: true}
		}
		id, err = q.SaveItem(ctx, db.SaveItemParams{TenantID: tenant, DutyID: duty.ID, ObjectRef: c.ObjectRef, EventKey: c.EventKey,
			Sample: c.Sample, ObservedAt: at, ReviewAt: next, Action: proposal.Action, Reason: proposal.Reason, Gap: gap})
		if err != nil {
			return 0, false, err
		}
		if err = planTrialTasks(ctx, q, tenant, duty.ID, id, c.Sample); err != nil {
			return 0, false, err
		}
	}
	err = q.RecordSignal(ctx, db.RecordSignalParams{TenantID: tenant, DutyID: duty.ID, ItemID: id, ObjectRef: c.ObjectRef, EventKey: c.EventKey,
		Sample: c.Sample, ObservedAt: at, ReviewAt: next, Action: proposal.Action, Reason: proposal.Reason, Gap: gap})
	return id, true, err
}
