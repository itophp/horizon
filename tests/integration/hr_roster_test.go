//go:build integration

package tests

import (
	"encoding/json"
	"strconv"
	"strings"
	"testing"
	"time"

	genidentity "horizon/foundation/gen/identity"
	c "horizon/foundation/kernel/capability/contracts"
	"horizon/foundation/system/identity"
)

func TestHRRoster(t *testing.T) {
	f := newHire(t)
	row := func(id int, code string) hrObj {
		return hrObj{"rowId": id, "values": hrObj{
			"employeeNo": code, "name": "Imported " + code, "actualDate": "2020-03-04", "departmentId": f.production,
			"supervisorId": f.manager, "job": "Operator", "employment": "Permanent", "category": "Production",
			"employer": "Private employer",
		}}
	}
	batch := hrObj{"rows": []any{row(1, "001"), row(2, "OPS-2"), row(3, "OPS-3"), row(4, "OPS-4")}}
	imported, err := f.callWith(t, f.root, "hr.employee.import", batch, "roster-import", c.OriginAgent)
	succeeded(t, imported, err)
	if len(imported.EventIDs) != 4 {
		t.Fatalf("expected one event per employee, got %v", imported.EventIDs)
	}
	again, err := f.callWith(t, f.root, "hr.employee.import", batch, "roster-import", c.OriginHumanUI)
	if err != nil || !again.Replayed || len(again.EventIDs) != 4 {
		t.Fatal("replayed import", err, again)
	}
	fail, err := f.call(t, f.root, "hr.employee.import", hrObj{"rows": []any{row(1, "must-rollback"), row(2, "ops-2")}})
	rejected(t, fail, err, "conflict")
	bad := row(1, "bad-dept")
	bad["values"].(hrObj)["departmentId"] = 100000000
	if _, err = f.call(t, f.root, "hr.employee.import", hrObj{"rows": []any{bad}}); err == nil {
		t.Fatal("accepted an invalid department")
	}
	badSupervisor := row(2, "bad-supervisor")
	badSupervisor["values"].(hrObj)["supervisorId"] = 100000000
	if _, err = f.call(t, f.root, "hr.employee.import", hrObj{"rows": []any{row(1, "valid"), badSupervisor}}); err == nil {
		t.Fatal("accepted a batch with an invalid supervisor")
	}
	if _, err = f.call(t, f.root, "hr.employee.import", hrObj{"rows": []any{row(1, "valid"), row(1, "duplicate-key")}}); err == nil {
		t.Fatal("accepted duplicate source rows")
	}
	importOnly := f.account(t, "hr-import-only", "hr.employee.import")
	fail, err = f.call(t, importOnly, "hr.employee.import", hrObj{"rows": []any{row(1, "no-directory")}})
	rejected(t, fail, err, "forbidden")
	var count int
	err = f.pool.QueryRow(t.Context(), `SELECT count(*) FROM hr_employees WHERE tenant_id='tenant-a' AND account_id IS NULL AND onboarding_id IS NULL AND provision->>'state'='none'`).Scan(&count)
	if err != nil || count != 4 || f.writer.creates != 0 {
		t.Fatalf("unexpected imported records: %d %v", count, err)
	}
	response := decodePayload[hrObj](t, imported.Data)["rows"].([]any)
	first := response[0].(hrObj)["employeeId"].(string)
	record := f.run(t, "hr.employee.get", hrObj{"id": first})
	if record["employeeNo"] != "001" || record["status"] != "active" || record["onboardingId"] != "" {
		t.Fatal("import changed the identifier or linked a hiring case")
	}
	today, err := time.Parse(time.DateOnly, record["today"].(string))
	if err != nil {
		t.Fatal(err)
	}
	for i, difference := range []int{-1, 7, 8} {
		due := today.AddDate(0, 0, difference).Format(time.DateOnly)
		f.run(t, "hr.probation.plan", hrObj{"id": response[i].(hrObj)["employeeId"], "revision": 1, "status": "probation", "probationDue": due, "goals": "Private goals"})
	}
	f.run(t, "hr.lifecycle.request", hrObj{"id": first, "revision": 2, "kind": "departure", "type": "Resignation", "reason": "Private reason", "effectiveDate": record["today"]})
	list := func(view string) hrObj { return f.run(t, "hr.employee.list", hrObj{"view": view}) }
	dashboard := list("dashboard")
	for key, want := range map[string]int{"total": 2, "current": 4, "probation": 3, "active": 1, "due": 1, "late": 1, "pending": 1} {
		if dashboard[key] != float64(want) {
			t.Fatalf("dashboard %s = %v, want %d", key, dashboard[key], want)
		}
		if key != "total" && list(key)["total"] != float64(want) {
			t.Fatalf("drilldown %s disagrees with dashboard", key)
		}
	}
	pending := list("departure")["items"].([]any)[0].(hrObj)
	if pending["step"] != "draft" || pending["openTasks"] != float64(7) || pending["employeeId"] != first {
		t.Fatal("incorrect handover", pending)
	}
	filters := []any{
		hrObj{"key": "job", "condition": "contains", "value": "oper"},
		hrObj{"key": "department", "condition": "contains", "value": "production"},
		hrObj{"key": "status", "condition": "eq", "value": "probation"},
		hrObj{"key": "actualDate", "condition": "gte", "value": "2020-03-04"},
	}
	for page, n := range map[int]int{1: 2, 2: 1, 3: 0} {
		result := f.run(t, "hr.employee.list", hrObj{"view": "staff", "page": page, "pageSize": 2, "filters": filters})
		if result["total"] != float64(3) || len(result["items"].([]any)) != n {
			t.Fatal("incorrect scoped count or pagination", result)
		}
	}
	export := f.ok(t, f.root, "hr.employee.export", hrObj{"filters": filters})
	visible := decodePayload[hrObj](t, export.Data)["items"].([]any)
	if len(visible) != 3 {
		t.Fatal("export did not respect the filters")
	}
	for _, row := range visible {
		if len(row.(hrObj)) != 6 {
			t.Fatal("unexpected export columns", row)
		}
	}
	raw, _ := json.Marshal([]any{dashboard, visible, pending})
	if strings.Contains(string(raw), "Private") {
		t.Fatal("private data was exposed")
	}
	var retained bool
	err = f.pool.QueryRow(t.Context(), `SELECT result::text LIKE '%Imported%' FROM cap_invocations WHERE tenant_id='tenant-a' AND invocation_id=$1`, export.InvocationID).Scan(&retained)
	if err != nil || retained {
		t.Fatal("export contents retained in invocation log", err)
	}
	limited := f.account(t, "hr-roster-list", "hr.employee.list")
	f.ok(t, limited, "hr.employee.list", hrObj{"view": "staff"})
	for name, params := range map[string]hrObj{"hr.employee.import": batch, "hr.employee.export": {}, "hr.employee.list": {"view": "staff"}} {
		if name != "hr.employee.list" {
			if _, err = f.call(t, limited, name, params); err == nil {
				t.Fatal("list permission granted", name)
			}
		}
		if name == "hr.employee.list" {
			f.requireSameRead(t, limited, name, params)
		} else if _, err = f.callWith(t, limited, name, params, "automated-"+name, c.OriginAgent); c.Code(err) != "forbidden" {
			t.Fatal("agent acquired ungranted roster action", name, err)
		}
	}

	owner := f.account(t, "hr-owner-only")
	seedTenantRole(t, f.pool, "tenant-a", "hr-roster-own", f.root.id, owner.id, []*genidentity.PermissionGrant{
		{Permission: "hr.employee.list", Effect: "allow", Scope: "OWN"},
		{Permission: "hr.employee.export", Effect: "allow", Scope: "OWN"},
	})
	p, err := f.iam.PrincipalForTask(t.Context(), "tenant-a", owner.id)
	if err != nil {
		t.Fatal(err)
	}
	owner.ctx = identity.WithPrincipal(t.Context(), p)
	assertIsolated := func(actor projectActor) {
		t.Helper()
		meta := decodePayload[hrObj](t, f.ok(t, actor, "hr.employee.list", hrObj{"view": "dashboard"}).Data)
		if meta["current"] != float64(0) || meta["pending"] != float64(0) || meta["total"] != float64(0) {
			t.Fatal("dashboard counted out-of-scope employees")
		}
		if len(decodePayload[hrObj](t, f.ok(t, actor, "hr.employee.export", hrObj{}).Data)["items"].([]any)) != 0 {
			t.Fatal("out-of-scope export")
		}
	}
	assertIsolated(owner)
	other := f.foreignHR(t)
	assertIsolated(other)
	if _, err = f.call(t, other, "hr.employee.import", batch); err == nil {
		t.Fatal("cross-tenant import accepted foreign directory references")
	}

	// One more distinct department than a single authorized directory response.
	var departments []int64
	err = f.pool.QueryRow(t.Context(), `
 WITH inserted AS (
  INSERT INTO identity_departments(tenant_id,organization_id,name,code,status)
  SELECT tenant_id,organization_id,'Department '||i,'BULK-'||i,'active'
  FROM identity_departments CROSS JOIN generate_series(1,201) i
  WHERE tenant_id='tenant-a' AND id=$1 RETURNING id
 ) SELECT array_agg(id ORDER BY id) FROM inserted`, f.production).Scan(&departments)
	if err != nil || len(departments) != 201 {
		t.Fatalf("seed department choices: %v", err)
	}
	large := make([]any, len(departments))
	for i, id := range departments {
		item := row(i+1, "bulk-"+strconv.Itoa(i+1))
		item["values"].(hrObj)["departmentId"] = id
		large[i] = item
	}
	result := f.ok(t, f.root, "hr.employee.import", hrObj{"rows": large})
	if len(result.EventIDs) != len(departments) {
		t.Fatal("the directory limit truncated the import")
	}
}
