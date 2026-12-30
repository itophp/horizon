package engine

import (
	"slices"
	"testing"
	"time"
)

func settled(t *testing.T, days ...DayMetrics) MonthMetrics {
	t.Helper()
	got, err := Settle(days)
	if err != nil {
		t.Fatal(err)
	}
	if got.ActualMinutes != got.NormalMinutes+got.ExtraMinutes ||
		got.ExtraMinutes != got.ReservedMinutes+got.UsedExtraMinutes+got.RemainingMinutes ||
		got.PersonalMinutes != got.OffsetMinutes+got.NetPersonalMinutes || got.OffsetMinutes != got.UsedExtraMinutes {
		t.Fatalf("unbalanced month: %+v", got)
	}
	return got
}

func TestSaturdayPriorityByCalendar(t *testing.T) {
	for _, tt := range []struct {
		first                       string
		work                        int
		makeup, holiday, doubleRest bool
		target, extra, offset       int
	}{
		{"2026-09-01", 3, false, false, false, 960, 480, 240},
		{"2026-08-01", 3, false, false, false, 1200, 240, 240},
		{"2026-09-01", 2, false, false, false, 960, 0, 0},
		{"2026-09-01", 2, true, false, false, 480, 0, 0},
		{"2026-09-01", 1, false, true, false, 480, 0, 0},
		{"2026-09-01", 1, false, false, true, 0, 480, 240},
	} {
		var days []DayMetrics
		d := fixedInput(tt.first)
		d.Rule.Alternating = !tt.doubleRest
		saturdays := 0
		for start := d.Date.Month(); d.Date.Month() == start; d.Date = d.Date.AddDate(0, 0, 1) {
			if d.Date.Weekday() != time.Saturday {
				continue
			}
			saturdays++
			d.Cards = nil
			d.Overtime = nil
			d.Makeup = tt.makeup && saturdays == 1
			d.Holiday = ""
			if tt.holiday && saturdays == 4 {
				d.Holiday = "full"
			}
			if saturdays <= tt.work {
				addCards(&d, 480, 720, 810, 1050)
				d.Overtime = []Span{span(d, 480, 1050)}
			}
			days = append(days, measured(t, d))
		}
		leave := fixedInput(tt.first)
		for leave.weekend() {
			leave.Date = leave.Date.AddDate(0, 0, 1)
		}
		leave.Leave = []Leave{{"personal", span(leave, 480, 720)}}
		addCards(&leave, 810, 1050)
		days = append(days, measured(t, leave))
		got := settled(t, days...)
		var normal, extra, offset, used, required int
		for _, day := range got.Days {
			normal += day.NormalMinutes
			extra += day.ExtraMinutes
			offset += day.OffsetMinutes
			used += day.UsedExtraMinutes
			required += day.RequiredMinutes
		}
		if normal != got.NormalMinutes || extra != tt.extra || offset != tt.offset || used != tt.offset || required != got.RequiredMinutes {
			t.Fatalf("calendar and monthly results disagree: %+v", got)
		}
		if got.SaturdayTargetMinutes != tt.target || got.ExtraMinutes != tt.extra || got.OffsetMinutes != tt.offset ||
			got.RemainingMinutes != tt.extra-tt.offset || got.ActualMinutes != tt.work*480+240 {
			t.Fatalf("T03–T07: %+v: %+v", tt, got)
		}
		slices.Reverse(days)
		repeat := settled(t, days...)
		if got.PayMetrics != repeat.PayMetrics {
			t.Fatalf("input order changed result: %+v / %+v", got, repeat)
		}
	}
}

func TestOffsetBySalaryAndDate(t *testing.T) {
	for _, payType := range []string{"monthly", "hourly"} {
		for _, paid := range []bool{true, false} {
			d := fixedInput("2026-08-04")
			d.PayType = payType
			d.Rule.PaidOvertime = paid
			addCards(&d, 480, 720, 810, 1050, 1080, 1200)
			e := fixedInput("2026-08-05")
			e.PayType = payType
			e.Leave = []Leave{{"personal", span(e, 480, 540)}}
			addCards(&e, 540, 720, 810, 1050)
			m := settled(t, measured(t, e), measured(t, d))
			p := m.ByPayType[payType]
			if p.ActualMinutes != 1020 || p.NormalMinutes != 900 || p.ExtraMinutes != 120 || p.OffsetMinutes != 60 || !m.FullAttendance {
				t.Fatalf("T02/T11: %+v", m)
			}
			want := 0
			if payType == "monthly" && paid {
				want = 60
			}
			if p.PayableMinutes != want || payType == "monthly" && p.EffectiveDays != 1.875 {
				t.Fatalf("T12: %+v", m)
			}
		}
	}
}

func TestProtectedCompAndMandatoryPay(t *testing.T) {
	d := fixedInput("2026-08-04")
	d.Rule.PaidOvertime = true
	d.ReservedMinutes = 30
	addCards(&d, 480, 720, 810, 1050, 1080, 1200)
	e := fixedInput("2026-08-05")
	e.Leave = []Leave{{"personal", span(e, 480, 600)}}
	addCards(&e, 600, 720, 810, 1050)
	original := settled(t, measured(t, d), measured(t, e))
	if original.OffsetMinutes != 90 || original.NetPersonalMinutes != 30 || original.PayableMinutes != 0 || original.FullAttendance {
		t.Fatalf("held comp time: %+v", original)
	}
	e.Leave[0].End = localMinute(e.Date, 540)
	e.Cards[0].At = e.Leave[0].End
	changed := settled(t, measured(t, d), measured(t, e))
	if changed.OffsetMinutes != 60 || changed.RemainingMinutes != 30 || changed.PayableMinutes != 30 || !changed.FullAttendance {
		t.Fatalf("T08: %+v", changed)
	}
	d.Rule.MandatoryPay = true
	firstPay := settled(t, measured(t, d), measured(t, e))
	if firstPay.PayableMinutes != 90 || firstPay.NetPersonalMinutes != 60 || firstPay.OffsetMinutes != 0 {
		t.Fatalf("mandatory pay unavailable for offset: %+v", firstPay)
	}
}

func TestLeaveHalfDaysAndFullAttendance(t *testing.T) {
	leave := func(date string, kind string, minutes int) DayMetrics {
		d := fixedInput(date)
		d.Leave = []Leave{{kind, span(d, 480, 480+minutes)}}
		if minutes < 240 {
			addCards(&d, 480+minutes, 720)
		}
		addCards(&d, 810, 1050)
		return measured(t, d)
	}
	one := leave("2026-08-03", "personal", 60)
	three := leave("2026-08-04", "personal", 180)
	four := leave("2026-08-05", "personal", 240)
	if got := settled(t, one, three); got.Leave["personal"].Days != 0.5 || got.PersonalMinutes != 240 || got.FullAttendance {
		t.Fatalf("T22 first half: %+v", got)
	}
	if got := settled(t, one, three, four); got.Leave["personal"].Days != 1 {
		t.Fatalf("T22 full day: %+v", got)
	}
	sick := leave("2026-08-04", "sick", 180)
	if got := settled(t, one, sick); got.Leave["personal"].RemainderMinutes != 60 || got.Leave["sick"].RemainderMinutes != 180 ||
		got.Leave["sick"].Days != 0 || got.Leave["personal"].Days != 0 {
		t.Fatalf("T23: %+v", got)
	}
	annual := leave("2026-08-05", "annual", 240)
	comp := leave("2026-08-06", "comp", 120)
	if got := settled(t, annual, comp); !got.FullAttendance || got.PersonalMinutes != 0 {
		t.Fatalf("C11 annual, comp: %+v", got)
	}
	ot := fixedInput("2026-08-09")
	addCards(&ot, 480, 720)
	if got := settled(t, leave("2026-08-03", "personal", 120), sick, annual, measured(t, ot)); got.NetPersonalMinutes != 0 || got.OffsetMinutes != 120 ||
		got.RemainingMinutes != 120 || got.Leave["sick"].Minutes != 180 || got.Leave["annual"].Minutes != 240 || got.FullAttendance {
		t.Fatalf("T21: %+v", got)
	}
	three.StandardMinutes = 420
	if got := settled(t, one, three); !got.Leave["personal"].MixedStandard || got.Leave["personal"].RemainderMinutes != 240 {
		t.Fatalf("mixed standards folded without review: %+v", got)
	}
}

func TestPayChangeAndFullAttendanceThresholds(t *testing.T) {
	d := fixedInput("2026-08-04")
	d.Rule.PaidOvertime = true
	addCards(&d, 480, 720, 810, 1050, 1080, 1200)
	e := fixedInput("2026-08-05")
	e.PayType = "hourly"
	e.Leave = []Leave{{"personal", span(e, 480, 600)}}
	addCards(&e, 600, 720, 810, 1050)
	a, b := measured(t, d), measured(t, e)
	for _, tc := range []struct {
		count, seconds int
		full           bool
	}{{3, 600, true}, {3, 601, false}, {4, 250, false}} {
		a.LateCount, a.LateSeconds = tc.count, tc.seconds
		m := settled(t, a, b)
		if m.FullAttendance != tc.full || m.ByPayType["hourly"].ActualMinutes != 360 || m.ByPayType["hourly"].OffsetMinutes != 120 ||
			m.ByPayType["monthly"].UsedExtraMinutes != 120 || m.PayableMinutes != 0 {
			t.Fatalf("mixed payroll, thresholds %+v: %+v", tc, m)
		}
	}
	for _, days := range [][]DayMetrics{nil, {a, a}, {a, measured(t, fixedInput("2026-09-01"))}} {
		if _, err := Settle(days); err == nil {
			t.Fatalf("invalid settlement accepted %+v", days)
		}
	}
}
