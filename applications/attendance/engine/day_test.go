package engine

import (
	"testing"
	"time"
)

func sample(date string) Day {
	at, err := time.ParseInLocation(time.DateOnly, date, time.FixedZone("UTC+8", 8*3600))
	if err != nil {
		panic(err)
	}
	return Day{Date: at, Ready: true, PayType: "monthly", SplitMinute: 13 * 60}
}

func TestCheck(t *testing.T) {
	fri := sample("2026-08-07")
	sat := sample("2026-08-08")
	sun := sample("2026-08-09")
	in := func(d Day) Card { return Card{d.Date.Add(9 * time.Hour).UTC(), "in"} }
	out := func(d Day) Card { return Card{d.Date.Add(18 * time.Hour), "out"} }
	for _, tt := range []struct {
		name            string
		d               Day
		holiday, exempt string
		cards           []Card
		state, period   string
		remind          bool
	}{
		{"friday zero", fri, "", "", nil, "no_card", "full", true},
		{"saturday zero", sat, "", "", nil, "no_card", "full", false},
		{"sunday zero", sun, "", "", nil, "no_card", "full", false},
		{"saturday partial", sat, "", "", []Card{in(sat)}, "missing_out", "full", true},
		{"sunday partial", sun, "", "", []Card{out(sun)}, "missing_in", "full", true},
		{"mixed sources", sun, "", "", []Card{out(sun), in(sun)}, "clear", "full", false},
		{"rest", fri, "full", "", []Card{in(fri)}, "exempt", "", false},
		{"covered", fri, "am", "pm", nil, "exempt", "", false},
		{"overlap", fri, "am", "am", []Card{in(fri)}, "no_card", "pm", true},
		{"weekend only exempt cards", sat, "am", "", []Card{in(sat)}, "no_card", "pm", false},
		{"split exact", fri, "am", "", []Card{{fri.Date.Add(13 * time.Hour), "in"}, out(fri)}, "clear", "pm", false},
		{"field pm", fri, "", "pm", []Card{in(fri), out(fri)}, "missing_out", "am", true},
		{"unknown", fri, "", "", []Card{{in(fri).At, "unknown"}}, "review", "full", false},
		{"same direction", fri, "", "", []Card{in(fri), in(fri)}, "review", "full", false},
		{"overnight", fri, "", "", []Card{in(fri), out(sat)}, "review", "full", false},
		{"reversed", fri, "", "", []Card{{out(fri).At, "in"}, {in(fri).At, "out"}}, "review", "full", false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			d := tt.d
			d.Holiday, d.Exempt, d.Cards = tt.holiday, tt.exempt, tt.cards
			due := d.Date.AddDate(0, 0, 1).UTC()
			if r, err := Check(d, due.Add(-1)); err != nil || r.State != "not_due" || r.Remind {
				t.Fatalf("same day %+v %v", r, err)
			}
			r, err := Check(d, due)
			if err != nil || r != (CheckResult{tt.state, tt.period, tt.remind}) {
				t.Fatalf("next day %+v %v", r, err)
			}
		})
	}
}

func TestUnverifiedAndHourly(t *testing.T) {
	for _, pay := range []string{"", "pending", "hourly", "monthly"} {
		d := sample("2026-08-04")
		d.PayType = pay
		d.Cards = []Card{{d.Date.Add(9 * time.Hour), "in"}, {d.Date.Add(17*time.Hour + 30*time.Minute), "out"}}
		r, err := Calculate(d)
		if err != nil || r != (Result{Pending: true}) {
			t.Fatalf("%q calculated from punches %+v %v", pay, r, err)
		}
		for _, condition := range []string{"complete", "disputed", "offline"} {
			d.UnderReview = condition == "disputed"
			d.Ready = condition != "offline"
			want := "pending"
			if condition == "complete" && pay == "hourly" {
				want = "hourly_pending"
			} else if condition == "complete" && pay == "monthly" {
				want = "clear"
			}
			if got, err := Check(d, d.Date.AddDate(0, 0, 1)); err != nil || got.State != want || got.Remind {
				t.Fatalf("%q %s %+v %v", pay, condition, got, err)
			}
		}
	}
	d := sample("2026-08-08")
	d.PayType, d.Holiday = "hourly", "am"
	d.Recognition = &Recognition{Minutes: 450, HolidayMinutes: 120}
	s, err := Summarize([]Day{d})
	if err != nil || s.Result != (Result{Minutes: 450, HolidayMinutes: 120}) || s.SaturdayTarget != nil || s.SaturdayDelta != nil {
		t.Fatalf("hourly %+v %v", s, err)
	}
	d.Holiday, d.Recognition = "full", &Recognition{}
	if got, err := Calculate(d); err != nil || got != (Result{}) {
		t.Fatalf("confirmed zero %+v %v", got, err)
	}
}

func TestCompanyCreditsAndDisputes(t *testing.T) {
	d := sample("2028-01-01")
	d.Holiday = "full"
	check := func(want Result) {
		t.Helper()
		if r, err := Calculate(d); err != nil || r != want {
			t.Fatalf("got %+v %v, want %+v", r, err, want)
		}
	}
	want := Result{HolidayDays: 1, EffectiveDays: 1, SaturdayDays: 1}
	check(want)
	d.UnderReview = true
	want.Pending = true
	check(want)
	d.UnderReview = false
	d.Cards = []Card{{At: d.Date.Add(9 * time.Hour), Direction: "in"}}
	check(want)
	d.Recognition = &Recognition{HolidayWork: "full"}
	want.Pending, want.HolidayWorkDays = false, 1
	check(want)
	d = sample("2026-08-12")
	d.Holiday = "am"
	check(Result{HolidayDays: .5, EffectiveDays: .5, Pending: true})
	d.Recognition = &Recognition{Attendance: "pm"}
	check(Result{HolidayDays: .5, EffectiveDays: 1})
	d.Holiday, d.Exempt, d.Recognition = "", "full", nil
	check(Result{})
	d.Ready = false
	check(Result{Pending: true})
}

func TestActualMonths(t *testing.T) {
	for _, tt := range []struct {
		first                              string
		sats                               []int
		holiday                            int
		half                               bool
		effective, saturday, target, delta float64
	}{
		{"2026-08-01", []int{8, 22}, 12, false, 23, 2, 2.5, -.5},
		{"2026-08-01", []int{1, 15, 29}, 12, false, 24, 3, 2.5, .5},
		{"2026-08-01", []int{8, 22}, 12, true, 23.5, 2.5, 2.5, 0},
		{"2026-09-01", []int{5, 19}, 16, false, 24, 2, 2, 0},
		{"2026-09-01", []int{12, 26}, 16, false, 24, 2, 2, 0},
	} {
		start := sample(tt.first)
		var days []Day
		for d := start; d.Date.Month() == start.Date.Month(); d.Date = d.Date.AddDate(0, 0, 1) {
			x := d
			if x.Date.Day() == tt.holiday {
				x.Holiday = "full"
			} else if !x.weekend() {
				x.Recognition = &Recognition{Attendance: "full"}
			}
			days = append(days, x)
		}
		for _, i := range tt.sats {
			days[i-1].Recognition = &Recognition{Attendance: "full"}
		}
		if tt.half {
			days[0].Holiday = "am"
		}
		s, err := Summarize(days)
		if err != nil || s.Pending || s.EffectiveDays != tt.effective || s.SaturdayDays != tt.saturday || s.SaturdayTarget == nil || *s.SaturdayTarget != tt.target || s.SaturdayDelta == nil || *s.SaturdayDelta != tt.delta {
			t.Fatalf("%+v: %+v %v", tt, s, err)
		}
		days[tt.sats[0]-1].UnderReview = true
		s, err = Summarize(days)
		if err != nil || s.PendingDays != 1 || s.SaturdayTarget == nil || s.SaturdayDelta != nil {
			t.Fatalf("pending Saturday: %+v %v", s, err)
		}
	}
}

func TestMixedAndInvalid(t *testing.T) {
	var days []Day
	for i := 0; i < 31; i++ {
		d := sample("2026-08-01")
		d.Date = d.Date.AddDate(0, 0, i)
		d.Recognition = &Recognition{}
		switch {
		case i < 8:
			d.Recognition.Attendance = "full"
		case i >= 14:
			d.PayType = "hourly"
			if i < 29 {
				d.Recognition.Minutes = 380
			}
		}
		days = append(days, d)
	}
	s, err := Summarize(days)
	if err != nil || s.Pending || s.EffectiveDays != 8 || s.Minutes != 5700 || s.SaturdayTarget != nil || s.SaturdayDelta != nil {
		t.Fatalf("mixed report %+v %v", s, err)
	}
	for _, invalid := range [][]Day{nil, {days[0], days[0]}, {days[1], sample("2026-09-01")}} {
		if _, err := Summarize(invalid); err == nil {
			t.Fatalf("accepted invalid month %+v", invalid)
		}
	}
	for _, x := range []struct {
		pay, holiday string
		r            Recognition
	}{
		{"other", "", Recognition{}},
		{"monthly", "am", Recognition{Attendance: "full"}},
		{"monthly", "", Recognition{HolidayWork: "am"}},
		{"monthly", "", Recognition{Minutes: 5}},
		{"hourly", "", Recognition{Attendance: "am"}},
		{"hourly", "am", Recognition{Minutes: 1, HolidayMinutes: 2}},
		{"hourly", "", Recognition{Minutes: -2}},
		{"hourly", "full", Recognition{Minutes: 450}},
	} {
		d := days[0]
		d.PayType, d.Holiday, d.Recognition = x.pay, x.holiday, &x.r
		if _, err := Calculate(d); err == nil {
			t.Fatalf("accepted %+v", x)
		}
	}
}
