//go:build integration

package tests

import (
	"maps"
	"strings"
	"testing"

	approval "horizon/applications/approval/port"
	c "horizon/foundation/kernel/capability/contracts"
)

func publishAttendanceTemplate(t *testing.T, f *hireFixture) {
	t.Helper()
	var org int64
	if err := f.pool.QueryRow(t.Context(), `SELECT organization_id FROM identity_departments WHERE tenant_id='tenant-a' AND id=$1`, f.hrDept).Scan(&org); err != nil {
		t.Fatal(err)
	}
	fields := []any{}
	for _, key := range []string{"caseNo", "kind", "date", "period", "reason", "time", "direction"} {
		typ := "text"
		if key == "date" {
			typ = "date"
		}
		if key == "reason" {
			typ = "textarea"
		}
		fields = append(fields, hrObj{"key": key, "type": typ, "label": key, "required": key != "direction" && key != "time"})
	}
	design := hrObj{"title": "考勤申请", "templateCode": "ATTENDANCE_REQUEST", "groupName": "考勤", "icon": "users", "fields": fields,
		"summaryFields": []any{"kind", "date", "period"}, "organizationIds": []any{org},
		"branches": []any{hrObj{"id": "attendance", "name": "考勤", "when": hrObj{"organizationId": org, "departmentId": 0}, "nodes": []any{
			hrObj{"nodeId": "production", "name": "生产", "selector": "account", "mode": "single", "accountId": f.manager},
			hrObj{"nodeId": "hr", "name": "人事", "selector": "account", "mode": "single", "accountId": f.hrManager},
		}, "cc": []any{}}}}
	create := hrObj{"design": design, "requestId": "att-template"}
	res, err := f.callWith(t, f.root, "approval.template.create", create, "att-template", c.OriginHumanUI)
	succeeded(t, res, err)
	draft := f.run(t, "approval.template.get", hrObj{"templateCode": "ATTENDANCE_REQUEST"})
	publish := hrObj{"design": draft["design"], "requestId": "att-publish", "expectedRevision": draft["revision"]}
	res, err = f.callWith(t, f.root, "approval.template.publish", publish, "att-publish", c.OriginHumanUI)
	succeeded(t, res, err)
}

func TestAttendanceRequestBindingAndReversal(t *testing.T) {
	f := newAttendance(t)
	const day = "2026-03-09"
	data := f.profile()
	for _, key := range []string{"plannedDate", "mobile", "idNumber", "family"} {
		delete(data, key)
	}
	data["actualDate"], data["departmentId"] = "2026-03-07", f.hrDept
	staff := f.run(t, "hr.employee.import", hrObj{"rows": []any{hrObj{"rowId": 1, "values": data}}})
	id := staff["rows"].([]any)[0].(hrObj)["employeeId"].(string)
	if _, err := f.pool.Exec(t.Context(), `UPDATE hr_employees SET account_id=$1 WHERE tenant_id='tenant-a' AND id::text=$2`, f.root.id, id); err != nil {
		t.Fatal(err)
	}
	f.run(t, "hr.payType.assign", payTypeInput(payTypePerson(t, f, id, day), "monthly"))
	f.run(t, "attendance.rule.monthlySave", hrObj{"effectiveDate": day, "description": "Company", "splitTime": "13:00"})
	preview := f.run(t, "attendance.device.preview", attendanceDeviceFile("EMP-100,A,0005,2026-03-09 09:00:00,in,005"))
	f.run(t, "attendance.device.commit", hrObj{"batchId": preview["id"]})
	f.run(t, "attendance.coverage.confirm", hrObj{"date": day, "reason": "verified"})
	daily := func() hrObj {
		t.Helper()
		rows := f.run(t, "attendance.self.list", hrObj{"filters": []any{hrObj{"key": "date", "condition": "eq", "value": day}}})["items"].([]any)
		if len(rows) != 1 {
			t.Fatal(rows)
		}
		return rows[0].(hrObj)
	}
	if r := daily(); r["issue"] != "missing_out" || r["remind"] != true {
		t.Fatal(r)
	}
	request := hrObj{"date": day, "kind": "correction", "period": "pm", "direction": "out", "time": "18:00", "reason": "reader unavailable"}
	if _, err := f.call(t, f.root, "attendance.request.preview", request); err == nil {
		t.Fatal("unpublished template accepted")
	}
	publishAttendanceTemplate(t, f)
	f.run(t, "attendance.request.preview", request)
	latest := func() hrObj {
		t.Helper()
		rows := f.run(t, "attendance.request.list", hrObj{})["items"].([]any)
		if len(rows) != 1 {
			t.Fatal(rows)
		}
		return rows[0].(hrObj)
	}
	row := latest()
	if row["stage"] != "preview" || !strings.Contains(row["route"].(string), "HR Lead") || row["time"] != "18:00" {
		t.Fatal(row)
	}
	submit := hrObj{"id": row["id"], "revision": row["revision"], "previewId": "other"}
	if _, err := f.call(t, f.root, "attendance.request.submit", submit); err == nil {
		t.Fatal("substituted preview accepted")
	}
	submit["previewId"] = row["previewId"]
	stranger := approvalMember(t, f.projectHarness, "other-attendee")
	if _, err := f.call(t, stranger, "attendance.request.submit", submit); err == nil {
		t.Fatal("another employee submitted the request")
	}
	if _, err := f.call(t, f.foreignHR(t), "attendance.request.submit", submit); err == nil {
		t.Fatal("cross-tenant submission")
	}
	if _, err := f.call(t, f.root, "attendance.request.reserve", hrObj{"id": row["id"], "revision": row["revision"], "previewId": row["previewId"], "submissionKey": "forged"}); c.Code(err) != "forbidden" {
		t.Fatalf("private step: %v", err)
	}
	for i := range 2 {
		res, err := f.callWith(t, f.root, "attendance.request.submit", submit, "submit-attendance", c.OriginHumanUI)
		succeeded(t, res, err)
		if res.Replayed != (i == 1) || f.remote.submits != 1 {
			t.Fatalf("replay %d, issued %d", i, f.remote.submits)
		}
	}
	row = latest()
	if row["stage"] != "submitted" || strings.Contains(daily()["punches"].(string), "18:00") {
		t.Fatal("receipt applied before approval", row)
	}
	sync := hrObj{"id": row["id"], "revision": row["revision"]}
	if _, err := f.call(t, stranger, "attendance.request.sync", sync); err == nil {
		t.Fatal("stranger refreshed the receipt")
	}
	refresh := func() {
		t.Helper()
		f.run(t, "attendance.request.sync", sync)
		if err := f.worker.SyncPending(t.Context(), f.gw, "tenant-a"); err != nil {
			t.Fatal(err)
		}
	}
	for range 2 {
		refresh()
		if row = latest(); row["stage"] != "approved" {
			t.Fatal(row)
		}
		if r := daily(); r["issue"] != "clear" || strings.Count(r["punches"].(string), "18:00") != 1 {
			t.Fatal(r)
		}
	}
	checkAttendanceReceipt(t, f, row["id"].(string), stranger.id)
	f.remote.detail.Status = 6
	refresh()
	if row = latest(); row["stage"] != "revoked" {
		t.Fatal(row)
	}
	if r := daily(); r["issue"] != "missing_out" || strings.Contains(r["punches"].(string), "18:00") {
		t.Fatal(r)
	}
	var count int
	if err := f.pool.QueryRow(t.Context(), `SELECT count(*) FROM attendance_punches WHERE tenant_id='tenant-a' AND employee_id::text=$1`, id).Scan(&count); err != nil || count != 1 {
		t.Fatalf("modified original records %d %v", count, err)
	}
}

func checkAttendanceReceipt(t *testing.T, f *hireFixture, id string, stranger int64) {
	t.Helper()
	ctx := t.Context()
	tx, err := f.pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx)
	var binding approval.ReceiptBinding
	if err := tx.QueryRow(ctx, `SELECT submission_key,applicant_id,approval FROM attendance_requests
 WHERE tenant_id='tenant-a' AND id::text=$1`, id).Scan(&binding.Key, &binding.Applicant, &binding.Expected); err != nil {
		t.Fatal(err)
	}
	check := func(tenant string, b approval.ReceiptBinding, allowed bool) {
		t.Helper()
		receipts, err := approval.BoundReceipts(ctx, tx, tenant, []approval.ReceiptBinding{b})
		if err != nil || (receipts[b.Key].Business == "approved") != allowed {
			t.Fatalf("approval binding allowed=%v, receipt count=%d, error=%v", allowed, len(receipts), err)
		}
	}
	check("tenant-a", binding, true)
	check("tenant-b", binding, false)
	other := binding
	other.Applicant = stranger
	check("tenant-a", other, false)
	other = binding
	other.Expected = maps.Clone(binding.Expected)
	other.Expected["previewId"] = "another-preview"
	check("tenant-a", other, false)
	other.Expected = maps.Clone(binding.Expected)
	values := maps.Clone(binding.Expected["values"].(hrObj))
	values["time"] = "23:59"
	other.Expected["values"] = values
	check("tenant-a", other, false)
}
