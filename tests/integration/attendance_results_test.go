//go:build integration

package tests

import (
	"fmt"
	"strconv"
	"strings"
	"testing"

	c "horizon/foundation/kernel/capability/contracts"
)

// A one-day employment month makes the month and the dated result comparable.
// All user actions go through the installed Gateway. The HRM fixture is local.
func TestAttendanceV2ResultsFeedbackAndReconfirmation(t *testing.T) {
	f := newAttendanceV2(t)
	owner := f.account(t, "attendance-owner")
	other := f.account(t, "attendance-other")
	const date = "2026-08-31" // Monday
	month := hrObj{"month": date[:7]}
	day := hrObj{"filters": []any{hrObj{"key": "date", "condition": "eq", "value": date}}}
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := f.pool.Exec(t.Context(), sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	profile := f.profile()
	for _, key := range []string{"mobile", "plannedDate", "family", "idNumber"} {
		delete(profile, key)
	}
	profile["actualDate"] = date
	imported := f.run(t, "hr.employee.import", hrObj{"rows": []any{hrObj{"rowId": 1, "values": profile}}})
	id := imported["rows"].([]any)[0].(hrObj)["employeeId"].(string)
	employee, err := strconv.ParseInt(id, 10, 64)
	if err != nil {
		t.Fatal(err)
	}
	exec(`UPDATE hr_employees SET account_id=$1 WHERE tenant_id='tenant-a' AND id=$2`, owner.id, employee)
	f.run(t, "hr.payType.assign", payTypeInput(payTypePerson(t, f, id, date), "monthly"))
	rows := func(actor projectActor, name string, input hrObj) []any {
		t.Helper()
		result := f.ok(t, actor, "attendance."+name, input)
		return decodePayload[hrObj](t, result.Data)["items"].([]any)
	}
	one := func(actor projectActor, name string, input hrObj) hrObj {
		t.Helper()
		items := rows(actor, name, input)
		if len(items) != 1 {
			t.Fatalf("%s: expected one item, got %v", name, items)
		}
		return items[0].(hrObj)
	}
	reject := func(actor projectActor, name string, input hrObj, code string) {
		t.Helper()
		res, err := f.call(t, actor, "attendance."+name, input)
		rejected(t, res, err, code)
	}
	policy := hrObj{
		"name": "Regular", "payType": "monthly", "employeeId": employee, "effectiveDate": date,
		"mode": "fixed", "windows": "09:00-12:00,13:00-18:00", "breaks": "12:00-13:00", "standardMinutes": 480,
		"weekend": "double", "outingDays": 3, "overtimeStart": "18:00", "paidOvertime": true,
		"correctionDays": 3, "correctionLimit": 2, "extraCorrectionDays": 5, "extraCorrectionLimit": 3, "sharedLimit": false,
	}
	for name, input := range map[string]hrObj{
		"policy.save": policy, "day.list": day, "feedback.list": day, "report.list": month,
	} {
		reject(owner, name, input, "forbidden")
	}
	f.run(t, "attendance.policy.save", policy)
	reject(f.root, "policy.save", policy, "conflict")
	// The new calendar records make-up days without changing the pinned
	// holiday-only reader's enum or exposing an invalid value to it.
	f.run(t, "attendance.calendar.revise", hrObj{"date": "2026-08-29", "label": "Working Saturday", "period": "makeup"})
	calendar := hrObj{"filters": []any{hrObj{"key": "date", "condition": "eq", "value": "2026-08-29"}}}
	if one(f.root, "calendar.entries", calendar)["period"] != "makeup" || len(rows(f.root, "calendar.list", calendar)) != 0 {
		t.Fatal("calendar version mismatch")
	}
	if row := one(f.root, "policy.list", hrObj{}); row["employeeId"] != float64(employee) || row["correctionLimit"] != float64(2) ||
		row["extraCorrectionLimit"] != float64(3) || row["sharedLimit"] != false {
		t.Fatal("employee policy not preserved", row)
	}
	if row := one(owner, "day.mine", day); row["ruleName"] != "Regular" || row["issue"] != "pending" || row["remind"] != false {
		t.Fatal("incomplete sources prompted an employee", row)
	}
	f.run(t, "attendance.coverage.confirm", hrObj{"date": date, "reason": "Verified both sources"})
	if row := one(owner, "day.mine", day); row["issue"] != "no_card" || row["remind"] != true {
		t.Fatal("expected a provisional reminder", row)
	}
	// HRM feeds are read in the workspace's Asia/Shanghai time zone. One
	// continuous pair straddles an unpaid break and includes one extra hour.
	exec(`CREATE TABLE fixture_results_hrm (
        tenant_id text,organization_id bigint,employee_no text,hrm_employee_id text,
        device_id text,source_no text,punched_at timestamptz,direction text);
        CREATE VIEW attendance_hrm_punch_feed_v1 AS SELECT * FROM fixture_results_hrm;
        INSERT INTO fixture_results_hrm
        SELECT tenant_id,organization_id,employee_no,'legacy-person','west','first',
            '2026-08-31 09:00:00+08'::timestamptz,'in'
        FROM hr_employees WHERE tenant_id='tenant-a' AND employee_no='EMP-100'`)
	sync := func() hrObj {
		t.Helper()
		return f.run(t, "attendance.hrm.sync", hrObj{"from": date, "until": date})
	}
	if got := sync(); got["matched"] != float64(1) {
		t.Fatal(got)
	}
	mine := one(owner, "day.mine", day)
	if mine["issue"] != "missing_out" || mine["actual"] != "0:00" || mine["remind"] != true {
		t.Fatal("one punch should not generate work", mine)
	}
	for _, key := range []string{"employeeId", "returnable", "leaveBasis"} {
		if _, ok := mine[key]; ok {
			t.Fatal("manager field in personal calendar", key)
		}
	}
	managed := one(f.root, "day.list", day)
	if managed["employeeId"] != float64(employee) || managed["issue"] != mine["issue"] {
		t.Fatal("inconsistent employee and management calendars", managed)
	}
	report := one(owner, "report.mine", month)
	if report["confirmation"] != "pending" || report["hours"] != "0:00" || report["payType"] != "monthly" {
		t.Fatal(report)
	}
	basis := report["basis"]
	confirm := hrObj{"month": date[:7], "basis": basis}
	question := hrObj{"date": date, "basis": basis, "reason": "My exit was at 19:00"}
	reject(other, "report.confirm", confirm, "conflict")
	reject(other, "feedback.create", question, "conflict")
	reject(owner, "feedback.create", hrObj{"date": "2026-08-30", "basis": basis, "reason": "Before hire"}, "invalid")
	f.ok(t, owner, "attendance.feedback.create", question)
	inquiry := one(f.root, "feedback.list", day)
	if inquiry["reason"] != question["reason"] || inquiry["reply"] != "" || inquiry["revision"] != float64(1) {
		t.Fatal(inquiry)
	}
	reply := hrObj{"id": inquiry["id"], "revision": inquiry["revision"], "reply": "Rechecking the clock feed"}
	reject(owner, "feedback.reply", reply, "forbidden")
	f.run(t, "attendance.feedback.reply", reply)
	reject(f.root, "feedback.reply", reply, "conflict")
	if got := one(owner, "feedback.mine", day); got["reply"] != reply["reply"] || got["revision"] != float64(2) {
		t.Fatal(got)
	}
	for name, input := range map[string]hrObj{"feedback.mine": day, "day.mine": day, "report.mine": month} {
		if leaked := rows(other, name, input); len(leaked) != 0 {
			t.Fatalf("%s leaked to another employee: %v", name, leaked)
		}
	}
	result, err := f.callWith(t, f.root, "attendance.report.list", month, "forbid-private-attendance", c.OriginAgent)
	rejected(t, result, err, "forbidden")
	f.ok(t, owner, "attendance.report.confirm", confirm)
	checkConfirmed := func(basis any) {
		t.Helper()
		if got := one(owner, "report.mine", month); got["confirmation"] != "confirmed" || got["basis"] != basis || got["difference"] != "" {
			t.Fatal("unchanged result lost its confirmation", got)
		}
	}
	checkConfirmed(basis)
	if got := sync(); got["duplicates"] != float64(1) || got["matched"] != float64(0) {
		t.Fatal(got)
	}
	checkConfirmed(basis)
	exec(`INSERT INTO fixture_results_hrm
        SELECT tenant_id,organization_id,employee_no,hrm_employee_id,device_id,'exit',
            '2026-08-31 19:00:00+08'::timestamptz,'out'
        FROM fixture_results_hrm WHERE source_no='first'`)
	if got := sync(); got["matched"] != float64(1) || got["duplicates"] != float64(1) {
		t.Fatal(got)
	}
	current := one(owner, "day.mine", day)
	if current["issue"] != "clear" || current["remind"] != false || current["normal"] != "8:00" ||
		current["actual"] != "9:00" || current["extra"] != "1:00" {
		t.Fatal("late exit not included exactly once", current)
	}
	changed := one(owner, "report.mine", month)
	if changed["confirmation"] != "changed" || changed["basis"] == basis || !strings.Contains(fmt.Sprint(changed["difference"]), date) ||
		changed["hours"] != "9:00" || changed["days"] != "1" || changed["billable"] != "1:00" || changed["fullAttendance"] != "yes" {
		t.Fatal("expected an updated month and dated difference", changed)
	}
	reject(owner, "report.confirm", confirm, "conflict")
	reject(owner, "feedback.create", question, "conflict")
	confirm["basis"] = changed["basis"]
	f.ok(t, owner, "attendance.report.confirm", confirm)
	checkConfirmed(changed["basis"])
	if got := one(f.root, "report.list", month); got["basis"] != changed["basis"] || got["confirmation"] != "confirmed" {
		t.Fatal(got)
	}
}
