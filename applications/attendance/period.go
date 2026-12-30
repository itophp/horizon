package attendance

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"horizon/applications/attendance/engine"
	c "horizon/foundation/kernel/capability/contracts"
	"horizon/internal/repository/dbgen"
)

// Employee and account keys are never included in a report projection.
// Keeping both prevents a later account reassignment from exposing old data.
type resultRow struct {
	Employee, Account int64
	Values            object
}
type snapshot struct {
	Reports  []acceptedMonth `json:",omitempty"`
	Results  []resultRow
	Evidence []c.Input
	Pending  int
}
type period struct {
	month, from, until, today string
	zone                      *time.Location
	id, version               int64
	state, digest             string
	saved                     snapshot
}

func (p Plugin) period(ctx context.Context, db dbgen.DBTX, s access, in c.Input) (period, error) {
	var v period
	zone, err := p.zone(ctx, db, s.tenant)
	if err != nil {
		return v, err
	}
	v.zone = zone
	v.today = time.Now().In(zone).Format(time.DateOnly)
	v.month = str(in, "month")
	if v.month == "" {
		v.month = v.today[:7]
	}
	first, err := time.Parse("2006-01", v.month)
	if err != nil || first.Year() == 0 {
		return v, c.Invalid("hrMonth", "month", "")
	}
	v.from, v.until = first.Format(time.DateOnly), first.AddDate(0, 1, -1).Format(time.DateOnly)
	err = db.QueryRow(ctx, `SELECT id,version,state,digest,snapshot FROM attendance_periods
 WHERE tenant_id=$1 AND organization_id=$2 AND month=$3 ORDER BY version DESC LIMIT 1`, s.tenant, s.org, v.month).Scan(&v.id, &v.version, &v.state, &v.digest, &v.saved)
	if errors.Is(err, pgx.ErrNoRows) {
		v.state = "open"
		err = nil
	}
	return v, err
}

func decimal(n float64) string { return strconv.FormatFloat(n, 'f', -1, 64) }

// Hours and minutes preserve the exact duration without a rounding policy.
func duration(n int) string { return fmt.Sprintf("%d:%02d", n/60, n%60) }

type staffGroup struct {
	employee int64
	kind     string
}

func summarize(days []*daily) (snapshot, error) {
	var snap snapshot
	var order []staffGroup
	groups := map[staffGroup][]*daily{}
	for _, d := range days {
		k := staffGroup{d.person.EmployeeID, d.person.PayType}
		if groups[k] == nil {
			order = append(order, k)
		}
		groups[k] = append(groups[k], d)
		ev := d.evidence()
		ev["revision"] = d.revision
		ev["stale"] = d.stale
		snap.Evidence = append(snap.Evidence, ev)
	}
	for _, key := range order {
		group := groups[key]
		person := group[0].person
		var inputs []engine.Day
		var departments []string
		for _, d := range group {
			day := d.input
			day.UnderReview = day.UnderReview || d.stale || d.pendingApproval
			inputs = append(inputs, day)
			if !slices.Contains(departments, d.person.Department) {
				departments = append(departments, d.person.Department)
			}
		}
		summary, err := engine.Summarize(inputs)
		if err != nil {
			return snapshot{}, err
		}
		snap.Pending += summary.PendingDays
		data := object{"id": strconv.Itoa(len(snap.Results) + 1), "employeeNo": person.EmployeeNo, "displayName": person.Name,
			"department": strings.Join(departments, " / "), "payType": person.PayType, "days": "", "saturdays": "", "target": "", "delta": "", "holidayWork": "",
			"hours": "", "holidayHours": "", "pending": summary.PendingDays}
		switch key.kind {
		case "monthly":
			data["days"] = decimal(summary.EffectiveDays)
			data["saturdays"] = decimal(summary.SaturdayDays)
			data["holidayWork"] = decimal(summary.HolidayWorkDays)
			if summary.SaturdayTarget != nil {
				data["target"] = decimal(*summary.SaturdayTarget)
			}
			if summary.SaturdayDelta != nil {
				delta := decimal(*summary.SaturdayDelta)
				if *summary.SaturdayDelta > 0 {
					delta = "+" + delta
				}
				data["delta"] = delta
			}
		case "hourly":
			data["hours"] = duration(summary.Minutes)
			data["holidayHours"] = duration(summary.HolidayMinutes)
		}
		snap.Results = append(snap.Results, resultRow{Employee: person.EmployeeID, Account: person.AccountID, Values: data})
	}
	return snap, nil
}

func (p Plugin) project(ctx context.Context, db dbgen.DBTX, s access, v period) (snapshot, string, error) {
	var configured bool
	if err := db.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM attendance_policies WHERE tenant_id=$1 AND organization_id=$2 AND effective_date<=$3::text::date)`, s.tenant, s.org, v.until).Scan(&configured); err != nil {
		return snapshot{}, "", err
	}
	if configured {
		reports, err := p.reports(ctx, db, s, v, 0)
		if err != nil {
			return snapshot{}, "", err
		}
		snap := freezeResults(reports)
		return snap, c.Digest(c.Input{"snapshot": snap}), nil
	}
	days, err := p.loadDays(ctx, db, s, v.from, v.until, 0, 0, v.zone)
	if err != nil {
		return snapshot{}, "", err
	}
	snap, err := summarize(days)
	if err != nil {
		return snapshot{}, "", err
	}
	return snap, c.Digest(c.Input{"snapshot": snap}), nil
}

func (p Plugin) monthList(mine bool) c.Executor {
	return func(ctx context.Context, in c.Input) (c.Output, error) {
		var s access
		var err error
		if mine {
			s, err = p.self(ctx)
		} else {
			s, err = p.authorize(ctx, "attendance.period.list")
		}
		if err != nil {
			return c.Output{}, err
		}
		v, err := p.period(ctx, p.Core.Pool, s, in)
		if err != nil {
			return c.Output{}, err
		}
		var employee int64
		if mine {
			employee, err = p.People.LinkedEmployee(ctx, p.Core.Pool, s.tenant, s.org, s.actor)
			if err != nil {
				return c.Output{}, err
			}
			if v.state != "closed" {
				v.saved = snapshot{}
			}
		} else if v.state != "closed" {
			snap, digest, err := p.project(ctx, p.Core.Pool, s, v)
			if err != nil {
				return c.Output{}, err
			}
			if v.state == "calculated" && v.digest != digest {
				v.state = "stale"
			}
			v.saved = snap
		}
		items := []object{}
		for _, row := range v.saved.Results {
			if mine && (employee == 0 || row.Employee != employee || row.Account != s.actor) {
				continue
			}
			data := maps.Clone(row.Values)
			data["id"] = strconv.Itoa(len(items) + 1)
			data["state"] = v.state
			items = append(items, data)
		}
		if mine && len(items) == 0 {
			v.state = "open"
			v.version = 0
		}
		return c.Output{Data: object{"month": v.month, "latestMonth": v.today[:7], "state": v.state, "version": v.version, "items": items}}, nil
	}
}

func (p Plugin) calculate(ctx context.Context, tx pgx.Tx, in c.Input) (c.Output, error) {
	s, err := p.writeScope(ctx, tx, "period.calculate")
	if err != nil {
		return c.Output{}, err
	}
	v, err := p.period(ctx, tx, s, in)
	if err != nil {
		return c.Output{}, err
	}
	if v.state == "closed" {
		return c.Output{}, c.Problem("conflict")
	}
	snap, digest, err := p.project(ctx, tx, s, v)
	if err != nil {
		return c.Output{}, err
	}
	var id int64
	err = tx.QueryRow(ctx, `INSERT INTO attendance_periods(tenant_id,organization_id,month,version,state,digest,snapshot,created_by)
 VALUES ($1,$2,$3,$4,'calculated',$5,$6,$7) RETURNING id`, s.tenant, s.org, v.month, v.version+1, digest, snap, s.actor).Scan(&id)
	if err != nil {
		return c.Output{}, err
	}
	return receipt(id, periodEntity, calculatedEvent), nil
}

func (p Plugin) closePeriod(ctx context.Context, tx pgx.Tx, in c.Input) (c.Output, error) {
	s, err := p.writeScope(ctx, tx, "period.close")
	if err != nil {
		return c.Output{}, err
	}
	v, err := p.period(ctx, tx, s, in)
	if err != nil {
		return c.Output{}, err
	}
	if v.state != "calculated" || v.version != integer(in, "version") {
		return c.Output{}, c.Problem("conflict")
	}
	snap, digest, err := p.project(ctx, tx, s, v)
	if err != nil {
		return c.Output{}, err
	}
	if digest != v.digest {
		return c.Output{}, c.Problem("conflict")
	}
	if v.today <= v.until || len(snap.Results) == 0 || snap.Pending != 0 {
		return c.Output{}, c.Invalid("attendancePeriod", "month", "")
	}
	tag, err := tx.Exec(ctx, `UPDATE attendance_periods SET state='closed',closed_at=now(),closed_by=$4
 WHERE tenant_id=$1 AND organization_id=$2 AND id=$3 AND state='calculated'`, s.tenant, s.org, v.id, s.actor)
	if err != nil {
		return c.Output{}, err
	}
	if tag.RowsAffected() != 1 {
		return c.Output{}, c.Problem("conflict")
	}
	return receipt(v.id, periodEntity, closedEvent), nil
}
