//go:build integration

package tests

import (
	"fmt"
	"testing"

	"horizon/applications/attendance"
)

// Exercise the installed plugin, gateway and isolated PostgreSQL schema.
// Only the external check-in transport is replaced. No company endpoint or
// actual HRM connection is needed or permitted for this fixture.
func TestAttendanceV2HRMReadOnlyAndIndependentCoverage(t *testing.T) {
	feed := &attendanceFeedFixture{}
	f := newAttendanceV2(t, func(p *attendance.Plugin) { feed.Checkins = p.Checkins; p.Checkins = feed })
	id := insertHRStaff(t, f)
	const day = "2026-03-09"
	input := hrObj{"from": day, "until": day}
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := f.pool.Exec(t.Context(), sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	exec(`UPDATE hr_employees SET account_id=$1 WHERE tenant_id='tenant-a' AND id::text=$2`, f.manager, id)
	f.run(t, "hr.payType.assign", payTypeInput(payTypePerson(t, f, id, day), "monthly"))
	f.run(t, "attendance.policy.save", hrObj{
		"name": "Day shift", "payType": "monthly", "effectiveDate": day, "mode": "fixed", "standardMinutes": 480,
		"windows": "09:00-18:00", "breaks": "12:00-13:00", "weekend": "double", "outingDays": 3, "overtimeStart": "18:00",
		"paidOvertime": false, "correctionDays": 5, "correctionLimit": 3, "extraCorrectionDays": 5, "extraCorrectionLimit": 3, "sharedLimit": false,
	})
	checkPending := func(want bool) {
		t.Helper()
		days := f.run(t, "attendance.day.list", hrObj{"filters": []any{hrObj{"key": "date", "condition": "eq", "value": day}}})["items"].([]any)
		if len(days) != 1 {
			t.Fatalf("expected one effective day, got %v", days)
		}
		row := days[0].(hrObj)
		if row["ruleName"] != "Day shift" || (row["issue"] == "pending") != want || want && row["remind"] != false {
			t.Fatalf("pending=%t expected, got %v", want, row)
		}
	}
	limited := f.account(t, "sources-list-only", "attendance.batch.list")
	result, err := f.call(t, limited, "attendance.hrm.sync", input)
	rejected(t, result, err, "forbidden")
	for name, in := range map[string]hrObj{"attendance.hrm.fetch": input, "attendance.hrm.record": {"snapshot": "{}"}} {
		if _, err := f.call(t, f.root, name, in); err == nil {
			t.Fatal("private adapter was exposed", name)
		}
	}
	unavailable := func() {
		t.Helper()
		result, err := f.call(t, f.root, "attendance.hrm.sync", input)
		rejected(t, result, err, "invalid")
		if got := f.run(t, "attendance.batch.list", hrObj{"source": "device"})["total"]; got != float64(0) {
			t.Fatalf("unavailable view produced a batch: %v", got)
		}
	}
	unavailable()
	exec(`CREATE TABLE fixture_hrm_punches (
 tenant_id text,organization_id bigint,employee_no text,hrm_employee_id text,
 device_id text,source_no text,punched_at timestamptz,direction text
 );
 INSERT INTO fixture_hrm_punches
 SELECT coalesce(v.tenant,o.tenant_id),o.id+v.org_delta,'EMP-100','old-person','west',v.serial,
 v.instant::timestamptz,'out'
 FROM identity_organizations o CROSS JOIN (VALUES
 (NULL,0,'serial-1','2026-03-09 10:00:00+00'),
 ('other',0,'foreign-tenant','2026-03-09 10:00:00+00'),
 (NULL,1000,'foreign-org','2026-03-09 10:00:00+00'),
 (NULL,0,'outside-window','2026-03-11 10:00:00+00')
 ) AS v(tenant,org_delta,serial,instant)
 WHERE o.tenant_id='tenant-a' AND o.status='active';
 CREATE SEQUENCE fixture_hrm_forbidden_write;
 CREATE VIEW attendance_hrm_punch_feed_v1 AS SELECT tenant_id,organization_id,employee_no,hrm_employee_id,
 device_id,source_no || nextval('fixture_hrm_forbidden_write')::text AS source_no,punched_at,direction FROM fixture_hrm_punches`)
	// A view that attempts a write must fail, even for the authorized operator.
	unavailable()
	exec(`CREATE OR REPLACE VIEW attendance_hrm_punch_feed_v1 AS SELECT * FROM fixture_hrm_punches`)
	first := f.run(t, "attendance.hrm.sync", input)
	if first["total"] != float64(1) || first["matched"] != float64(1) || first["errors"] != float64(0) || feed.reads != 0 {
		t.Fatalf("wrong scope or source: %v", first)
	}
	detail := f.run(t, "attendance.batch.get", hrObj{"id": fmt.Sprint(first["id"])})["items"].([]any)[0].(hrObj)
	if detail["sourceNo"] != "serial-1" || detail["personNo"] != "old-person" || detail["sourceType"] != "hrm" {
		t.Fatal(detail)
	}
	second := f.run(t, "attendance.hrm.sync", input)
	if second["duplicates"] != float64(1) || second["matched"] != float64(0) {
		t.Fatal("replay changed the facts", second)
	}
	checkPending(true)
	fromWecom := f.run(t, "attendance.wecom.sync", input)
	if fromWecom["matched"] != float64(1) || feed.reads != 1 {
		t.Fatalf("missing independent WeCom read: %v", fromWecom)
	}
	checkPending(false)
	exec(`UPDATE fixture_hrm_punches SET punched_at=punched_at+interval '1 minute' WHERE source_no='serial-1'`)
	corrected := f.run(t, "attendance.hrm.sync", input)
	if corrected["conflicts"] != float64(1) || corrected["matched"] != float64(0) {
		t.Fatalf("changed facts were not retained for review: %v", corrected)
	}
	checkPending(true)
	var count, original int
	err = f.pool.QueryRow(t.Context(), `SELECT count(*),count(*) FILTER (WHERE source_type='hrm' AND punched_at='2026-03-09 10:00:00+00')
 FROM attendance_punches WHERE tenant_id='tenant-a' AND employee_id::text=$1`, id).Scan(&count, &original)
	if err != nil || count != 2 || original != 1 {
		t.Fatalf("observation history changed: count=%d original=%d err=%v", count, original, err)
	}
}
