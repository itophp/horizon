//go:build integration

package tests

import (
	"testing"

	"horizon/applications/approval"
	"horizon/applications/hr"
	"horizon/applications/identity/port"
	c "horizon/foundation/kernel/capability/contracts"
	"horizon/foundation/system/governance"
)

func TestWecomEmployeeImport(t *testing.T) {
	type obj = map[string]any
	const read, confirm = "identity.wecomSync.read", "identity.wecomSync.import"
	d := &fixtureDirectory{tree: []port.Department{{ID: 1, Name: "Studio"}}, members: map[int64][]port.Member{
		1: {{UserID: "Staff.A", Name: "Alice", Departments: []int64{1}, MainDepartment: 1}},
	}}
	h := directoryHarness(t, d)
	ctx := t.Context()
	run := func(name string, in obj) obj {
		t.Helper()
		return decodePayload[obj](t, h.ok(t, h.root, name, in).Data)
	}
	preview := func() obj { t.Helper(); return run(read, obj{}) }
	input := func(r obj) obj { return obj{"digest": r["importDigest"]} }
	check := func(sql string) {
		t.Helper()
		var ok bool
		if err := h.pool.QueryRow(ctx, sql).Scan(&ok); err != nil || !ok {
			t.Fatal(sql, err)
		}
	}
	// Reproduce an old import before the tenant installed HR.
	run("identity.wecomSync.pull", obj{})
	run(confirm, input(preview()))
	old := preview()
	personnel := hr.Plugin{Core: &governance.Core{Pool: h.pool}}
	if err := approval.NewPlugin(personnel.Core, nil).Start(ctx); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err := personnel.Start(ctx); err != nil {
			t.Fatal(err)
		}
	}
	run("application.runtime.installation.install", obj{"pluginId": "builtin:hr", "version": hr.RuntimeApplication().Version})
	run("application.runtime.installation.enable", obj{"pluginId": "builtin:hr", "revision": 1})
	if _, err := h.call(t, h.root, confirm, input(old)); err == nil {
		t.Fatal("accepted a directory-only digest after HR was enabled")
	}
	viewer := h.account(t, "directory-viewer", read, confirm, "identity.accounts.admin.read", "identity.departments.read")
	if _, err := h.call(t, viewer, read, obj{}); c.Code(err) != "forbidden" {
		t.Fatal("directory viewer lacks employee list permission", err)
	}
	limited := h.account(t, "staff-viewer", read, confirm, "identity.accounts.admin.read", "identity.departments.read", "hr.employee.list")
	if _, err := h.call(t, limited, confirm, input(decodePayload[obj](t, h.ok(t, limited, read, obj{}).Data))); c.Code(err) != "forbidden" {
		t.Fatal("missing HR import permission", err)
	}
	p := preview()
	if p["pending"] != float64(1) || p["members"].([]any)[0].(obj)["employee"] != "create" {
		t.Fatal("missing pre-existing account in review", p)
	}
	reads := d.reads
	if r := run(confirm, input(p)); r["employeesCreated"] != float64(1) || r["accountsCreated"] != float64(0) || d.reads != reads {
		t.Fatal("unexpected backfill", r)
	}
	check(`SELECT count(*)=1 FROM hr_employees e JOIN identity_wecom_accounts w USING(tenant_id,account_id)
 WHERE e.employee_no='Staff.A' AND e.status='regular' AND e.actual_date IS NULL
 AND e.assignment->>'name'='Alice' AND (e.assignment->>'departmentId')::bigint=w.main_department_id`)
	if r := run(confirm, input(preview())); r["employeesCreated"] != float64(0) {
		t.Fatal("duplicate employee", r)
	}
	list := run("hr.employee.list", obj{"view": "staff"})
	item := list["items"].([]any)[0].(obj)
	if item["actualDate"] != "" || item["status"] != "regular" || item["employeeNo"] != "Staff.A" || item["department"] != "Studio" {
		t.Fatal("bad employee projection", item)
	}
	run("hr.employee.export", obj{})
	run("hr.employee.list", obj{"view": "dashboard"})
	detail := run("hr.employee.get", obj{"id": item["id"]})
	if detail["provision"] != "complete" || detail["actualDate"] != "" {
		t.Fatal("missing linked account or invalid arrival", detail)
	}
	complete := obj{"id": item["id"], "revision": detail["revision"], "actualDate": "2025-02-03",
		"assignment": obj{"supervisorId": h.root.id, "job": "Engineer", "employment": "Permanent"}}
	run("hr.employee.complete", complete)
	if _, err := h.call(t, h.root, "hr.employee.complete", complete); err == nil {
		t.Fatal("overwrote completed profile")
	}
	// A late HR insert failure must roll back the new account and rename too.
	d.members[1][0].Name = "Rename"
	d.members[1] = append(d.members[1], port.Member{UserID: "Staff.B", Name: "Bob", Departments: []int64{1}})
	run("identity.wecomSync.pull", obj{})
	p = preview()
	if _, err := h.pool.Exec(ctx, `ALTER TABLE hr_employees ADD CONSTRAINT fail_staff CHECK (employee_no <> 'Staff.B')`); err != nil {
		t.Fatal(err)
	}
	if _, err := h.call(t, h.root, confirm, input(p)); err == nil {
		t.Fatal("expected employee failure")
	}
	check(`SELECT count(*)=1 FROM identity_wecom_accounts`)
	check(`SELECT count(*)=1 FROM identity_account_profiles WHERE display_name='Alice'`)
	if _, err := h.pool.Exec(ctx, "ALTER TABLE hr_employees DROP CONSTRAINT fail_staff"); err != nil {
		t.Fatal(err)
	}
	if r := run(confirm, input(p)); r["employeesCreated"] != float64(1) || r["accountsCreated"] != float64(1) {
		t.Fatal("new employee missing", r)
	}
	check(`SELECT count(*)=1 FROM hr_employees WHERE employee_no='Staff.A' AND actual_date='2025-02-03'
 AND assignment->>'job'='Engineer' AND assignment->>'name'='Alice'`)
	check(`SELECT count(*)=1 FROM hr_employees WHERE employee_no='Staff.B' AND actual_date IS NULL AND NOT (assignment ? 'departmentId')`)
	if _, err := h.pool.Exec(ctx, "UPDATE hr_employees SET employee_no='staff.c' WHERE employee_no='Staff.B'"); err != nil {
		t.Fatal(err)
	}
	d.members[1] = append(d.members[1], port.Member{UserID: "Staff.C", Name: "Charlie", Departments: []int64{1}})
	run("identity.wecomSync.pull", obj{})
	p = preview()
	if p["blocked"] != true || p["members"].([]any)[2].(obj)["employee"] != "conflict" {
		t.Fatal("missing employee number conflict", p)
	}
	if _, err := h.call(t, h.root, confirm, input(p)); err == nil {
		t.Fatal("merged by employee number")
	}
	check("SELECT count(*)=2 FROM identity_wecom_accounts")
}
