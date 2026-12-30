package engine

import (
	"testing"
	"time"
)

func fixedInput(date string) WorkInput {
	return WorkInput{
		Day: sample(date),
		Rule: WorkRule{
			StandardMinutes: 480, Windows: []Window{{480, 720}, {810, 1050}},
			Breaks: []Window{{720, 810}}, OvertimeStart: 1080,
		},
	}
}

func span(d WorkInput, start, end int) Span {
	return Span{localMinute(d.Date, start), localMinute(d.Date, end)}
}

func addCards(d *WorkInput, times ...int) {
	for i, at := range times {
		dir := "in"
		if i%2 == 1 {
			dir = "out"
		}
		d.Cards = append(d.Cards, Card{At: localMinute(d.Date, at), Direction: dir})
	}
}

func measured(t *testing.T, d WorkInput) DayMetrics {
	t.Helper()
	m, err := Measure(d)
	if err != nil {
		t.Fatal(err)
	}
	if m.NormalMinutes+m.ExtraMinutes != m.ActualMinutes {
		t.Fatalf("work not conserved: %+v", m)
	}
	return m
}

func TestFixedWorkWithBreakAndPartialLeave(t *testing.T) {
	d := fixedInput("2026-08-05")
	// One pair over lunch, two duplicate punches, a one-hour leave and
	// overlapping clock-based and approved overtime.
	addCards(&d, 480, 1050, 1080, 1140)
	d.Cards = append(d.Cards, d.Cards[0], d.Cards[1])
	d.Leave = []Leave{{"personal", span(d, 900, 960)}, {"personal", span(d, 930, 960)}}
	d.Overtime = []Span{span(d, 1080, 1140)}
	m := measured(t, d)
	if m.Pending || m.ActualMinutes != 480 || m.NormalMinutes != 420 || m.ExtraMinutes != 60 ||
		m.LeaveMinutes["personal"] != 60 || len(m.Segments) != 4 || m.LateCount+m.EarlyCount != 0 {
		t.Fatalf("T16: %+v", m)
	}
}

func TestOvertimeEvidenceAndExemption(t *testing.T) {
	d := fixedInput("2026-08-09") // Sunday
	d.Overtime = []Span{span(d, 1140, 1260)}
	if m := measured(t, d); m.ActualMinutes != 0 || !m.Remind {
		t.Fatalf("plan credited: %+v", m)
	}
	addCards(&d, 1150, 1240)
	if m := measured(t, d); m.ExtraMinutes != 90 {
		t.Fatalf("T24: %+v", m)
	}
	d.Cards = nil
	d.ExemptWork = []Span{span(d, 1140, 1200)}
	if m := measured(t, d); m.ExtraMinutes != 60 || m.Pending {
		t.Fatalf("T25: %+v", m)
	}
	addCards(&d, 1140, 1200)
	if m := measured(t, d); m.ExtraMinutes != 60 {
		t.Fatalf("T25 counted overlapping evidence twice: %+v", m)
	}
	d = fixedInput("2026-08-05")
	d.ExemptWork = []Span{span(d, 480, 1050)}
	if m := measured(t, d); m.Pending || m.ExtraMinutes != 0 || m.ActualMinutes != 480 {
		t.Fatalf("T30: %+v", m)
	}
}

func TestOvertimeOutsideApprovalNeedsReview(t *testing.T) {
	for _, date := range []string{"2026-08-05", "2026-08-09"} {
		d := fixedInput(date)
		normal := 0
		if !d.weekend() {
			addCards(&d, 480, 1050)
			normal = 480
		}
		d.Overtime = []Span{span(d, 1140, 1260)}
		addCards(&d, 1080, 1320)
		got := measured(t, d)
		last := got.Segments[len(got.Segments)-1]
		if !got.Pending || got.Issue != "review" || got.ReviewMinutes != 120 || got.ExtraMinutes != 120 ||
			got.NormalMinutes != normal || !last.Start.Equal(localMinute(d.Date, 1080)) || !last.End.Equal(localMinute(d.Date, 1320)) {
			t.Fatalf("Q08: %+v", got)
		}
	}
	d := fixedInput("2026-08-05")
	addCards(&d, 465, 1065)
	if got := measured(t, d); got.NormalMinutes != 480 || got.ExtraMinutes != 0 {
		t.Fatalf("unqualified presence inflated work: %+v", got)
	}
	d.Overtime = []Span{span(d, 1140, 1260)}
	if got := measured(t, d); got.Issue != "review" || got.ExtraMinutes != 0 {
		t.Fatalf("daytime work replaced the overtime punch: %+v", got)
	}
}

func TestHolidayAndOutingEvidence(t *testing.T) {
	d := fixedInput("2026-08-09")
	d.ExemptWork = []Span{span(d, 480, 720)}
	if got := measured(t, d); got.ExtraMinutes != 0 {
		t.Fatalf("an outing created unapproved work on a rest day: %+v", got)
	}
	d = fixedInput("2026-08-04")
	d.Holiday = "am"
	d.ExemptWork = []Span{span(d, 480, 1050)}
	if got := measured(t, d); got.Remind || got.ActualMinutes != 240 || got.HolidayMinutes != 0 {
		t.Fatalf("an outing alone created holiday overtime: %+v", got)
	}
	d.Holiday = ""
	d.ExemptWork = nil
	d.Leave = []Leave{{"annual", span(d, 480, 1050)}}
	addCards(&d, 480)
	if got := measured(t, d); got.Remind || got.Issue != "exempt" || got.ActualMinutes != 0 {
		t.Fatalf("full-day leave prompted for a punch: %+v", got)
	}
}

func TestWorkWindowsAcrossMidnight(t *testing.T) {
	d := fixedInput("2026-08-05")
	got, err := WorkWindows(d.Date, []Window{{1320, 120}, {60, 300}, {810, 1050}})
	if err != nil || len(got) != 3 || got[0] != span(d, 0, 300) || got[1] != span(d, 810, 1050) || got[2] != span(d, 1320, 1440) {
		t.Fatalf("night windows did not cover the two civil-date portions: %+v %v", got, err)
	}
}

func TestPairedNightAndMonthBoundary(t *testing.T) {
	d := fixedInput("2026-08-04")
	d.Rule.Windows = []Window{{1230, 1380}, {60, 360}}
	addCards(&d, 1230, 1380)
	next := d
	next.Date = d.Date.AddDate(0, 0, 1)
	next.Cards = nil
	addCards(&next, 60, 360)
	d.Adjacent, next.Adjacent = next.Cards, d.Cards
	a, b := measured(t, d), measured(t, next)
	if a.ActualMinutes+b.ActualMinutes != 450 || len(a.Segments) != 1 || len(b.Segments) != 1 {
		t.Fatalf("T13: %+v %+v", a, b)
	}

	d = fixedInput("2026-01-31")
	next = fixedInput("2026-02-01")
	addCards(&d, 1320)
	next.Cards = []Card{{At: localMinute(next.Date, 120).UTC(), Direction: "out"}}
	d.Adjacent, next.Adjacent = next.Cards, d.Cards
	a, b = measured(t, d), measured(t, next)
	if a.ExtraMinutes != 120 || b.ExtraMinutes != 120 || len(a.Segments) != 1 || len(b.Segments) != 0 ||
		a.Segments[0].End.Sub(a.Segments[0].Start) != 4*time.Hour || a.Pending || b.Pending {
		t.Fatalf("T26: %+v %+v", a, b)
	}
}

func TestActualTimeAndReminder(t *testing.T) {
	d := fixedInput("2026-08-04")
	addCards(&d, 480)
	if m := measured(t, d); m.ActualMinutes != 0 || !m.Remind || m.Issue != "missing_out" {
		t.Fatalf("T14 single side: %+v", m)
	}
	d.Ready = false
	if m := measured(t, d); !m.Pending || m.Remind || m.Issue != "pending" {
		t.Fatalf("T14 delayed: %+v", m)
	}
	d.Ready = true
	d.Cards = nil
	addCards(&d, 481, 720, 810, 1050)
	for i := range d.Cards {
		d.Cards[i].Direction = "unknown"
	}
	if m := measured(t, d); m.LateCount != 0 || m.EarlyCount != 0 || m.Issue != "clear" {
		t.Fatalf("C03: %+v", m)
	}
	d.Cards[0].At = d.Cards[0].At.Add(time.Second)
	d.Cards[3].At = d.Cards[3].At.Add(-3 * time.Minute)
	if m := measured(t, d); m.LateSeconds != 61 || m.EarlySeconds != 180 || m.LateCount != 1 || m.EarlyCount != 1 {
		t.Fatalf("C03: %+v", m)
	}
	d.Cards = nil
	addCards(&d, 600, 720, 810, 1050)
	if m := measured(t, d); !m.Pending || m.LateSeconds != 7200 || m.ActualMinutes != 360 {
		t.Fatalf("out of window: %+v", m)
	}
}

func TestFreeCardRequirements(t *testing.T) {
	d := fixedInput("2026-08-04")
	d.Rule = WorkRule{StandardMinutes: 480, FreePunches: 2, MinGapMinutes: 240, RequiredMinutes: 480}
	addCards(&d, 480, 720)
	if m := measured(t, d); !m.Pending || m.ActualMinutes != 240 {
		t.Fatalf("Q13 duration: %+v", m)
	}
	d.Cards = nil
	addCards(&d, 480, 960)
	if m := measured(t, d); m.Pending || m.ActualMinutes != 480 {
		t.Fatalf("Q13 full: %+v", m)
	}
	d.Rule.MinGapMinutes = 481
	if m := measured(t, d); !m.Pending {
		t.Fatalf("Q13 interval: %+v", m)
	}
}

func TestRuleAndEvidenceErrors(t *testing.T) {
	for _, change := range []func(*WorkInput){
		func(d *WorkInput) { d.Rule.StandardMinutes = 0 },
		func(d *WorkInput) { d.Rule.Windows = []Window{{500, 500}} },
		func(d *WorkInput) { d.Rule.Breaks = []Window{{-1, 100}} },
		func(d *WorkInput) { d.Overtime = []Span{span(*d, 700, 500)} },
		func(d *WorkInput) { d.Leave = []Leave{{Kind: "personal"}} },
		func(d *WorkInput) { d.Cards = []Card{{Direction: "in"}} },
		func(d *WorkInput) { d.Holiday = "am"; d.SplitMinute = 0 },
	} {
		d := fixedInput("2026-08-04")
		change(&d)
		if _, err := Measure(d); err == nil {
			t.Fatalf("invalid input accepted %+v", d)
		}
	}
}
