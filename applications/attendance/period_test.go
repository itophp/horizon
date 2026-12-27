package attendance

import (
	"testing"
	"time"

	"horizon/applications/attendance/engine"
	"horizon/applications/attendance/port"
	c "horizon/foundation/kernel/capability/contracts"
)

func TestSettlementByEmployeeAndPayBasis(t *testing.T) {
	var days []*daily
	var end time.Time
	for i := 1; i <= 31; i++ {
		d := time.Date(2026, time.August, i, 0, 0, 0, 0, time.UTC)
		end = d
		department := "A"
		if i >= 15 {
			department = "B"
		}
		p := port.Posting{EmployeeID: 10, EmployeeNo: "E1", AccountID: 55, Department: department, PayType: "monthly", Date: d.Format(time.DateOnly)}
		input := engine.Day{Date: d, PayType: "monthly", Ready: true}
		if i == 1 {
			input.Holiday = "full"
			input.Recognition = &engine.Recognition{HolidayWork: "full"}
		} else if i == 8 || (d.Weekday() != time.Sunday && d.Weekday() != time.Saturday) {
			input.Recognition = &engine.Recognition{Attendance: "full"}
		}
		days = append(days, &daily{person: p, input: input})
	}
	snap, err := summarize(days)
	if err != nil || snap.Pending != 0 || len(snap.Results) != 1 {
		t.Fatalf("summary %v %+v", err, snap.Results)
	}
	row := snap.Results[0].Values
	if row["days"] != "23" || row["target"] != "2.5" || row["delta"] != "-0.5" || row["holidayWork"] != "1" || row["department"] != "A / B" {
		t.Fatal(row)
	}
	last := days[30]
	last.person.PayType = "hourly"
	last.input = engine.Day{Date: end, PayType: "hourly", Ready: true, Holiday: "am", Recognition: &engine.Recognition{Minutes: 451, HolidayMinutes: 120}}
	snap, err = summarize(days)
	if err != nil || len(snap.Results) != 2 || snap.Results[0].Values["target"] != "" || snap.Results[1].Values["hours"] != "7:31" || snap.Results[1].Values["holidayHours"] != "2:00" || snap.Results[1].Values["days"] != "" {
		t.Fatalf("mixed %v %+v", err, snap.Results)
	}
	last.stale = true
	snap, err = summarize(days)
	if err != nil || snap.Pending != 1 {
		t.Fatalf("stale determination was ready for closure: %+v %v", snap.Results, err)
	}
}

func TestMissingPunchTodoTracksCurrentEvidence(t *testing.T) {
	date := time.Date(2026, time.August, 31, 0, 0, 0, 0, time.UTC)
	d := &daily{person: port.Posting{Date: "2026-08-31", PayType: "monthly"}, input: engine.Day{Date: date, PayType: "monthly", Ready: true}}
	next := date.AddDate(0, 0, 1)
	assert := func(want bool) {
		t.Helper()
		row, err := d.row("1", true, next)
		if err != nil || row["remind"] != want {
			t.Fatal(row, err)
		}
		for _, field := range []string{"employeeId", "basis", "reason", "revision"} {
			if _, found := row[field]; found {
				t.Fatal("leaked private fields", field)
			}
		}
	}
	assert(true)
	d.input.Cards = []engine.Card{{At: date.Add(8 * time.Hour), Direction: "in"}}
	before := c.Digest(d.evidence())
	assert(true)
	if err := (employeeRequest{day: d.person.Date, kind: "correction", clock: "17:15", direction: "out"}).apply(&d.input); err != nil {
		t.Fatal(err)
	}
	assert(false)
	if before == c.Digest(d.evidence()) {
		t.Fatal("late evidence did not change signature")
	}
	d.input.Cards = nil
	d.input.UnderReview = true
	assert(false)
	d.input.UnderReview = false
	d.closed = true
	assert(false)
}
