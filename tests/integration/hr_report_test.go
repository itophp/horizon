//go:build integration

package tests

import (
	"encoding/json"
	"strings"
	"testing"

	genidentity "horizon/foundation/gen/identity"
	c "horizon/foundation/kernel/capability/contracts"
	"horizon/foundation/system/identity"
)

func TestHRMonthlyReport(t *testing.T) {
	const action = "hr.report.monthly"
	f := newHire(t)
	row := func(n int, no, date, job string) hrObj {
		return hrObj{"rowId": n, "values": hrObj{
			"employeeNo": no, "name": "Private Name", "actualDate": date, "job": job, "grade": "G1",
			"employment": "Full time", "departmentId": f.production, "supervisorId": f.manager,
		}}
	}
	receipts := f.run(t, "hr.employee.import", hrObj{"rows": []any{
		row(1, "private-1", "2022-02-28", "Operator"),
		row(2, "private-2", "2024-01-31", "Operator"),
		row(3, "private-3", "2024-02-01", "Operator"),
		row(4, "private-4", "2024-02-29", "Trainee"),
		row(5, "private-5", "2021-03-01", "Operator"),
	}})["rows"].([]any)

	// One inactive job still matches a legacy assignment. A duplicate grade
	// name cannot split or double-count an employee.
	var gradeID int64
	err := f.pool.QueryRow(t.Context(), `WITH created AS (
 INSERT INTO hr_catalog_entries(tenant_id,organization_id,kind,code,name,active)
 SELECT d.tenant_id,d.organization_id,v.* FROM identity_departments d CROSS JOIN (VALUES
 ('job','J1','Operator',true),('job','J2','Lead',false),
 ('grade','A','G1',true),('grade','B','G1',false)
 ) AS v(kind,code,name,active) WHERE d.tenant_id='tenant-a' AND d.id=$1 RETURNING id,code
 ) SELECT id FROM created WHERE code='B'`, f.production).Scan(&gradeID)
	if err != nil {
		t.Fatal(err)
	}

	// Simulate historical assignments without re-running five years of approvals.
	// A later transfer changes today's row. February must still use its own version.
	movement := func(row int, kind, date, stage string, patch hrObj) {
		t.Helper()
		id := receipts[row-1].(hrObj)["employeeId"].(string)
		_, err := f.pool.Exec(t.Context(), `WITH movement AS (
 INSERT INTO hr_changes(tenant_id,employee_id,employee_revision,owner_id,kind,effective_date,stage,
     previous_assignment,proposed_assignment,details)
 SELECT tenant_id,id,assignment_revision,owner_id,$2,$3::text::date,$4,assignment,assignment||$5::jsonb,'{}'
 FROM hr_employees WHERE tenant_id='tenant-a' AND id::text=$1
 RETURNING tenant_id,employee_id,kind,stage,proposed_assignment
)
UPDATE hr_employees e SET assignment=m.proposed_assignment,revision=e.revision+1,assignment_revision=e.revision+1,
 status=CASE m.kind WHEN 'departure' THEN 'departed' WHEN 'regularization' THEN 'regular' ELSE e.status END
FROM movement m WHERE m.tenant_id=e.tenant_id AND m.employee_id=e.id AND m.stage='applied'`, id, kind, date, stage, patch)
		if err != nil {
			t.Fatal(err)
		}
	}
	movement(5, "departure", "2021-03-31", "applied", hrObj{})
	movement(2, "departure", "2024-02-01", "applied", hrObj{})
	movement(3, "departure", "2024-02-02", "submitted", hrObj{})
	movement(4, "departure", "2024-03-01", "applied", hrObj{})
	movement(1, "regularization", "2024-02-01", "applied", hrObj{})
	movement(1, "transfer", "2024-02-29", "applied", hrObj{"job": "Interim"})
	movement(1, "transfer", "2024-02-29", "applied", hrObj{"departmentId": f.hrDept, "job": "Lead", "gradeId": gradeID, "grade": "Historical grade name"})
	movement(1, "transfer", "2024-03-01", "applied", hrObj{"departmentId": f.production, "job": "Operator"})

	reader := f.account(t, "hr-reports-only", action)
	february := hrObj{"month": "2024-02"}
	report := decodePayload[hrObj](t, f.ok(t, reader, action, february).Data)
	if report["month"] != "2024-02" || report["start"] != "2024-02-01" || report["cutoff"] != "2024-02-29" {
		t.Fatalf("incorrect reporting window: %+v", report)
	}
	for field, value := range map[string]float64{
		"opening": 2, "hires": 2, "regularizations": 1, "transfers": 2, "departures": 1, "closing": 3,
		"average": 2.5, "turnover": 40,
	} {
		if report[field] != value {
			t.Errorf("%s = %v, want %v", field, report[field], value)
		}
	}
	for name, counts := range map[string]map[string]float64{
		"departments": {"Production": 2, "HR": 1}, "jobs": {"Operator": 1, "Lead": 1, "": 1},
		"grades": {"": 2, "G1": 1}, "tenure": {"0": 2, "2": 1},
	} {
		rows := report[name].([]any)
		if len(rows) != len(counts) {
			t.Fatalf("unexpected %s rows: %+v", name, rows)
		}
		for i, raw := range rows {
			r := raw.(hrObj)
			label := r["label"].(string)
			n, ok := counts[label]
			if !ok || r["count"] != n || r["share"] != map[float64]float64{1: 33.33, 2: 66.67}[n] || r["id"] != float64(i+1) {
				t.Fatalf("incorrect %s bucket: %+v", name, r)
			}
			if (label == "G1" && r["code"] != "B") || (label == "Lead" && r["code"] != "J2") {
				t.Fatalf("disabled catalog reference lost: %+v", r)
			}
			delete(counts, label)
		}
	}
	raw, err := json.Marshal(report)
	if err != nil || strings.Contains(string(raw), "Private Name") || strings.Contains(string(raw), "private-") || strings.Contains(string(raw), "employeeId") {
		t.Fatalf("monthly report exposed personnel details: %s, %v", raw, err)
	}
	january := f.run(t, action, hrObj{"month": "2024-01"})
	if jobs := january["jobs"].([]any); len(jobs) != 1 || jobs[0].(hrObj)["code"] != "J1" || jobs[0].(hrObj)["count"] != float64(2) {
		t.Fatalf("pre-transfer snapshot lost: %+v", january)
	}
	today := f.run(t, "hr.employee.get", hrObj{"id": receipts[0].(hrObj)["employeeId"]})["today"].(string)
	current := f.run(t, action, hrObj{})
	if report["latestMonth"] != today[:7] || current["month"] != today[:7] || current["cutoff"] != today || current["closing"] != float64(2) {
		t.Fatalf("current report did not use workspace date: %+v", current)
	}
	zero := f.run(t, action, hrObj{"month": "2021-03"})
	if _, shown := zero["turnover"]; shown || zero["average"] != float64(0) || zero["departures"] != float64(1) || len(zero["jobs"].([]any)) != 0 {
		t.Fatalf("zero average must leave turnover undefined: %+v", zero)
	}
	for month, reason := range map[string]string{"2024-13": "hrMonth", "2999-01": "hrFutureMonth"} {
		res, err := f.call(t, reader, action, hrObj{"month": month})
		if c.Code(err) != "invalid" || res == nil || res.Issue == nil || res.Issue.Reason != reason {
			t.Fatalf("invalid month %q returned %+v, %v", month, res, err)
		}
	}

	own := f.account(t, "hr-report-owner")
	seedTenantRole(t, f.pool, "tenant-a", "hr-report-own", f.root.id, own.id, []*genidentity.PermissionGrant{
		{Permission: action, Effect: "allow", Scope: "OWN"},
	})
	principal, err := f.iam.PrincipalForTask(t.Context(), "tenant-a", own.id)
	if err != nil {
		t.Fatal(err)
	}
	own.ctx = identity.WithPrincipal(t.Context(), principal)
	for _, actor := range []projectActor{own, f.account(t, "hr-roster-only", "hr.employee.list")} {
		if _, err := f.call(t, actor, action, february); c.Code(err) != "forbidden" {
			t.Fatalf("monthly summary permitted without an organization-wide grant: %v", err)
		}
	}
	if _, err := f.callWith(t, reader, action, february, "agent-report", c.OriginAgent); c.Code(err) != "forbidden" {
		t.Fatalf("monthly report exposed to agent: %v", err)
	}
	other := decodePayload[hrObj](t, f.ok(t, f.foreignHR(t), action, february).Data)
	if other["opening"] != float64(0) || other["hires"] != float64(0) || other["closing"] != float64(0) || len(other["departments"].([]any)) != 0 {
		t.Fatalf("cross-tenant aggregation: %+v", other)
	}
}
