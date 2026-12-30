//go:build integration

package tests

import (
	"horizon/applications/approval/routing"
	identityapp "horizon/applications/identity"
	identityschema "horizon/applications/identity/migrations"
	"horizon/deployment/database"
	"slices"
	"testing"
)

func TestIdentityReporting(t *testing.T) {
	const set = "identity.departmentMembership.setSupervisor"
	h := newProjectHarness(t)
	// Simulate a workspace that predates account-based reporting in the test schema.
	if _, err := h.pool.Exec(t.Context(), `ALTER TABLE identity_departments DROP COLUMN wecom_department_id, DROP COLUMN wecom_corp_key;
 ALTER TABLE identity_department_memberships DROP COLUMN wecom_corp_key;
 DROP TABLE identity_wecom_accounts,identity_wecom_snapshots;
 DROP TABLE identity_department_managers,identity_assignment_supervisors;
 UPDATE runtime_installation_templates SET version='2.3.5' WHERE plugin_id='system.identity'`); err != nil {
		t.Fatal(err)
	}
	upgrade := func() {
		t.Helper()
		if created, err := database.Initialize(t.Context(), h.pool.Config().ConnString(), database.Options{ApplyApplicationSchema: identityschema.Apply}); err != nil || created {
			t.Fatalf("existing workspace: created=%t err=%v", created, err)
		}
	}
	upgrade()
	var installed bool
	if err := h.pool.QueryRow(t.Context(), "SELECT to_regclass('identity_wecom_snapshots') IS NOT NULL AND to_regclass('identity_wecom_accounts') IS NOT NULL AND EXISTS(SELECT 1 FROM information_schema.columns WHERE table_schema=current_schema() AND table_name='identity_departments' AND column_name='wecom_corp_key')").Scan(&installed); err != nil || !installed {
		t.Fatal("missing directory upgrade", err)
	}
	var version string
	if err := h.pool.QueryRow(t.Context(), `SELECT version FROM runtime_installation_templates WHERE plugin_id='system.identity'`).Scan(&version); err != nil || version != "2.3.10" {
		t.Fatalf("identity template %q err=%v", version, err)
	}
	employee := h.account(t, "report-employee")
	alice := h.account(t, "report-alice")
	bob := h.account(t, "report-bob")
	a := createMembershipTestDepartment(t, h, h.root, "Development", "development")
	b := createMembershipTestDepartment(t, h, h.root, "Operations", "operations")
	for _, pair := range [][2]int64{{employee.id, a.ID}, {employee.id, b.ID}, {alice.id, a.ID}, {bob.id, b.ID}} {
		h.ok(t, h.root, "identity.departmentMembership.add", map[string]any{"departmentId": pair[1], "accountId": pair[0]})
	}
	assignments, err := identityapp.ListApplicantAssignments(employee.ctx, h.pool)
	if err != nil || len(assignments) != 2 {
		t.Fatalf("assignments %+v: %v", assignments, err)
	}
	department := map[string]any{"id": a.ID, "organizationId": a.OrganizationID, "name": a.Name, "code": a.Code, "parentId": 0, "description": "", "status": "active", "managerAccountId": bob.id}
	h.ok(t, h.root, "identity.department.update", department)
	directory := identityapp.ParticipantDirectory{DB: h.pool}
	expect := func(dept int64, selector string, want int64) {
		t.Helper()
		route, err := routing.Resolve(employee.ctx, directory, dept, []routing.Branch{{ID: "report", When: routing.Condition{OrganizationID: a.OrganizationID, DepartmentID: dept}, Nodes: []routing.Node{{Selector: selector, Mode: "single"}}}})
		if want == 0 {
			if err == nil {
				t.Fatalf("expected unresolved %s", selector)
			}
			return
		}
		if err != nil || len(route.Nodes) != 1 || !slices.Equal(route.Nodes[0].AccountIDs, []int64{want}) {
			t.Fatalf("expected %s=%d, got %+v err=%v", selector, want, route, err)
		}
	}
	expect(a.ID, "department_manager", bob.id)
	expect(a.ID, "direct_supervisor", 0)
	input := func(dept, supervisor int64) map[string]any {
		return map[string]any{"accountId": employee.id, "departmentId": dept, "supervisorAccountId": supervisor}
	}
	if _, err := h.call(t, employee, set, input(a.ID, bob.id)); err == nil {
		t.Fatal("employee edited own reporting line")
	}
	if _, err := h.call(t, h.root, set, input(a.ID, 1<<52)); err == nil {
		t.Fatal("unknown supervisor accepted")
	}
	h.ok(t, h.root, set, input(a.ID, alice.id))
	h.ok(t, h.root, set, input(b.ID, bob.id))
	expect(a.ID, "direct_supervisor", alice.id)
	expect(b.ID, "direct_supervisor", bob.id)
	for _, name := range []string{"identity.departments.read", "identity.accounts.admin.read"} {
		result := decodePayload[struct {
			Supervisors []struct{ AccountID, DepartmentID, SupervisorAccountID int64 }
			Items       []struct{ ID, ManagerAccountID int64 }
		}](t, h.ok(t, h.root, name, map[string]any{}).Data)
		if len(result.Supervisors) != 2 || result.Supervisors[0].SupervisorAccountID != alice.id {
			t.Fatalf("%s supervisors %+v", name, result.Supervisors)
		}
		if name == "identity.departments.read" && !slices.ContainsFunc(result.Items, func(row struct{ ID, ManagerAccountID int64 }) bool {
			return row.ID == a.ID && row.ManagerAccountID == bob.id
		}) {
			t.Fatal("department manager missing")
		}
	}
	options := decodePayload[struct{ Items []struct{ ID int64 } }](t, h.ok(t, h.root, "identity.account.options", map[string]any{"search": "", "ids": []any{bob.id}}).Data)
	if len(options.Items) != 1 || options.Items[0].ID != bob.id {
		t.Fatalf("options %+v", options)
	}
	upgrade()
	expect(a.ID, "direct_supervisor", alice.id)
	department["managerAccountId"] = alice.id
	h.ok(t, h.root, "identity.department.update", department)
	expect(a.ID, "department_manager", alice.id)
	h.ok(t, h.root, set, input(a.ID, bob.id))
	expect(a.ID, "direct_supervisor", bob.id)
	expect(b.ID, "direct_supervisor", bob.id)
	h.ok(t, h.root, set, input(a.ID, 0))
	expect(a.ID, "direct_supervisor", 0)
	h.ok(t, h.root, "identity.departmentMembership.remove", map[string]any{"accountId": employee.id, "departmentId": b.ID})
	h.ok(t, h.root, "identity.departmentMembership.add", map[string]any{"accountId": employee.id, "departmentId": b.ID})
	expect(b.ID, "direct_supervisor", 0)
	department["managerAccountId"] = 0
	h.ok(t, h.root, "identity.department.update", department)
	expect(a.ID, "department_manager", 0)
	department["manager"] = "report-alice"
	if _, err := h.call(t, h.root, "identity.department.update", department); err == nil {
		t.Fatal("accepted free-form manager")
	}
}

func TestIdentityWecomDepartment(t *testing.T) {
	h := newProjectHarness(t)
	type obj = map[string]any
	create := obj{"name": "Engineering", "code": "engineering", "status": "active", "parentId": 0, "description": "", "wecomDepartmentId": "15"}
	h.ok(t, h.root, "identity.department.create", create)
	check := func(want string) obj {
		t.Helper()
		data := decodePayload[struct{ Items []obj }](t, h.ok(t, h.root, "identity.departments.read", obj{}).Data)
		for _, row := range data.Items {
			if row["code"] == "engineering" {
				if got, _ := row["wecomDepartmentId"].(string); got != want {
					t.Fatalf("department ID %q wanted %q", got, want)
				}
				return row
			}
		}
		t.Fatal("missing department")
		return nil
	}
	row := check("15")
	create["id"] = row["id"]
	create["organizationId"] = row["organizationId"]
	delete(create, "wecomDepartmentId")
	h.ok(t, h.root, "identity.department.update", create)
	check("15")
	create["wecomDepartmentId"] = "0"
	if _, err := h.call(t, h.root, "identity.department.update", create); err == nil {
		t.Fatal("invalid ID accepted")
	}
	check("15")
	create["wecomDepartmentId"] = "98"
	h.ok(t, h.root, "identity.department.update", create)
	check("98")
	create["wecomDepartmentId"] = ""
	h.ok(t, h.root, "identity.department.update", create)
	check("")
}
