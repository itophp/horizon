//go:build integration

package tests

import (
	"encoding/json"
	"strings"
	"testing"
)

// The fixture supplies the immutable records normally written by approval
// and its callback worker. No external system or clock is contacted.
func TestAttendanceV2ApprovedIntervalsAndClosedDifference(t *testing.T) {
	f := newAttendanceV2(t)
	const date = "2026-08-31"
	profile := f.profile()
	for _, k := range []string{"mobile", "plannedDate", "family", "idNumber"} {
		delete(profile, k)
	}
	profile["actualDate"] = date
	profile["departmentId"] = f.hrDept
	imported := f.run(t, "hr.employee.import", hrObj{"rows": []any{hrObj{"rowId": 1, "values": profile}}})
	id := imported["rows"].([]any)[0].(hrObj)["employeeId"].(string)
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := f.pool.Exec(t.Context(), sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	exec(`UPDATE hr_employees SET account_id=$1 WHERE tenant_id='tenant-a' AND id::text=$2`, f.root.id, id)
	f.run(t, "hr.payType.assign", payTypeInput(payTypePerson(t, f, id, date), "monthly"))
	policy := hrObj{"name": "Monthly", "payType": "monthly", "effectiveDate": date, "mode": "fixed", "standardMinutes": 480,
		"windows": "09:00-12:00,13:00-18:00", "breaks": "12:00-13:00", "weekend": "double", "outingDays": 1,
		"overtimeStart": "18:00", "paidOvertime": true, "correctionDays": 2, "correctionLimit": 2, "extraCorrectionDays": 4, "extraCorrectionLimit": 2, "sharedLimit": true}
	f.run(t, "attendance.policy.save", policy)
	f.run(t, "attendance.coverage.confirm", hrObj{"date": date, "reason": "Complete"})
	var version int64
	err := f.pool.QueryRow(t.Context(), `WITH template AS (
 INSERT INTO approval_templates(tenant_id,owner_id,template_code,title,revision,design)
 VALUES ('tenant-a',$1,'ATT_FACT','Attendance',1,'{}') RETURNING id)
 INSERT INTO approval_template_versions(tenant_id,template_id,version,design)
 SELECT 'tenant-a',id,1,'{"fields":[{"key":"abs","type":"vacation"},{"key":"away","type":"out","unit":"hour"},{"key":"extra","type":"overtime","unit":"hour"},{"key":"pin","type":"punch"}]}'::jsonb FROM template RETURNING id`, f.root.id).Scan(&version)
	if err != nil {
		t.Fatal(err)
	}
	save := func(key, status string, values hrObj) {
		t.Helper()
		snap := hrObj{"applicantId": f.root.id, "departmentId": f.hrDept, "configRevision": 1, "submissionStatus": "accepted", "syncStatus": "synced", "externalTemplateId": "verified", "detail": hrObj{"businessStatus": status, "sequence": 1}, "values": values,
			"vacations": []any{hrObj{"Key": "personal", "Label": "事假"}}}
		exec(`INSERT INTO approval_instances(id,tenant_id,applicant_id,version_id,connection_key,external_no,snapshot) VALUES ($1,'tenant-a',$2,$3,'clock-test',$1,$4)`, key, f.root.id, version, snap)
		exec(`INSERT INTO approval_submissions(tenant_id,instance_id,request_id,receipt)
  VALUES('tenant-a',$1,$1,jsonb_build_object('instanceId',$1::text,'externalNo',$1::text,'submissionStatus','accepted'))`, key)
	}
	save("leave", "approved", hrObj{"abs": hrObj{"unit": "hour", "leaveKey": "personal", "begin": date + "T09:00", "end": date + "T11:00", "seconds": 7200}, "reason": "PRIVATE-FORM"})
	save("work", "approved", hrObj{"away": hrObj{"begin": date + "T11:00", "end": date + "T20:00", "seconds": 28800}})
	save("plan", "approved", hrObj{"extra": hrObj{"begin": date + "T18:00", "end": date + "T20:00", "seconds": 7200}})
	save("pending", "pending", hrObj{"pin": hrObj{"time": date + "T07:00", "direction": "in", "reason": "PRIVATE-PUNCH"}})
	save("skipped", "approved", hrObj{"abs": hrObj{"unit": "hour", "leaveKey": "personal", "begin": date + "T13:00", "end": "2026-09-01T10:00", "days": []any{hrObj{"date": date, "seconds": 0}, hrObj{"date": "2026-09-01", "seconds": 3600}}}})
	day := hrObj{"filters": []any{hrObj{"key": "date", "condition": "eq", "value": date}}}
	month := hrObj{"month": "2026-08"}
	first := func(action string, in hrObj) hrObj {
		t.Helper()
		rows := f.run(t, "attendance."+action, in)["items"].([]any)
		if len(rows) != 1 {
			t.Fatal(action, rows)
		}
		data, err := json.Marshal(rows)
		if err != nil || strings.Contains(string(data), "PRIVATE-") {
			t.Fatal("raw approval text in result", err)
		}
		return rows[0].(hrObj)
	}
	d := first("day.list", day)
	if d["actual"] != "8:00" || d["extra"] != "2:00" || d["returnable"] != true || d["corrections"] != "" {
		t.Fatal(d)
	}
	bill := first("report.mine", month)
	if bill["personal"] != "2:00" || bill["net"] != "0:00" || bill["offset"] != "2:00" || bill["billable"] != "0:00" {
		t.Fatal(bill)
	}
	shorten := hrObj{"employeeId": d["employeeId"], "date": date, "endTime": "10:00", "basis": d["leaveBasis"]}
	f.run(t, "attendance.leave.shorten", shorten)
	if _, err := f.call(t, f.root, "attendance.leave.shorten", shorten); err == nil {
		t.Fatal("stale leave accepted")
	}
	now := first("report.mine", month)
	// With no work yet from 10 to 11, one of the two evening hours goes
	// towards the ordinary obligation and the other offsets personal leave.
	if now["personal"] != "1:00" || now["offset"] != "1:00" || now["normal"] != "7:00" || now["hours"] != "8:00" || now["billable"] != "0:00" {
		t.Fatal(now)
	}
	// The employee has no card from 10 to 11. The cancellation must not
	// create work for that hour, so close only after verified work arrives.
	save("return", "approved", hrObj{"away": hrObj{"begin": date + "T10:00", "end": date + "T11:00", "seconds": 3600}})
	report := first("report.mine", month)
	if report["personal"] != "1:00" || report["offset"] != "1:00" || report["billable"] != "1:00" || report["hours"] != "9:00" {
		t.Fatal(report)
	}
	f.run(t, "attendance.report.confirm", hrObj{"month": month["month"], "basis": report["basis"]})
	f.run(t, "attendance.period.calculate", month)
	f.run(t, "attendance.period.close", hrObj{"month": month["month"], "version": 1})
	exec(`UPDATE approval_instances SET snapshot=jsonb_set(snapshot,'{detail,businessStatus}','"cancelled"') WHERE tenant_id='tenant-a' AND id='work'`)
	if row := first("day.mine", day); row["actual"] != "1:00" || row["extra"] != "0:00" {
		t.Fatal(row)
	}
	changed := first("report.mine", month)
	if changed["confirmation"] != "closed" || changed["hours"] != report["hours"] || !strings.Contains(changed["difference"].(string), date) {
		t.Fatal(changed)
	}
}
