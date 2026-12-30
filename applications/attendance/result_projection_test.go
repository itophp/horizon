package attendance

import (
	"testing"
	"time"

	approval "horizon/applications/approval/port"
	"horizon/applications/attendance/engine"
	"horizon/applications/attendance/port"
	c "horizon/foundation/kernel/capability/contracts"
)

func TestEffectiveEmployeeOverrideAndClockPolicy(t *testing.T) {
	emp := port.Posting{EmployeeID: 22, DepartmentID: 1, JobID: 5, PayType: "monthly", Date: "2026-03-06"}
	policy := []schedulePolicy{
		{ID: 4, EmployeeID: 22, PayType: "monthly", EffectiveDate: "2026-04-01", Disabled: true},
		{ID: 3, EmployeeID: 22, PayType: "monthly", EffectiveDate: "2026-03-01", PaidOvertime: true},
		{ID: 2, JobID: 5, PayType: "monthly", EffectiveDate: "2026-02-01"},
		{ID: 1, DepartmentID: 1, PayType: "monthly", EffectiveDate: "2026-01-01"},
	}
	if r, ok := choosePolicy(policy, emp); !ok || r.ID != 3 || !r.PaidOvertime {
		t.Fatal(r)
	}
	emp.EmployeeID = 23
	if r, ok := choosePolicy(policy, emp); !ok || r.ID != 2 || r.PaidOvertime {
		t.Fatal(r)
	}
	emp.EmployeeID = 22
	emp.Date = "2026-04-02"
	if r, ok := choosePolicy(policy, emp); !ok || r.ID != 2 {
		t.Fatal(r)
	}
	emp.PayType = "hourly"
	if _, ok := choosePolicy(policy, emp); ok {
		t.Fatal("rule matched a different pay type")
	}
	in := c.Input{"name": "clock", "payType": "hourly", "mode": "fixed", "standardMinutes": 480, "windows": "09:00-12:00,13:00-18:00", "overtimeStart": "18:00", "paidOvertime": true}
	if _, err := policyInput(in); err == nil {
		t.Fatal("hourly overtime fee accepted")
	}
	in["payType"] = "monthly"
	in["mandatoryPay"] = true
	in["flexibleUntil"] = "09:30"
	in["overtimeAfter"] = 480
	r, err := policyInput(in)
	if err != nil {
		t.Fatal(err)
	}
	timing, err := r.timing()
	if err != nil || !timing.MandatoryPay || timing.OvertimeAfter != 480 || timing.FlexibleUntil != 570 {
		t.Fatal(err, timing)
	}
	if _, err = parseWindows("20:00-02:00,01:30-05:00"); err == nil {
		t.Fatal("overlap across midnight accepted")
	}
}

func TestApprovedOutingAcrossCalendarMonthsAndCorrections(t *testing.T) {
	e := attendanceEvidence{changes: map[dayKey][]engine.Card{}, ranges: map[int64][]approvedRange{}}
	for _, f := range []approval.AttendanceFact{
		{Status: "approved", Kind: "out", Begin: "2026-03-31T09:00", End: "2026-03-31T18:00", Unit: "hour"},
		{Status: "approved", Kind: "out", Begin: "2026-04-01T09:00", End: "2026-04-03T18:00", Unit: "hour"},
		{Status: "pending", Kind: "punch", Begin: "2026-04-02T18:00", Direction: "out"},
		{Status: "approved", Kind: "punch", Begin: "2026-04-02T09:00", Direction: "in"},
	} {
		if err := e.addFact(f, 12, time.UTC); err != nil {
			t.Fatal(err)
		}
	}
	connectOutings(e.ranges[12])
	for _, tc := range []struct {
		day         string
		limit, want int
	}{{"2026-04-01", 2, 480}, {"2026-04-02", 2, 0}, {"2026-04-02", 3, 480}, {"2026-04-03", 3, 0}} {
		day, err := time.Parse(time.DateOnly, tc.day)
		if err != nil {
			t.Fatal(err)
		}
		d := workDay{person: port.Posting{EmployeeID: 12, Date: tc.day}, policy: schedulePolicy{OutingDays: tc.limit},
			input: engine.WorkInput{Day: engine.Day{Date: day, Ready: true, PayType: "monthly"}, Rule: engine.WorkRule{StandardMinutes: 480, Windows: []engine.Window{{Start: 540, End: 720}, {Start: 780, End: 1080}}}}}
		if err = d.attach(e); err != nil {
			t.Fatal(err)
		}
		if tc.day == "2026-04-02" && len(d.corrections) != 1 {
			t.Fatal(d.corrections)
		}
		m, err := engine.Measure(d.input)
		if err != nil || m.ActualMinutes != tc.want || m.Remind != (tc.want == 0) {
			t.Fatal(tc, m, err)
		}
	}
}
