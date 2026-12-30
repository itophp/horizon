package attendance

import (
	"context"
	"maps"
	"slices"
	"strconv"
	"strings"
	"time"

	"horizon/applications/attendance/engine"
	c "horizon/foundation/kernel/capability/contracts"
	"horizon/internal/repository/dbgen"
)

// The accepted version contains effective results only. A new sync batch,
// rule revision or duplicate source ID cannot itself invalidate a confirmation.
type acceptedMonth struct {
	Employee, Account int64
	Month, Basis      string
	Rows              map[string]object
	Dates             map[string]string
	Summary           map[string]engine.PayMetrics
}

func (r acceptedMonth) difference(previous acceptedMonth) string {
	var changes []string
	for _, key := range []string{"monthly", "hourly", "pending"} {
		a, b := previous.Rows[key], r.Rows[key]
		if a == nil && b == nil {
			continue
		}
		for _, field := range []struct{ name, symbol string }{{"hours", "Σ"}, {"offset", "↔"}, {"net", "−"}, {"billable", "+"}, {"leave", "◷"}} {
			old, current := str(a, field.name), str(b, field.name)
			if old != current {
				changes = append(changes, field.symbol+" "+old+" → "+current)
			}
		}
	}
	dates := maps.Clone(previous.Dates)
	if dates == nil {
		dates = map[string]string{}
	}
	maps.Copy(dates, r.Dates)
	for _, date := range slices.Sorted(maps.Keys(dates)) {
		if previous.Dates[date] != r.Dates[date] {
			changes = append(changes, date)
		}
	}
	return strings.Join(changes, " / ")
}

func leaveText(m engine.MonthMetrics, labels map[string]string) string {
	var parts []string
	for _, kind := range slices.Sorted(maps.Keys(m.Leave)) {
		v := m.Leave[kind]
		item := labels[kind] + " " + duration(v.Minutes)
		if !v.MixedStandard {
			item += " = " + decimal(v.Days) + " d"
		}
		if v.RemainderMinutes > 0 && !v.MixedStandard {
			item += " + " + duration(v.RemainderMinutes)
		}
		parts = append(parts, item)
	}
	return strings.Join(parts, " / ")
}

func (g *employeeMonth) report(hired string) (acceptedMonth, error) {
	person := g.days[0].person
	month := person.Date[:7]
	t := g.totals
	r := acceptedMonth{Employee: person.EmployeeID, Account: person.AccountID, Month: month, Rows: map[string]object{}, Dates: map[string]string{}}
	labels := map[string]string{}
	departments := map[string][]string{}
	for _, d := range g.days {
		for _, l := range d.leaves {
			labels[leaveCategory(l.Label)] = l.Label
		}
		kind, dept := d.person.PayType, d.person.Department
		if !slices.Contains(departments[kind], dept) {
			departments[kind] = append(departments[kind], dept)
		}
		r.Dates[d.person.Date] = c.Digest(c.Input{"result": d.metrics, "outing": d.input.ExemptWork, "leave": d.input.Leave})
	}
	r.Summary = t.ByPayType
	status := "no"
	if t.FullAttendance {
		status = "yes"
	}
	if t.FullAttendanceReview {
		status = "review"
	}
	asOf := g.days[0].input.Date
	start, err := time.ParseInLocation(time.DateOnly, hired, asOf.Location())
	if err != nil {
		return r, err
	}
	cycle, err := engine.Anniversary(start, asOf, "")
	if err != nil && !(start.Month() == time.February && start.Day() == 29) {
		return r, err
	}
	balances := "—"
	if err == nil {
		balances = cycle.Start.Format(time.DateOnly) + " – " + cycle.End.AddDate(0, 0, -1).Format(time.DateOnly)
	}
	for kind, p := range t.ByPayType {
		row := object{"month": month, "employeeNo": person.EmployeeNo, "displayName": person.Name,
			"department": strings.Join(departments[kind], " / "), "payType": kind, "days": "", "target": "", "saturdays": "", "hours": duration(p.ActualMinutes),
			"normal": duration(p.NormalMinutes), "extra": duration(p.ExtraMinutes), "leave": leaveText(t, labels), "personal": duration(p.PersonalMinutes),
			"offset": duration(p.OffsetMinutes), "net": duration(p.NetPersonalMinutes), "remaining": duration(p.RemainingMinutes), "billable": "",
			"ruleName": ruleNames(g, kind), "fullAttendance": status, "balances": balances}
		if kind == "monthly" {
			row["days"] = decimal(p.EffectiveDays)
			row["target"] = duration(t.SaturdayTargetMinutes)
			row["saturdays"] = duration(t.SaturdayMinutes)
			row["billable"] = duration(p.PayableMinutes)
		}
		r.Rows[kind] = row
	}
	r.Basis = c.Digest(c.Input{"account": r.Account, "employee": r.Employee, "month": month, "dates": r.Dates, "totals": t.ByPayType})
	return r, nil
}

func (p Plugin) reports(ctx context.Context, db dbgen.DBTX, s access, v period, account int64) ([]acceptedMonth, error) {
	_, groups, err := p.workResults(ctx, db, s, query{from: v.from, until: v.until, zone: v.zone}, account, 0)
	if err != nil || len(groups) == 0 {
		return nil, err
	}
	rows, err := db.Query(ctx, `SELECT id,actual_date::text FROM hr_employees WHERE tenant_id=$1 AND organization_id=$2 AND actual_date IS NOT NULL AND ($3::bigint=0 OR account_id=$3)`, s.tenant, s.org, account)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	hired := map[int64]string{}
	for rows.Next() {
		var id int64
		var start string
		if err = rows.Scan(&id, &start); err != nil {
			return nil, err
		}
		hired[id] = start
	}
	if err = rows.Err(); err != nil {
		return nil, err
	}
	results := make([]acceptedMonth, 0, len(groups))
	for _, g := range groups {
		r, err := g.report(hired[g.days[0].person.EmployeeID])
		if err != nil {
			return nil, err
		}
		results = append(results, r)
	}
	return results, nil
}

// Retain the original settlement row shape for already installed readers.
// New readers use the immutable report to show post-close adjustments.
func freezeResults(reports []acceptedMonth) snapshot {
	snap := snapshot{Reports: reports}
	for _, r := range reports {
		for _, kind := range slices.Sorted(maps.Keys(r.Rows)) {
			row := r.Rows[kind]
			summary := r.Summary[kind]
			values := object{"id": strconv.Itoa(len(snap.Results) + 1), "employeeNo": row["employeeNo"], "displayName": row["displayName"], "department": row["department"], "payType": kind, "days": row["days"], "hours": row["hours"], "pending": summary.PendingDays, "saturdays": "", "target": "", "delta": "", "holidayWork": "", "holidayHours": duration(summary.HolidayMinutes)}
			snap.Pending += summary.PendingDays
			snap.Results = append(snap.Results, resultRow{Employee: r.Employee, Account: r.Account, Values: values})
		}
	}
	return snap
}

func previousResults(ctx context.Context, db dbgen.DBTX, s access, v period, account int64) (map[int64]acceptedMonth, error) {
	saved := map[int64]acceptedMonth{}
	if v.state == "closed" {
		for _, r := range v.saved.Reports {
			if account == 0 || account == r.Account {
				saved[r.Employee] = r
			}
		}
		// Pinned 1.0.0 settlements predate employee confirmations. Carry
		// forward their recorded values without manufacturing a new basis.
		if len(v.saved.Reports) == 0 {
			for _, item := range v.saved.Results {
				if account != 0 && account != item.Account {
					continue
				}
				r := saved[item.Employee]
				if r.Rows == nil {
					r = acceptedMonth{Employee: item.Employee, Account: item.Account, Month: v.month, Rows: map[string]object{}}
				}
				row := object{"month": v.month, "balances": "", "normal": "", "extra": "", "leave": "", "personal": "", "offset": "", "net": "", "remaining": "", "billable": "", "fullAttendance": "review", "ruleName": ""}
				for _, key := range []string{"displayName", "employeeNo", "department", "payType", "days", "hours", "target", "saturdays"} {
					row[key] = str(item.Values, key)
				}
				r.Rows[str(item.Values, "payType")] = row
				saved[item.Employee] = r
			}
		}
		return saved, nil
	}
	rows, err := db.Query(ctx, `SELECT DISTINCT ON (a.employee_id) a.result
 FROM attendance_confirmations a JOIN hr_employees e ON e.tenant_id=a.tenant_id AND e.organization_id=a.organization_id AND e.id=a.employee_id AND e.account_id=a.created_by
 WHERE a.tenant_id=$1 AND a.organization_id=$2 AND a.month=$3 AND ($4::bigint=0 OR a.created_by=$4)
 ORDER BY a.employee_id,a.id DESC`, s.tenant, s.org, v.month, account)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var r acceptedMonth
		if err = rows.Scan(&r); err != nil {
			return nil, err
		}
		saved[r.Employee] = r
	}
	return saved, rows.Err()
}

func (p Plugin) resultMonth(own bool) c.Executor {
	return func(ctx context.Context, in c.Input) (c.Output, error) {
		s, account, err := p.resultAccess(ctx, own, "report")
		if err != nil {
			return c.Output{}, err
		}
		v, err := p.period(ctx, p.Core.Pool, s, in)
		if err != nil {
			return c.Output{}, err
		}
		reports, err := p.reports(ctx, p.Core.Pool, s, v, account)
		if err != nil {
			return c.Output{}, err
		}
		previous, err := previousResults(ctx, p.Core.Pool, s, v, account)
		if err != nil {
			return c.Output{}, err
		}
		items := []object{}
		for _, r := range reports {
			state, diff := "pending", ""
			old, accepted := previous[r.Employee]
			if accepted && old.Account == r.Account {
				state = "confirmed"
				if old.Basis != "" && r.Basis != old.Basis {
					state = "changed"
					diff = r.difference(old)
				}
				if v.state == "closed" {
					r = old
				}
			}
			if v.state == "closed" {
				state = "closed"
			}
			for _, kind := range slices.Sorted(maps.Keys(r.Rows)) {
				row := maps.Clone(r.Rows[kind])
				row["basis"], row["confirmation"], row["difference"] = r.Basis, state, diff
				row["id"] = strconv.Itoa(len(items) + 1)
				items = append(items, row)
			}
		}
		return c.Output{Data: object{"month": v.month, "latestMonth": v.today[:7], "items": items}}, nil
	}
}
