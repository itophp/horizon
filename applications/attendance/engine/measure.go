package engine

import (
	"errors"
	"time"
)

// Measure evaluates one effective rule and one civil date. Unlike Calculate,
// it uses real work intervals and cannot mint hours from an approved plan.
func Measure(in WorkInput) (DayMetrics, error) {
	holiday, required, err := in.periods()
	if err != nil {
		return DayMetrics{}, err
	}
	r := in.Rule
	day := Span{in.start(), in.start().AddDate(0, 0, 1)}
	m := DayMetrics{
		Date: day.Start, PayType: in.PayType, StandardMinutes: r.StandardMinutes,
		Issue: "clear", Pending: !in.Ready || in.UnderReview,
		Alternating: r.Alternating, Makeup: in.Makeup, ReservedMinutes: in.ReservedMinutes,
		PaidOvertime: in.PayType == "monthly" && r.PaidOvertime,
		MandatoryPay: in.PayType == "monthly" && r.MandatoryPay,
		LeaveMinutes: make(map[string]int),
	}
	if in.PayType == "" || in.PayType == "pending" || !in.Ready && r.StandardMinutes == 0 {
		m.Pending, m.Issue = true, "pending"
		return m, nil
	}
	if r.StandardMinutes <= 0 || r.StandardMinutes > 1440 || r.OvertimeStart < 0 || r.OvertimeStart >= 1440 ||
		r.OvertimeAfter < 0 || r.FreePunches < 0 || r.MinGapMinutes < 0 || r.RequiredMinutes < 0 || in.ReservedMinutes < 0 {
		return DayMetrics{}, errors.New("invalid attendance time or duration in work rule")
	}
	windows, err := clockSpans(day.Start, r.Windows)
	if err != nil {
		return DayMetrics{}, err
	}
	breaks, err := clockSpans(day.Start, r.Breaks)
	if err != nil {
		return DayMetrics{}, err
	}
	workday := []Span{day}
	schedule := workday
	if len(windows) > 0 {
		schedule = intersect(workday, windows)
	}
	schedule = subtract(schedule, breaks)
	for _, intervals := range [][]Span{in.ExemptWork, in.Overtime} {
		for _, s := range intervals {
			if !s.valid() {
				return DayMetrics{}, errors.New("invalid attendance evidence interval")
			}
		}
	}

	holidays, err := holidaySpans(day, holiday, in.SplitMinute)
	if err != nil {
		return DayMetrics{}, err
	}
	schedule = subtract(schedule, holidays)
	if in.restOnly() {
		schedule = nil
	}
	leaveSpans := make(map[string][]Span)
	var allLeave []Span
	for _, l := range in.Leave {
		if l.Kind == "" || !l.Span.valid() {
			return DayMetrics{}, errors.New("attendance leave needs a category and valid interval")
		}
		leaveSpans[l.Kind] = append(leaveSpans[l.Kind], l.Span)
		allLeave = append(allLeave, l.Span)
	}
	for kind, spans := range leaveSpans {
		m.LeaveMinutes[kind] = minutes(intersect(schedule, union(spans)))
	}
	allLeave = union(allLeave)
	leaveMinutes := minutes(intersect(schedule, allLeave))
	expected := subtract(schedule, allLeave)
	planned := union(in.Overtime)
	bounds := append([]Span{}, windows...)
	if len(windows) > 0 {
		bounds = append(bounds, expected...)
	}
	cards, err := pairCards(in, day, append(bounds, planned...))
	if err != nil {
		return DayMetrics{}, err
	}
	// A verified off-site interval can stand alone, but is never added to
	// overlapping card time. Keep the complete segment for its start date.
	// An outing does not create overtime on an otherwise non-working
	// date. Only a verified overlap with a normal or approved period counts.
	exempt := intersect(union(in.ExemptWork), union(append(schedule, planned...)))
	combined := union(append(cards.pairs, exempt...))
	worked := subtract(subtract(combined, breaks), allLeave)
	for _, s := range worked {
		if day.contains(s.Start) {
			m.Segments = append(m.Segments, s)
		}
	}
	today := intersect(workday, worked)
	m.classify(in, today, planned, holidays, leaveMinutes)
	plannedToday := intersect(planned, workday)
	unverified := m.ReviewMinutes > 0 || len(plannedToday) > 0 && len(intersect(plannedToday, today)) == 0
	covered := m.RequiredMinutes > 0 && leaveMinutes+minutes(intersect(exempt, expected)) >= m.RequiredMinutes

	// An exemption alone has no time value. Only ExemptWork is evidence.
	switch {
	case m.Pending:
		m.Issue = "pending"
	case !unverified && covered && m.ActualMinutes == 0:
		m.Issue = "exempt"
	case !unverified && covered:
		// A complete approved outing does not require extra punches.
	case cards.issue != "":
		m.Issue = cards.issue
	case m.ActualMinutes == 0:
		switch {
		case unverified:
			m.Issue = "no_card"
		case required == 0:
			m.Issue = "exempt"
		case m.RequiredMinutes > 0:
			m.Issue = "no_card"
		}
	case unverified:
		m.Issue = "review"
	case m.RequiredMinutes > 0 && required != 0:
		if len(windows) == 0 {
			expected = nil
		}
		m.checkTiming(expected, today, cards.today, r)
	}
	if m.Issue != "clear" && m.Issue != "exempt" && m.Issue != "pending" {
		m.Pending, m.Remind = true, true
	}
	return m, nil
}

func (in WorkInput) restOnly() bool {
	return !in.Makeup && (in.RestDay || in.weekend() && !(in.Rule.Alternating && in.Date.Weekday() == time.Saturday))
}

func holidaySpans(day Span, h halves, split int) ([]Span, error) {
	switch h {
	case 0:
		return nil, nil
	case wholeDay:
		return []Span{day}, nil
	}
	if split <= 0 || split >= 1440 {
		return nil, errors.New("a partial holiday requires a local split time")
	}
	at := localMinute(day.Start, split)
	if h == morning {
		return []Span{{day.Start, at}}, nil
	}
	return []Span{{at, day.End}}, nil
}

// classify leaves rotating Saturday work for settlement. Its ordinary share
// depends on other Saturdays, which cannot be inferred on an isolated date.
func (m *DayMetrics) classify(in WorkInput, work, approved, holidays []Span, leave int) {
	r := in.Rule
	worked := minutes(work)
	holidayWork := intersect(work, holidays)
	m.HolidayMinutes = minutes(holidayWork)
	if len(approved) > 0 {
		m.HolidayMinutes = minutes(intersect(holidayWork, approved))
	}
	ordinary := worked - minutes(holidayWork)
	if m.Date.Weekday() == time.Saturday && r.Alternating {
		if len(holidays) > 0 {
			m.SaturdayAdjustment = 0.5
			if in.Holiday == "full" {
				m.SaturdayAdjustment = 1
			}
		}
		if in.Makeup {
			m.SaturdayAdjustment = 1
		} else if !in.RestDay {
			m.SaturdayMinutes = ordinary
			m.ExtraMinutes = m.HolidayMinutes
			m.NormalMinutes = m.SaturdayMinutes
			m.ActualMinutes = m.NormalMinutes + m.ExtraMinutes
			m.ReviewMinutes = worked - m.ActualMinutes
			return
		}
	}
	if in.restOnly() || in.Holiday == "full" {
		m.ExtraMinutes = worked
		if len(approved) > 0 {
			m.ExtraMinutes = minutes(intersect(work, approved))
			m.ReviewMinutes = worked - m.ExtraMinutes
		}
		m.ActualMinutes = m.ExtraMinutes
		return
	}
	m.RequiredMinutes = r.StandardMinutes
	if len(holidays) > 0 {
		m.RequiredMinutes /= 2
	}
	valid := approved
	if len(approved) == 0 && r.OvertimeStart != 0 {
		valid = append(valid, Span{localMinute(m.Date, r.OvertimeStart), m.Date.AddDate(0, 0, 1)})
	}
	if len(approved) == 0 && r.OvertimeAfter != 0 {
		after := time.Duration(r.OvertimeAfter) * time.Minute
		for _, s := range work {
			if after < s.End.Sub(s.Start) {
				valid = append(valid, Span{s.Start.Add(after), m.Date.AddDate(0, 0, 1)})
				break
			}
			after -= s.End.Sub(s.Start)
		}
	}
	// A normal work obligation remains ahead of additional work. Count
	// overlapping thresholds and approval ranges only once.
	eligible := minutes(intersect(subtract(work, holidays), union(valid)))
	surplus := max(0, ordinary-max(0, m.RequiredMinutes-leave))
	m.ExtraMinutes = m.HolidayMinutes + min(eligible, surplus)
	m.NormalMinutes = ordinary - surplus
	if len(approved) > 0 {
		m.ReviewMinutes = worked - m.NormalMinutes - m.ExtraMinutes
	} else if len(r.Windows) == 0 || r.OvertimeAfter > 0 {
		// A verified free or duration-based block has no fixed end.
		m.NormalMinutes = worked - m.ExtraMinutes
	}
	m.ActualMinutes = m.NormalMinutes + m.ExtraMinutes
}
