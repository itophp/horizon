package attendance

import (
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"horizon/applications/attendance/engine"
	c "horizon/foundation/kernel/capability/contracts"
	"horizon/internal/repository/dbgen"
)

type employeeMonth struct {
	days   []*workDay
	totals engine.MonthMetrics
}

func (p Plugin) resultAccess(ctx context.Context, own bool, action string) (access, int64, error) {
	if own {
		s, err := p.self(ctx)
		return s, s.actor, err
	}
	s, err := p.authorize(ctx, "attendance."+action+".list")
	return s, 0, err
}

func monthWindow(first, last string, zone *time.Location) (time.Time, time.Time, error) {
	begin, err := time.ParseInLocation(time.DateOnly, first, zone)
	if err != nil {
		return time.Time{}, time.Time{}, err
	}
	end, err := time.ParseInLocation(time.DateOnly, last, zone)
	if err != nil {
		return time.Time{}, time.Time{}, err
	}
	return begin.AddDate(0, 0, 1-begin.Day()), end.AddDate(0, 0, 1-end.Day()).AddDate(0, 1, -1), nil
}

func splitAt(rule engine.WorkRule) int {
	switch len(rule.Windows) {
	case 0:
		return 0
	case 1:
		w := rule.Windows[0]
		if w.End > w.Start {
			return (w.End + w.Start) / 2
		}
		return (w.Start + (1440+w.End-w.Start)/2) % 1440
	}
	return rule.Windows[0].End
}

// Each selected employee is settled over whole months, before display
// filtering and pagination. A page boundary cannot change a Saturday quota.
func (p Plugin) workResults(ctx context.Context, db dbgen.DBTX, s access, q query, account, employee int64) ([]*workDay, []*employeeMonth, error) {
	if q.from > q.until {
		return nil, nil, nil
	}
	begin, end, err := monthWindow(q.from, q.until, q.zone)
	if err != nil {
		return nil, nil, err
	}
	from, until := begin.Format(time.DateOnly), end.Format(time.DateOnly)
	people, err := p.People.Days(ctx, db, s.tenant, s.org, from, until, account, employee)
	if err != nil || len(people) == 0 {
		return nil, nil, err
	}
	calendar, err := policies(ctx, db, s, from, until)
	if err != nil {
		return nil, nil, err
	}
	coverage, err := coverageForDates(ctx, db, s, from, until)
	if err != nil {
		return nil, nil, err
	}
	rules, err := effectivePolicies(ctx, db, s, people)
	if err != nil {
		return nil, nil, err
	}
	var ids []int64
	seen := map[int64]bool{}
	accounts := map[int64]int64{}
	for _, v := range people {
		if !seen[v.EmployeeID] {
			ids = append(ids, v.EmployeeID)
			seen[v.EmployeeID] = true
		}
		if v.AccountID > 0 {
			accounts[v.AccountID] = v.EmployeeID
		}
	}
	evidence, err := workEvidence(ctx, db, s, begin.AddDate(0, 0, -1).Format(time.DateOnly), end.AddDate(0, 0, 1).Format(time.DateOnly), q.zone, accounts, ids)
	if err != nil {
		return nil, nil, err
	}
	groups := map[dayKey]*employeeMonth{}
	var days []*workDay
	var months []*employeeMonth
	byID := map[int64]engine.WorkRule{}
	for _, v := range people {
		date, err := time.ParseInLocation(time.DateOnly, v.Date, q.zone)
		if err != nil {
			return nil, nil, err
		}
		cal := calendar[[2]string{v.Date, v.PayType}]
		policy, ok := rules[dayKey{v.EmployeeID, v.Date}]
		rule, exists := byID[policy.ID]
		if ok && !exists {
			rule, err = policy.timing()
			if err != nil {
				return nil, nil, err
			}
			byID[policy.ID] = rule
		}
		in := engine.WorkInput{Day: engine.Day{Date: date, PayType: v.PayType, SplitMinute: splitAt(rule), Holiday: optionalPeriod(cal.holiday), Ready: ok && (coverage[v.Date] || cal.coverageID > 0)}, Rule: rule, Makeup: cal.holiday == "makeup"}
		if in.SplitMinute == 0 && (in.Holiday == "am" || in.Holiday == "pm") {
			in.Ready = false
			in.Rule = engine.WorkRule{}
		}
		d := &workDay{person: v, input: in, policy: policy}
		if err = d.attach(evidence); err != nil {
			return nil, nil, err
		}
		d.metrics, err = engine.Measure(d.input)
		if err != nil {
			return nil, nil, err
		}
		days = append(days, d)
		k := dayKey{v.EmployeeID, v.Date[:7]}
		if groups[k] == nil {
			groups[k] = &employeeMonth{}
			months = append(months, groups[k])
		}
		groups[k].days = append(groups[k].days, d)
	}
	for _, g := range months {
		metrics := make([]engine.DayMetrics, len(g.days))
		for i, d := range g.days {
			metrics[i] = d.metrics
		}
		g.totals, err = engine.Settle(metrics)
		if err != nil {
			return nil, nil, err
		}
		byDate := make(map[time.Time]engine.DayMetrics, len(g.days))
		for _, v := range g.totals.Days {
			byDate[v.Date] = v
		}
		for _, d := range g.days {
			d.metrics = byDate[d.input.Date]
		}
	}
	return days, months, nil
}

func intervals(spans []engine.Span) string {
	var result []string
	for _, v := range spans {
		layout := "15:04"
		if v.Start.YearDay() != v.End.YearDay() {
			layout = "01-02 15:04"
		}
		result = append(result, v.Start.Format("15:04")+"–"+v.End.Format(layout))
	}
	return strings.Join(result, " / ")
}
func (d *workDay) dayRow(own bool, today string) object {
	p, m := d.person, d.metrics
	if m.Issue == "clear" {
		switch {
		case m.LateCount > 0:
			m.Issue = "late"
			m.Remind = true
		case m.EarlyCount > 0:
			m.Issue = "early"
			m.Remind = true
		}
	}
	if p.Date >= today {
		m.Issue = "not_due"
		m.Remind = false
	}
	var leave []string
	for i, v := range d.leaves {
		leave = append(leave, v.Label+" "+intervals([]engine.Span{d.input.Leave[i].Span}))
	}
	row := object{"employeeNo": p.EmployeeNo, "displayName": p.Name, "department": p.Department, "date": p.Date, "payType": p.PayType,
		"lateDuration": fmt.Sprintf("%d:%02d", m.LateSeconds/60, m.LateSeconds%60), "earlyDuration": fmt.Sprintf("%d:%02d", m.EarlySeconds/60, m.EarlySeconds%60),
		"reviewHours": duration(m.ReviewMinutes), "offset": duration(m.OffsetMinutes), "usedExtra": duration(m.UsedExtraMinutes),
		"punches": strings.Join(d.cards, " / "), "corrections": strings.Join(d.corrections, " / "), "workIntervals": intervals(m.Segments), "actual": duration(m.ActualMinutes), "normal": duration(m.NormalMinutes), "extra": duration(m.ExtraMinutes),
		"leave": strings.Join(leave, " / "), "outing": intervals(d.input.ExemptWork), "ruleName": d.policy.Name, "issue": m.Issue, "remind": m.Remind}
	if !own {
		row["employeeId"] = p.EmployeeID
		row["returnable"] = len(d.leaves) > 0 && p.Date <= today
		row["leaveBasis"] = d.leaveBasis()
	}
	return row
}

func (p Plugin) resultDays(own bool) c.Executor {
	return func(ctx context.Context, in c.Input) (c.Output, error) {
		s, account, err := p.resultAccess(ctx, own, "day")
		if err != nil {
			return c.Output{}, err
		}
		q, err := p.query(ctx, s, in)
		if err != nil {
			return c.Output{}, err
		}
		if err = q.dayWindow(); err != nil {
			return c.Output{}, err
		}
		days, _, err := p.workResults(ctx, p.Core.Pool, s, q, account, 0)
		if err != nil {
			return c.Output{}, err
		}
		today := time.Now().In(q.zone).Format(time.DateOnly)
		rows := []object{}
		for _, d := range days {
			if d.person.Date >= q.from && d.person.Date <= q.until && q.matches(d.person) {
				row := d.dayRow(own, today)
				row["id"] = strconv.Itoa(len(rows) + 1)
				rows = append(rows, row)
			}
		}
		return q.output(rows), nil
	}
}

func ruleNames(g *employeeMonth, pay string) string {
	var names []string
	for _, day := range g.days {
		if day.person.PayType == pay && day.policy.Name != "" && !slices.Contains(names, day.policy.Name) {
			names = append(names, day.policy.Name)
		}
	}
	return strings.Join(names, " / ")
}
