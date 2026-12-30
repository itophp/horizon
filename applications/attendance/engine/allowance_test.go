package engine

import (
	"slices"
	"testing"
	"time"
)

func TestAnnualLeaveAnniversary(t *testing.T) {
	for _, tc := range []struct{ hire, asOf, policy, start, end string }{
		{"2021-08-31", "2026-08-30", "", "2025-08-31", "2026-08-31"},
		{"2023-08-31", "2026-08-31", "", "2026-08-31", "2027-08-31"},
		{"2020-02-29", "2025-02-28", "feb28", "2025-02-28", "2026-02-28"},
		{"2020-02-29", "2025-02-28", "mar01", "2024-02-29", "2025-03-01"},
	} {
		p, err := Anniversary(sample(tc.hire).Date, sample(tc.asOf).Date, tc.policy)
		if err != nil || !p.Start.Equal(sample(tc.start).Date) || !p.End.Equal(sample(tc.end).Date) {
			t.Fatalf("hire %s as of %s: %+v %v", tc.hire, tc.asOf, p, err)
		}
	}
	hire := sample("2020-02-29").Date
	if _, err := Anniversary(hire, sample("2026-02-28").Date, ""); err == nil {
		t.Fatal("a leap-day policy was assumed")
	}
	if _, err := Anniversary(hire, hire.AddDate(0, 0, -1), "feb28"); err == nil {
		t.Fatal("annual leave started before hire")
	}
}

func TestCompLeaveByExpiryAndReturn(t *testing.T) {
	early := localMinute(sample("2026-01-31").Date, 600)
	expiry := CompExpiry(early)
	original := []CompBatch{
		{ID: "later", Approved: sample("2026-02-01").Date, Minutes: 120},
		{ID: "early", Approved: early, Minutes: 180, Held: 30, Used: 30},
		{ID: "future", Approved: sample("2026-05-01").Date, Minutes: 120},
	}
	if !expiry.Equal(sample("2026-05-01").Date) || original[1].Available(expiry) != 0 ||
		original[1].Available(early.Add(-time.Second)) != 0 || original[1].Available(early) != 120 ||
		!CompExpiry(sample("2026-11-30").Date).Equal(sample("2027-03-01").Date) {
		t.Fatalf("T28: approval and expiry are not respected: %s", expiry)
	}
	asOf := expiry.Add(-time.Second)
	if _, _, err := ReserveComp(original, asOf, 241); err == nil {
		t.Fatal("reserved unavailable minutes")
	}
	held, h, err := ReserveComp(original, asOf, 180)
	if err != nil || !slices.Equal(h.Shares, []CompShare{{"early", 120}, {"later", 60}}) ||
		held[1].Held != 150 || held[0].Held != 60 || original[1].Held != 30 {
		t.Fatalf("FEFO: %+v %+v %v", held, h, err)
	}
	released, release, err := ResolveComp(held, h, "release", 0)
	if err != nil || !slices.Equal(released, original) || release.State != "released" {
		t.Fatalf("release: %+v %+v %v", released, release, err)
	}
	booked, used, err := ResolveComp(held, h, "approve", 0)
	if err != nil || booked[1].Used != 150 || booked[0].Used != 60 || booked[1].Held != 30 {
		t.Fatalf("approval: %+v %+v %v", booked, used, err)
	}
	returned, partial, err := ResolveComp(booked, used, "return", 90)
	if err != nil || returned[1].Used != 120 || returned[0].Used != 0 || returned[1].Available(expiry) != 0 {
		t.Fatalf("expired minutes became usable: %+v %+v %v", returned, partial, err)
	}
	replay, again, err := ResolveComp(returned, partial, "return", 90)
	if err != nil || !slices.Equal(replay, returned) || again.Returned != 90 {
		t.Fatalf("replay: %+v %+v %v", replay, again, err)
	}
	if _, _, err := ResolveComp(returned, partial, "return", 181); err == nil {
		t.Fatal("returned more than was used")
	}
	all, done, err := ResolveComp(returned, partial, "return", 180)
	if err != nil || !slices.Equal(all, original) || done.State != "returned" {
		t.Fatalf("complete return: %+v %+v %v", all, done, err)
	}
}

func TestCorrectionDeadlineAndLimit(t *testing.T) {
	day := sample("2026-08-07").Date // Friday
	rule := CorrectionRule{Days: 3, Limit: 3, FromNextDay: true, ByPoint: true,
		Period: Span{sample("2026-08-01").Date, sample("2026-09-01").Date},
		States: []string{"approved", "pending"},
	}
	request := Correction{ID: "current", Date: day, Submitted: day.AddDate(0, 0, 3), Points: 1}
	history := []Correction{
		{ID: "allowed", State: "approved", Date: day, Points: 2},
		{ID: "current", State: "pending", Date: day, Points: 1},
		{State: "pending", Date: day, Points: 1, Overtime: true},
		{State: "approved", Date: rule.Period.End, Points: 2},
		{State: "cancelled", Date: day, Points: 1},
	}
	check := func(allowed bool, used int, reason string) {
		t.Helper()
		got, err := CheckCorrection(rule, request, history)
		if err != nil || got != (CorrectionCheck{allowed, used, reason}) {
			t.Fatalf("correction %+v: got %+v %v", rule, got, err)
		}
	}
	check(true, 2, "")
	rule.Shared = true
	check(false, 3, "limit")
	rule.ByPoint = false
	check(true, 2, "")
	rule.FromNextDay = false
	check(false, 0, "deadline")
	rule.WorkingDay = func(date time.Time) bool { return date.Weekday() != time.Saturday && date.Weekday() != time.Sunday }
	check(true, 2, "")
	rule.States = nil
	if _, err := CheckCorrection(rule, request, history); err == nil {
		t.Fatal("assumed missing statuses")
	}
	rule.Unlimited = true
	check(true, 0, "")
	request.Submitted = day.AddDate(0, 0, 5)
	check(false, 0, "deadline")
}
