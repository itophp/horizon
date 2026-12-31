package hr

import (
	"context"
	"errors"
	"maps"
	"time"

	"github.com/jackc/pgx/v5"
	"horizon/applications/identity/port"
	c "horizon/foundation/kernel/capability/contracts"
	"horizon/foundation/kernel/capability/gateway"
	"horizon/foundation/system/identity"
)

type removalSlot struct{}

const removalTimeout = 45 * time.Second

func (a *removalSend) recordDelivery(err error) {
	var rejected *port.MemberDeleteError
	switch {
	case err == nil:
		a.state, a.issue = "removed", ""
	case errors.Is(err, port.ErrRemovalUncertain):
		a.state, a.issue = "unknown", "uncertain"
	case errors.As(err, &rejected):
		a.state, a.issue, a.code = "failed", "rejected", rejected.Code
		if rejected.TokenRequest {
			a.issue = "configuration"
			return
		}
		switch rejected.Code {
		case 301005:
			a.issue = "creator"
		case 60111:
			a.state, a.issue = "unknown", "notFound"
		case 48002, 60011, 60020, 301002:
			a.issue = "permission"
		}
	default:
		a.state, a.issue = "failed", "unavailable"
	}
}

// A resumed approval retains its initiating channel. Event consumers and
// private child calls must not attest to a handover or start a new removal.
func removalOperator(ctx context.Context) (gateway.InvocationContext, bool) {
	meta, ok := gateway.CurrentInvocation(ctx)
	origin := meta.Origin
	if origin == c.OriginApproval {
		origin = meta.AuthorizationOrigin()
	}
	return meta, ok && (origin == c.OriginHumanUI || origin == c.OriginAgent)
}

func (p Plugin) removeMember(ctx context.Context, in c.Input) (c.Output, error) {
	if _, ok := removalOperator(ctx); !ok {
		return c.Output{}, c.Problem("forbidden")
	}
	if in["mailboxChecked"] != true {
		return c.Output{}, c.Invalid("hrDepartureMailbox", "mailboxChecked", "")
	}
	rev, err := p.dispatchDepartureWeCom(ctx, in, integer(in, "revision"))
	if err != nil {
		return c.Output{}, err
	}
	return lifeApprovalAck(str(in, "id"), rev, "hr.departure.checked"), nil
}

// The departure is already committed. A person with HR-only permissions
// leaves a pending, separately actionable job. No event consumer sends it.
func (p Plugin) dispatchDepartureWeCom(ctx context.Context, in c.Input, rev int64) (int64, error) {
	meta, ok := removalOperator(ctx)
	if !ok || in["mailboxChecked"] != true {
		return rev, nil
	}
	if str(in, "wecomTarget") == "" {
		if meta.Capability == removeMemberName {
			return rev, c.Invalid("hrDepartureWeComChanged", "wecomTarget", "")
		}
		return rev, nil
	}
	claim, receipt := removalClaimName, removalReceiptName
	if meta.Capability == applyName {
		actor, err := identity.Current(ctx)
		if err != nil {
			return rev, err
		}
		if !actor.CanPermanent(removeMemberName) {
			return rev, nil
		}
		claim, receipt = confirmClaimName, confirmReceiptName
	}
	id := str(in, "id")
	a := &removalSend{target: str(in, "wecomTarget")}
	ctx = context.WithValue(ctx, removalSlot{}, a)
	data, err := p.child(ctx, claim, c.Input{"id": id, "revision": rev})
	if err != nil {
		return rev, err
	}
	rev = integer(data, "revision")
	// Only this invocation can carry a fresh claim across the commit.
	// Replaying a successful claim cannot repeat the external write.
	if a.state != "sending" {
		return rev, nil
	}
	sendCtx, cancel := context.WithTimeout(ctx, removalTimeout)
	a.deliver(sendCtx)
	cancel()
	receiptCtx, finish := context.WithTimeout(context.WithoutCancel(ctx), 15*time.Second)
	defer finish()
	data, err = p.child(receiptCtx, receipt, c.Input{"id": id, "revision": rev})
	if err != nil {
		return rev, err
	}
	return integer(data, "revision"), nil
}

func lockedRemoval(ctx context.Context, tx pgx.Tx, r staffChange) (removalRecord, error) {
	var j removalRecord
	if r.kind != "departure" || r.stage != "applied" || r.employeeStatus != "departed" {
		return j, c.Invalid("hrDepartureWeComChanged", "id", "")
	}
	err := tx.QueryRow(ctx, `SELECT target,state,issue,code,updated_at FROM hr_departure_wecom
 WHERE tenant_id=$1 AND change_id=$2 FOR UPDATE`, r.tenant, r.id).Scan(&j.target, &j.state, &j.issue, &j.code, &j.at)
	return j, readError(err)
}

func (p Plugin) claimRemoval(ctx context.Context, tx pgx.Tx, in c.Input) (c.Output, error) {
	a, ok := ctx.Value(removalSlot{}).(*removalSend)
	if !ok {
		return c.Output{}, c.Problem("forbidden")
	}
	r, err := p.currentChange(ctx, tx, removeMemberName, in)
	if err != nil {
		return c.Output{}, err
	}
	j, err := lockedRemoval(ctx, tx, r)
	if err != nil {
		return c.Output{}, err
	}
	if j.state != "pending" && j.state != "failed" {
		return c.Output{}, c.Invalid("hrDepartureWeComChanged", "id", "")
	}
	a.binding, err = removalTarget(ctx, tx, r.tenant, r.employeeID)
	if err != nil {
		return c.Output{}, err
	}
	a.state, a.issue = "failed", "changed"
	if a.binding.lastChange == r.id && j.target != "" && j.target == a.target && a.binding.digest(r.tenant, r.id) == j.target {
		a.issue = "configuration"
		if p.Directory != nil {
			w, lookupErr := p.Directory.RemovalForTenant(ctx, tx, r.tenant)
			if lookupErr == nil && w != nil {
				if w.CorpKey() == a.binding.corp {
					a.writer, a.state, a.issue = w, "sending", ""
				} else {
					a.issue = "changed"
				}
			}
		}
	}
	j.state, j.issue, j.code = a.state, a.issue, 0
	r.log = object{"mailboxChecked": true}
	out, err := j.save(ctx, tx, r, claimedRemovalEvent)
	a.claimTime = j.at
	return out, err
}

func (p Plugin) receiveRemoval(ctx context.Context, tx pgx.Tx, in c.Input) (c.Output, error) {
	a, ok := ctx.Value(removalSlot{}).(*removalSend)
	if !ok {
		return c.Output{}, c.Problem("forbidden")
	}
	// A parallel handover may have advanced the change revision. Lock the
	// current row and verify this exact claim instead of losing the receipt.
	r, err := p.loadChange(ctx, tx, removeMemberName, str(in, "id"), true)
	if err != nil {
		return c.Output{}, err
	}
	j, err := lockedRemoval(ctx, tx, r)
	if err != nil {
		return c.Output{}, err
	}
	if j.state != "sending" || j.target != a.target || !j.at.Equal(a.claimTime) {
		return c.Output{}, c.Problem("conflict")
	}
	j.state, j.issue, j.code = a.state, a.issue, a.code
	return j.save(ctx, tx, r, receivedRemovalEvent)
}

func (p Plugin) reconcileMember(ctx context.Context, tx pgx.Tx, in c.Input) (c.Output, error) {
	if _, ok := removalOperator(ctx); !ok {
		return c.Output{}, c.Problem("forbidden")
	}
	r, err := p.currentChange(ctx, tx, reconcileMemberName, in)
	if err != nil {
		return c.Output{}, err
	}
	j, err := lockedRemoval(ctx, tx, r)
	if err != nil {
		return c.Output{}, err
	}
	// A receipt can be lost if the process stops after the claim. Wait
	// through the bounded send and receipt window before manual recovery.
	if removalComplete(j.state) || j.state == "sending" && time.Since(j.at) < removalTimeout+15*time.Second {
		return c.Output{}, c.Invalid("hrDepartureWeComChanged", "id", "")
	}
	if str(in, "note") == "" {
		return c.Output{}, c.Invalid("required", "note", "")
	}
	decision := str(in, "decision")
	switch decision {
	case "notApplicable":
		b, err := removalTarget(ctx, tx, r.tenant, r.employeeID)
		if err != nil {
			return c.Output{}, err
		}
		if j.state != "pending" || j.target != "" || b.binding != 0 {
			return c.Output{}, c.Invalid("hrDepartureWeComChanged", "id", "")
		}
	case "retry":
		if j.state != "unknown" && j.state != "sending" {
			return c.Output{}, c.Invalid("hrDepartureWeComChanged", "id", "")
		}
		decision = "pending"
	case "verified":
	default:
		return c.Output{}, c.Problem("conflict")
	}
	r.log = object{"note": str(in, "note"), "decision": str(in, "decision")}
	j.state, j.issue, j.code = decision, "", 0
	return j.save(ctx, tx, r, reconciledRemovalEvent)
}

func (j *removalRecord) save(ctx context.Context, tx pgx.Tx, r staffChange, event string) (c.Output, error) {
	err := tx.QueryRow(ctx, `UPDATE hr_departure_wecom SET state=$3,issue=$4,code=$5,updated_at=clock_timestamp()
 WHERE tenant_id=$1 AND change_id=$2 RETURNING updated_at`, r.tenant, r.id, j.state, j.issue, j.code).Scan(&j.at)
	if err != nil {
		return c.Output{}, readError(err)
	}
	if r.log == nil {
		r.log = object{}
	}
	r.log["state"], r.log["issue"], r.log["code"], r.log["target"] = j.state, j.issue, j.code, j.target
	if removalComplete(j.state) {
		actor, err := identity.Current(ctx)
		if err != nil {
			return c.Output{}, err
		}
		previous, _ := r.tasks["wecom"].(object)
		task := maps.Clone(previous)
		if task == nil {
			task = object{}
		}
		task["key"], task["result"], task["actor"], task["at"] = "wecom", j.state, actor.Account.FullName, j.at.UTC().Format(time.RFC3339)
		r.tasks["wecom"] = task
	}
	return r.saveChange(ctx, tx, event)
}
