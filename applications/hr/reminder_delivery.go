package hr

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
	hrport "horizon/applications/hr/port"
	c "horizon/foundation/kernel/capability/contracts"
	"horizon/foundation/kernel/capability/gateway"
	"horizon/foundation/system/governance"
	"horizon/internal/repository/dbgen"
)

func reminderEvent(id, event string, data object) c.Output {
	return c.Output{Data: data, Events: []c.Event{{Type: event, AggregateType: reminderEntity, AggregateID: id, Payload: object{"id": id}}}}
}

// The target comes from the live list and must still have a due item. A caller
// cannot turn this into an addressable messaging service by editing the ID.
func (p Plugin) claimReminder(ctx context.Context, tx pgx.Tx, in c.Input) (c.Output, error) {
	scope, err := p.authorize(ctx, reminderSendName)
	if err != nil {
		return c.Output{}, err
	}
	visible, err := p.authorize(ctx, reminderListName)
	if err != nil {
		return c.Output{}, err
	}
	scope.all = scope.all && visible.all
	recipient := integer(in, "recipient")
	listing, err := p.dailyReminders(ctx, tx, scope, recipient, true)
	if err != nil {
		return c.Output{}, err
	}
	if listing["today"] != str(in, "day") {
		return c.Output{}, c.Problem("conflict")
	}
	if listing["total"] == 0 {
		return c.Output{}, c.Problem("not_found")
	}
	var id string
	err = tx.QueryRow(ctx, `INSERT INTO hr_reminder_deliveries(tenant_id,recipient_id,actor_id,service_day,channel,state)
 VALUES ($1,$2,$3,$4::text::date,$5,'sending')
 ON CONFLICT(tenant_id,service_day,recipient_id,channel)
 DO UPDATE SET state='sending',actor_id=excluded.actor_id,invocation_id=NULL,updated_at=now()
 WHERE hr_reminder_deliveries.state='failed' RETURNING id`, scope.tenant, recipient, scope.actor, str(in, "day"), str(in, "channel")).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		return c.Output{}, c.Problem("conflict")
	}
	if err != nil {
		return c.Output{}, err
	}
	return reminderEvent(id, "hr.reminder.claimed", object{"id": id}), nil
}

func (p Plugin) receiveReminder(ctx context.Context, tx pgx.Tx, in c.Input) (c.Output, error) {
	s, err := p.authorize(ctx, reminderSendName)
	if err != nil {
		return c.Output{}, err
	}
	id, state := str(in, "id"), str(in, "state")
	tag, err := tx.Exec(ctx, `UPDATE hr_reminder_deliveries SET state=$4,invocation_id=nullif($5,''),updated_at=now()
 WHERE tenant_id=$1 AND id=$2 AND actor_id=$3 AND state='sending'`, s.tenant, id, s.actor, state, str(in, "invocationId"))
	if err != nil {
		return c.Output{}, err
	}
	if tag.RowsAffected() != 1 {
		return c.Output{}, c.Problem("conflict")
	}
	return reminderEvent(id, "hr.reminder.recorded", object{"id": id, "state": state}), nil
}

func (p Plugin) sendReminder(ctx context.Context, in c.Input) (c.Output, error) {
	scope, err := p.authorize(ctx, reminderSendName)
	if err != nil {
		return c.Output{}, err
	}
	channel, recipient, day := str(in, "channel"), integer(in, "recipient"), str(in, "day")
	if channel == "wecom" && p.ReminderMessenger == nil {
		return c.Output{}, c.Problem("unavailable")
	}
	claim, err := p.child(ctx, reminderClaimName, in)
	if err != nil {
		return c.Output{}, err
	}
	id := str(claim, "id")
	state := "submitted"
	receiptInput := c.Input{"id": id}
	if channel == "inbox" {
		var result *c.Result
		result, err = p.sendInboxReminder(ctx, scope.tenant, recipient, day, id)
		if err == nil {
			switch result.Status {
			case c.StatusAwaitingApproval:
				state = "awaiting"
				receiptInput["invocationId"] = result.InvocationID
			case c.StatusSucceeded:
			case c.StatusFailed:
				err = result.Problem()
			default:
				err = hrport.ErrReminderUncertain
			}
		}
	} else {
		err = p.ReminderMessenger.SendReminder(ctx, scope.tenant, recipient, day)
	}
	if err != nil {
		state = "failed"
		if errors.Is(err, hrport.ErrReminderUncertain) || errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
			state = "unknown"
		}
	}
	receiptInput["state"] = state
	receipt, recordError := p.child(ctx, reminderReceiptName, receiptInput)
	if recordError != nil {
		return c.Output{}, recordError
	}
	if err != nil {
		if channel == "wecom" {
			return c.Output{}, c.Problem("unavailable")
		}
		return c.Output{}, err
	}
	return reminderEvent(id, "hr.reminder.dispatched", receipt), nil
}

// Use the shared sender so the formal grant, audience and notification
// preferences are enforced. Never include names or private dates in messages.
func (p Plugin) sendInboxReminder(ctx context.Context, tenant string, recipient int64, day, id string) (*c.Result, error) {
	values, err := p.Core.ValuesWith(ctx, dbgen.New(p.Core.Pool), tenant, []string{"workspace:0", governance.TargetKey("account", recipient)})
	if err != nil {
		return nil, err
	}
	locale, err := governance.String(values["display.language"].Raw)
	if err != nil {
		return nil, err
	}
	title, body := "HR reminders · "+day, "You have personnel reminders to review. Open the reminder center in HR to see the items available to you."
	if locale == "zh-CN" {
		title, body = "人事提醒 · "+day, "您有待跟进的人事事项。请登录系统，前往「人事 → 提醒中心」查看有权办理的事项。"
	}
	return p.gateway.Invoke(ctx, gateway.Request{Name: "notification.send", Version: version, IdempotencyKey: gateway.ChildKey(ctx, "notification.send"), Input: c.Input{"targets": []any{object{"kind": "account", "id": recipient}}, "title": title, "markdown": body, "email": false, "clientKey": id}})
}
