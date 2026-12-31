package attendance

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"github.com/jackc/pgx/v5"
	"horizon/foundation/ai/harness"
	c "horizon/foundation/kernel/capability/contracts"
	"horizon/foundation/kernel/capability/gateway"
	"horizon/foundation/runtime/app"
	"horizon/foundation/system/governance"
	"horizon/foundation/system/identity"
)

func (p Plugin) Workers() []app.Worker {
	if p.Core == nil || p.Core.Pool == nil {
		return nil
	}
	return []app.Worker{func(ctx context.Context, gw *gateway.Gateway, _ *harness.Service) {
		ticker := time.NewTicker(time.Minute)
		defer ticker.Stop()
		for {
			if err := p.SyncDueHRM(ctx, gw, time.Now()); err != nil && ctx.Err() == nil {
				slog.Error("attendance schedule scan failed", "code", c.Code(err))
			}
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
			}
		}
	}}
}

// SyncDueHRM scans enabled workspace settings. Never hold a connection across
// the Gateway call, even when only one tenant is configured.
func (p Plugin) SyncDueHRM(ctx context.Context, gw *gateway.Gateway, now time.Time) error {
	zone, err := time.LoadLocation("Asia/Shanghai")
	if err != nil {
		return err
	}
	now = now.In(zone)
	rows, err := p.Core.Pool.Query(ctx, `SELECT tenant_id FROM gov_values
 WHERE scope_key='workspace:0' AND config_key='attendance.hrmScheduleEnabled' AND value_json='true'::jsonb ORDER BY tenant_id`)
	if err != nil {
		return err
	}
	tenants, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return err
	}
	var failures []error
	for _, tenant := range tenants {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if err = p.syncScheduledHRM(ctx, gw, tenant, now); err != nil {
			reason := c.Code(err)
			if issue := c.IssueOf(err); issue != nil {
				reason = issue.Reason
			}
			slog.Error("attendance HRM schedule failed", "tenant", tenant, "reason", reason)
			failures = append(failures, err)
		}
	}
	return errors.Join(failures...)
}

func scheduleWindow(due time.Time, workspace *time.Location, days int64) (c.Input, error) {
	local := due.In(workspace)
	today := time.Date(local.Year(), local.Month(), local.Day(), 0, 0, 0, 0, workspace)
	first := today.AddDate(0, 0, -int(days))
	if days < 1 || first.Year() < 1 {
		return nil, c.Invalid("attendanceHRMSchedule", "", "")
	}
	return c.Input{"from": first.Format(time.DateOnly), "until": today.AddDate(0, 0, -1).Format(time.DateOnly)}, nil
}

func (p Plugin) syncScheduledHRM(ctx context.Context, gw *gateway.Gateway, tenant string, now time.Time) error {
	settings, err := p.Core.Values(ctx, tenant, []string{"workspace:0"})
	if err != nil {
		return err
	}
	enabled, err := governance.Bool(settings["attendance.hrmScheduleEnabled"].Raw)
	if err != nil || !enabled {
		return err
	}
	clock, err := governance.String(settings["attendance.hrmScheduleTime"].Raw)
	if err != nil {
		return err
	}
	at, err := time.Parse("15:04", clock)
	if err != nil || at.Format("15:04") != clock {
		return c.Invalid("attendanceHRMSchedule", "", "")
	}
	if now.Format("15:04") != clock {
		return nil
	}
	days, err := governance.Number(settings["attendance.hrmLookbackDays"].Raw)
	if err != nil {
		return err
	}
	workspace, err := p.location(ctx, tenant)
	if err != nil {
		return err
	}
	input, err := scheduleWindow(now, workspace, days)
	if err != nil {
		return err
	}
	// Tenant admin authority is derived from active IAM roles. The historical
	// is_admin flag on the placement is not authoritative.
	rows, err := p.Core.Pool.Query(ctx, `SELECT account_id FROM iam_active_account_subjects
 WHERE tenant_id=$1 AND username='admin'`, tenant)
	if err != nil {
		return err
	}
	accountID, err := pgx.CollectExactlyOneRow(rows, pgx.RowTo[int64])
	if errors.Is(err, pgx.ErrNoRows) || errors.Is(err, pgx.ErrTooManyRows) {
		return c.Problem("forbidden")
	}
	if err != nil {
		return err
	}
	actor, err := p.Core.Identity.PrincipalForBoundTask(ctx, tenant, accountID, "")
	if err != nil {
		return err
	}
	if !actor.Account.IsAdmin || actor.Account.Username != "admin" {
		return c.Problem("forbidden")
	}
	key := c.Digest(c.Input{"tenant": tenant, "source": hrmSyncName, "due": now.Truncate(time.Minute).UTC().Format(time.RFC3339)})
	result, err := gw.Invoke(identity.WithPrincipal(ctx, actor), gateway.Request{Name: hrmSyncName, Version: version, Origin: c.OriginEvent, Input: input, IdempotencyKey: key})
	if err != nil {
		return err
	}
	if result.Status != c.StatusSucceeded {
		return result.Problem()
	}
	return nil
}
