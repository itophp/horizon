//go:build integration

package tests

import (
	"testing"

	c "horizon/foundation/kernel/capability/contracts"
)

func TestAttendancePeriodEvidenceAndIsolation(t *testing.T) {
	f := newAttendance(t)
	owner := f.account(t, "clock-owner")
	outsider := f.account(t, "clock-outsider")
	const sat = "2026-08-29"
	const sun = "2026-08-30"
	const mon = "2026-08-31"
	input := f.profile()
	for _, key := range []string{"mobile", "plannedDate", "family", "idNumber"} {
		delete(input, key)
	}
	input["actualDate"] = sat
	imported := f.run(t, "hr.employee.import", hrObj{"rows": []any{hrObj{"rowId": 1, "values": input}}})
	id := imported["rows"].([]any)[0].(hrObj)["employeeId"].(string)
	if _, err := f.pool.Exec(t.Context(), `UPDATE hr_employees SET account_id=$1 WHERE tenant_id='tenant-a' AND id::text=$2`, owner.id, id); err != nil {
		t.Fatal(err)
	}
	run := func(action string, in hrObj) hrObj { t.Helper(); return f.run(t, "attendance."+action, in) }
	reject := func(action string, in hrObj) {
		t.Helper()
		if _, err := f.call(t, f.root, "attendance."+action, in); err == nil {
			t.Fatal("unexpected success", action)
		}
	}
	mine := func(who projectActor, action string, in hrObj) []any {
		t.Helper()
		return decodePayload[hrObj](t, f.ok(t, who, "attendance."+action, in).Data)["items"].([]any)
	}
	day := func(date string) hrObj {
		return hrObj{"filters": []any{hrObj{"key": "date", "condition": "eq", "value": date}}}
	}
	month := hrObj{"month": "2026-08"}
	if _, err := f.call(t, outsider, "attendance.period.list", month); c.Code(err) != "forbidden" {
		t.Fatalf("unauthorized month: %v", err)
	}
	if _, err := f.callWith(t, f.root, "attendance.monthly.list", day(sat), "automated-review", c.OriginAgent); c.Code(err) != "forbidden" {
		t.Fatalf("private records sent to model: %v", err)
	}
	if r := run("period.list", month)["items"].([]any)[0].(hrObj); r["payType"] != "pending" || r["pending"] != float64(3) {
		t.Fatal(r)
	}
	f.run(t, "hr.payType.assign", payTypeInput(payTypePerson(t, f, id, sat), "monthly"))
	run("rule.monthlySave", hrObj{"effectiveDate": sat, "splitTime": "12:00", "description": "Manual half-day verification"})
	run("rule.hourlySave", hrObj{"effectiveDate": sat, "description": "Recognized actual minutes"})
	if len(run("rule.hourlyList", hrObj{})["items"].([]any)) != 1 {
		t.Fatal("hourly rules")
	}
	if r := mine(owner, "self.list", day(mon))[0].(hrObj); r["remind"] != false || r["issue"] != "pending" {
		t.Fatal(r)
	}
	for _, date := range []string{sat, sun, mon} {
		run("coverage.confirm", hrObj{"date": date, "reason": "Both feeds checked"})
	}
	for _, date := range []string{sat, sun, mon} {
		if got := mine(owner, "self.list", day(date))[0].(hrObj); got["remind"] != (date == mon) {
			t.Fatal(date, got)
		}
	}
	if len(mine(outsider, "self.list", day(mon))) != 0 {
		t.Fatal("leaked employee days")
	}
	inbox := hrObj{"filters": []any{hrObj{"key": "date", "condition": "gte", "value": sat}, hrObj{"key": "date", "condition": "lte", "value": mon}}, "page": 2, "pageSize": 1}
	checkInbox := func(want int) {
		t.Helper()
		got := decodePayload[hrObj](t, f.ok(t, owner, "attendance.self.list", inbox).Data)
		if got["total"] != float64(3) || len(got["reminders"].([]any)) != want {
			t.Fatal(got)
		}
	}
	checkInbox(1)
	run("calendar.save", hrObj{"date": sat, "label": "Company holiday", "period": "full"})
	if total := run("calendar.list", day(sat))["total"]; total != float64(1) {
		t.Fatal(total)
	}
	confirm := func(date, ordinary, holiday string) hrObj {
		t.Helper()
		row := run("monthly.list", day(date))["items"].([]any)[0].(hrObj)
		return hrObj{"date": date, "employeeId": row["employeeId"], "revision": row["revision"], "basis": row["basis"], "attendance": ordinary, "holidayWork": holiday, "reason": "Verified"}
	}
	reject("monthly.confirm", confirm(sat, "full", "full"))
	reviewed := confirm(sat, "none", "full")
	run("monthly.confirm", reviewed)
	reject("monthly.confirm", reviewed)
	run("period.calculate", month)
	closeInput := hrObj{"month": "2026-08", "version": 1}
	reject("period.close", closeInput)
	old := confirm(mon, "full", "none")
	run("calendar.save", hrObj{"date": mon, "period": "am", "label": "Morning off"})
	reject("monthly.confirm", old)
	if state := run("period.list", month)["state"]; state != "stale" {
		t.Fatal(state)
	}
	run("monthly.confirm", confirm(mon, "pm", "none"))
	run("period.calculate", month)
	if len(mine(owner, "period.mine", month)) != 0 {
		t.Fatal("unclosed period exposed")
	}
	reject("period.close", closeInput)
	closeInput["version"] = 2
	outcomes := make(chan error, 2)
	for _, key := range []string{"close-first", "close-second"} {
		go func() {
			_, err := f.callWith(t, f.root, "attendance.period.close", closeInput, key, c.OriginHumanUI)
			outcomes <- err
		}()
	}
	a, b := <-outcomes, <-outcomes
	if !(a == nil && c.Code(b) == "conflict" || b == nil && c.Code(a) == "conflict") {
		t.Fatalf("concurrent close: %v, %v", a, b)
	}
	checkInbox(0)
	reject("period.close", closeInput)
	reject("calendar.save", hrObj{"date": sat, "label": "Revised", "period": "none", "revision": 1})
	reject("period.calculate", month)
	if len(mine(outsider, "period.mine", month)) != 0 {
		t.Fatal("unrelated account read settlement")
	}
	got := mine(owner, "period.mine", month)[0].(hrObj)
	if got["days"] != "2" || got["saturdays"] != "1" || got["holidayWork"] != "1" || got["state"] != "closed" || got["target"] != "" {
		t.Fatal(got)
	}
	f.run(t, "hr.payType.assign", payTypeInput(payTypePerson(t, f, id, mon), "hourly"))
	if row := run("period.list", month)["items"].([]any)[0].(hrObj); row["days"] != "2" || row["payType"] != "monthly" {
		t.Fatal("history was rewritten", row)
	}
	date := "2026-09-01"
	run("coverage.confirm", hrObj{"date": date, "reason": "All sources checked"})
	run("calendar.save", hrObj{"date": date, "period": "full", "label": "Holiday"})
	row := run("hourly.list", day(date))["items"].([]any)[0].(hrObj)
	if row["issue"] != "hourly_pending" || len(run("monthly.list", day(date))["items"].([]any)) != 0 {
		t.Fatal(row)
	}
	hours := hrObj{"date": date, "revision": row["revision"], "basis": row["basis"], "employeeId": row["employeeId"], "reason": "Worked twice", "minutes": 450, "holidayMinutes": 120}
	reject("hourly.confirm", hours)
	hours["holidayMinutes"] = 450
	run("hourly.confirm", hours)
	row = run("period.list", hrObj{"month": "2026-09"})["items"].([]any)[0].(hrObj)
	if row["hours"] != "7:30" || row["holidayHours"] != "7:30" || row["days"] != "" || row["target"] != "" || row["pending"] != float64(29) {
		t.Fatal(row)
	}
}
