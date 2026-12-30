package attendance

import (
	"context"
	"slices"
	"time"

	approval "horizon/applications/approval/port"
	"horizon/applications/approval/routing"
	"horizon/applications/attendance/engine"
	"horizon/applications/attendance/port"
	c "horizon/foundation/kernel/capability/contracts"
	"horizon/internal/repository/dbgen"
)

type effectiveLeave struct {
	Key, Label string
	Start, End time.Time
}

type workDay struct {
	person             port.Posting
	policy             schedulePolicy
	input              engine.WorkInput
	metrics            engine.DayMetrics
	cards, corrections []string
	leaves             []effectiveLeave
}

type attendanceEvidence struct {
	cards   map[dayKey][]engine.Card
	changes map[dayKey][]engine.Card
	returns map[string]time.Time
	ranges  map[int64][]approvedRange
}

type approvedRange struct {
	engine.Span
	key, kind, label string
	activeDates      map[string]bool
	consecutiveFrom  time.Time
}

func midnight(at time.Time) time.Time {
	y, m, d := at.Date()
	return time.Date(y, m, d, 0, 0, 0, 0, at.Location())
}

// Adjacent approved outings share a civil-day counter across document and
// month boundaries. Only the intersection with each real work window counts.
func connectOutings(items []approvedRange) {
	slices.SortStableFunc(items, func(a, b approvedRange) int { return a.Start.Compare(b.Start) })
	var first, through time.Time
	for i, r := range items {
		if r.kind != "out" {
			continue
		}
		start := midnight(r.Start)
		if through.IsZero() || start.After(through) {
			first = start
		}
		items[i].consecutiveFrom = first
		next := midnight(r.End.Add(-time.Nanosecond)).AddDate(0, 0, 1)
		if next.After(through) {
			through = next
		}
	}
}

func (e *attendanceEvidence) addFact(f approval.AttendanceFact, id int64, zone *time.Location) error {
	if f.Status != "approved" {
		return nil
	}
	start, err := time.ParseInLocation(routing.DateTimeLayout, f.Begin, zone)
	if err != nil {
		return err
	}
	if f.Kind == "punch" {
		k := dayKey{id, start.Format(time.DateOnly)}
		e.changes[k] = append(e.changes[k], engine.Card{At: start, Direction: f.Direction})
		return nil
	}
	end, err := time.ParseInLocation(routing.DateTimeLayout, f.End, zone)
	if err != nil {
		return err
	}
	if f.Unit == "day" {
		end = end.Add(12 * time.Hour)
	}
	key := c.Digest(c.Input{"employee": id, "instance": f.Instance, "field": f.Field})
	if at, ok := e.returns[key]; ok && at.Before(end) {
		end = at.In(zone)
	}
	if end.After(start) {
		r := approvedRange{Span: engine.Span{Start: start, End: end}, kind: f.Kind, key: key, label: f.LeaveLabel}
		if len(f.Days) > 0 {
			r.activeDates = make(map[string]bool, len(f.Days))
			for _, day := range f.Days {
				r.activeDates[day.Date] = day.Seconds > 0
			}
		}
		e.ranges[id] = append(e.ranges[id], r)
	}
	return nil
}

func workEvidence(ctx context.Context, db dbgen.DBTX, s access, from, until string, zone *time.Location, accounts map[int64]int64, ids []int64) (attendanceEvidence, error) {
	e := attendanceEvidence{cards: map[dayKey][]engine.Card{}, changes: map[dayKey][]engine.Card{}, returns: map[string]time.Time{}, ranges: map[int64][]approvedRange{}}
	err := readPunches(ctx, db, s, from, until, zone, ids, func(v rawPunch) {
		k := dayKey{v.employee, v.at.Format(time.DateOnly)}
		e.cards[k] = append(e.cards[k], engine.Card{At: v.at, Direction: v.direction})
	})
	if err != nil {
		return e, err
	}
	rows, err := db.Query(ctx, `SELECT source_key,min(end_time) FROM attendance_leave_returns
 WHERE tenant_id=$1 AND organization_id=$2 AND employee_id=ANY($3::bigint[]) GROUP BY source_key`, s.tenant, s.org, ids)
	if err != nil {
		return e, err
	}
	defer rows.Close()
	for rows.Next() {
		var key string
		var end time.Time
		if err = rows.Scan(&key, &end); err != nil {
			return e, err
		}
		e.returns[key] = end
	}
	if err = rows.Err(); err != nil {
		return e, err
	}
	var linked []int64
	for k := range accounts {
		linked = append(linked, k)
	}
	facts, err := approval.AttendanceFacts(ctx, db, s.tenant, s.org, linked, from, until)
	if err != nil {
		return e, err
	}
	for _, f := range facts {
		if err = e.addFact(f, accounts[f.AccountID], zone); err != nil {
			return e, err
		}
	}
	for _, ranges := range e.ranges {
		connectOutings(ranges)
	}
	return e, nil
}

func leaveCategory(name string) string {
	switch name {
	case "事假":
		return "personal"
	case "年假", "年休假":
		return "annual"
	case "调休", "调休假":
		return "comp"
	case "病假":
		return "sick"
	}
	return "other/" + name
}

func overlap(a, b engine.Span) (engine.Span, bool) {
	if a.Start.Before(b.Start) {
		a.Start = b.Start
	}
	if a.End.After(b.End) {
		a.End = b.End
	}
	return a, a.End.After(a.Start)
}

func (d *workDay) attach(e attendanceEvidence) error {
	v := &d.input
	date := v.Date
	end := date.AddDate(0, 0, 1)
	id := d.person.EmployeeID
	k := dayKey{id, d.person.Date}
	v.Cards = slices.Concat(e.cards[k], e.changes[k])
	for _, c := range e.cards[k] {
		d.cards = append(d.cards, c.At.Format("15:04:05"))
	}
	for _, c := range e.changes[k] {
		d.corrections = append(d.corrections, c.At.Format("15:04"))
	}
	for _, delta := range []int{-1, 1} {
		other := dayKey{id, date.AddDate(0, 0, delta).Format(time.DateOnly)}
		v.Adjacent = append(v.Adjacent, e.cards[other]...)
		v.Adjacent = append(v.Adjacent, e.changes[other]...)
	}
	day := engine.Span{Start: date, End: end}
	var outings []engine.Span
	for _, r := range e.ranges[id] {
		if r.activeDates != nil && !r.activeDates[d.person.Date] {
			continue
		}
		part, ok := overlap(day, r.Span)
		if !ok {
			continue
		}
		switch r.kind {
		case "vacation":
			if r.label == "" {
				v.UnderReview = true
				continue
			}
			d.leaves = append(d.leaves, effectiveLeave{r.key, r.label, r.Start, r.End})
			v.Leave = append(v.Leave, engine.Leave{Kind: leaveCategory(r.label), Span: part})
		case "overtime":
			v.Overtime = append(v.Overtime, r.Span)
		case "out":
			if date.Before(r.consecutiveFrom.AddDate(0, 0, d.policy.OutingDays)) {
				outings = append(outings, part)
			}
		}
	}
	for _, r := range outings {
		// Absence of a punch is justified only in the approved interval. A
		// whole-day outing does not imply continuous work through the night.
		windows, err := engine.WorkWindows(date, v.Rule.Windows)
		if err != nil {
			return err
		}
		covered := slices.Concat(v.Overtime, windows)
		if len(v.Rule.Windows) == 0 {
			v.UnderReview = true
		}
		for _, w := range covered {
			if part, ok := overlap(r, w); ok && !slices.Contains(v.ExemptWork, part) {
				v.ExemptWork = append(v.ExemptWork, part)
			}
		}
	}
	return nil
}

func (d *workDay) leaveBasis() string {
	if len(d.leaves) == 0 {
		return ""
	}
	return c.Digest(c.Input{"employee": d.person.EmployeeID, "date": d.person.Date, "effective": d.leaves})
}
