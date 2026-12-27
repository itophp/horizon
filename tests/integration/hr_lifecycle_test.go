//go:build integration

package tests

import (
	"fmt"
	"io/fs"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
	"horizon/applications/hr"
	identityschema "horizon/applications/identity/migrations"
	"horizon/deployment"
	"horizon/deployment/database"
	c "horizon/foundation/kernel/capability/contracts"
	"horizon/foundation/system/governance"
	"horizon/foundation/system/identity"
)

func insertHRStaff(t *testing.T, f *hireFixture) string {
	t.Helper()
	input := f.profile()
	for _, key := range []string{"mobile", "plannedDate", "family", "idNumber"} {
		delete(input, key)
	}
	input["actualDate"] = "2026-03-07"
	out := f.run(t, "hr.employee.import", hrObj{"rows": []any{hrObj{"rowId": 1, "values": input}}})
	return out["rows"].([]any)[0].(hrObj)["employeeId"].(string)
}

func TestHRProbationBoundaries(t *testing.T) {
	f := newHire(t)
	id := insertHRStaff(t, f)
	subject := f.account(t, "reviewed")
	other := f.account(t, "other-employee")
	p, err := f.iam.PrincipalForTask(t.Context(), "tenant-a", f.manager)
	if err != nil {
		t.Fatal(err)
	}
	manager := projectActor{id: f.manager, ctx: identity.WithPrincipal(t.Context(), p)}
	// Model an existing verified account association, separate from the import.
	if _, err = f.pool.Exec(t.Context(), `UPDATE hr_employees SET account_id=$1 WHERE tenant_id='tenant-a' AND id::text=$2`, subject.id, id); err != nil {
		t.Fatal(err)
	}
	plan := hrObj{"id": id, "revision": 1, "status": "probation", "probationDue": "2026-06-07", "goals": "Safety training"}
	if _, err = f.call(t, subject, "hr.probation.plan", plan); err == nil {
		t.Fatal("an employee changed their own plan")
	}
	saved := f.run(t, "hr.probation.plan", plan)
	if _, err = f.call(t, f.root, "hr.probation.plan", plan); err == nil {
		t.Fatal("stale plan was accepted")
	}
	reviews := func(actor projectActor) []any {
		t.Helper()
		return decodePayload[hrObj](t, f.ok(t, actor, "hr.probation.list", hrObj{}).Data)["items"].([]any)
	}
	if len(reviews(other)) != 0 || len(reviews(manager)) != 1 || len(reviews(subject)) != 1 {
		t.Fatal("review scope is not limited to self or direct reports")
	}
	for _, actor := range []projectActor{subject, manager, other} {
		if _, err = f.call(t, actor, "hr.employee.get", hrObj{"id": id}); err == nil {
			t.Fatal("review access included the private dossier")
		}
	}
	if _, err = f.callWith(t, subject, "hr.probation.list", hrObj{}, "guess", c.OriginAgent); err == nil {
		t.Fatal("a private review reached a model")
	}
	data := hrObj{"id": id, "revision": saved["revision"], "role": "self", "review": "Completed training"}
	if _, err := f.callWith(t, subject, "hr.probation.evaluate", data, "agent-review", c.OriginAgent); c.Code(err) != "forbidden" {
		t.Fatalf("agent must not evaluate for the employee: %v", err)
	}
	change := hrObj{"id": id, "revision": saved["revision"], "kind": "regularization", "effectiveDate": "2026-06-07"}
	if _, err := f.callWith(t, f.root, "hr.lifecycle.request", change, "agent-case", c.OriginAgent); c.Code(err) != "forbidden" {
		t.Fatalf("agent must not initiate a personnel change: %v", err)
	}
	for _, actor := range []projectActor{manager, other} {
		if _, err = f.call(t, actor, "hr.probation.evaluate", data); err == nil {
			t.Fatal("non-employee submitted self review")
		}
	}
	next := decodePayload[hrObj](t, f.ok(t, subject, "hr.probation.evaluate", data).Data)
	data["role"], data["revision"], data["review"] = "manager", next["revision"], "Private manager notes"
	if _, err = f.call(t, subject, "hr.probation.evaluate", data); err == nil {
		t.Fatal("employee submitted manager review")
	}
	f.ok(t, manager, "hr.probation.evaluate", data)
	mine, team := reviews(subject)[0].(hrObj), reviews(manager)[0].(hrObj)
	if mine["managerReview"] != "" || mine["selfReview"] != "Completed training" || team["managerReview"] != data["review"] || team["canManagerReview"] != true || mine["employeeNo"] != nil {
		t.Fatalf("unsafe or incomplete review projection: %+v %+v", mine, team)
	}
	staff := f.run(t, "hr.employee.get", hrObj{"id": id})
	if len(staff["history"].([]any)) != 4 || staff["history"].([]any)[0].(hrObj)["review"] != data["review"] || staff["probation"].(hrObj)["managerReview"] != data["review"] {
		t.Fatal("HR timeline omitted a review")
	}
	if _, err = f.call(t, f.root, "hr.probation.plan", hrObj{"id": id, "revision": staff["revision"], "status": "regular"}); err == nil {
		t.Fatal("bypassed regularization approval")
	}
	if _, err = f.call(t, f.root, "hr.lifecycle.record", hrObj{"id": id, "revision": 1, "instance": "untrusted", "sequence": 1}); err == nil {
		t.Fatal("direct call to private apply step")
	}
}

func TestHRStaffUpgrade(t *testing.T) {
	ctx := t.Context()
	dsn := isolatedIAMDatabase(t)
	if _, err := database.Initialize(ctx, dsn, database.Options{ApplyApplicationSchema: identityschema.Apply, SkipAdministrator: true}); err != nil {
		t.Fatal(err)
	}
	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	root, err := identity.BootstrapWithTenantProvisioning(ctx, pool, "tenant-a", "migration-owner", "TestOnly!2026Secure", deployment.ProvisionIdentityTenant)
	if err != nil {
		t.Fatal(err)
	}
	old, err := fs.ReadFile(hr.SchemaFiles(), "00001_onboarding.sql")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = pool.Exec(ctx, string(old)); err != nil {
		t.Fatal(err)
	}
	_, err = pool.Exec(ctx, `WITH prior AS (
      INSERT INTO hr_onboardings(tenant_id,organization_id,owner_id,stage,profile)
      SELECT tenant_id,id,$1,'confirmed','{"name":"Original","job":"Operator","probation":"three months","idNumber":"private"}'::jsonb
      FROM identity_organizations WHERE tenant_id='tenant-a' RETURNING id,tenant_id)
      INSERT INTO hr_employees(tenant_id,onboarding_id,employee_no,actual_date,confirmed_by,provision)
      SELECT tenant_id,id,'EMP-99','2025-06-01',$1,'{"state":"pending"}'::jsonb FROM prior`, root.ID)
	if err != nil {
		t.Fatal(err)
	}
	app := hr.New(&governance.Core{Pool: pool}, nil, nil)
	for i, want := range []string{"Operator", "Technician"} {
		if err = app.Start(ctx); err != nil {
			t.Fatal(err)
		}
		var ok bool
		err = pool.QueryRow(ctx, `SELECT assignment->>'job'=$1 AND NOT (assignment ? 'idNumber') AND status='active'
           AND probation_due IS NULL AND owner_id=$2 AND provision->>'state'='pending' AND
           (SELECT profile->>'job' FROM hr_onboardings WHERE id=onboarding_id)='Operator'
           FROM hr_employees WHERE employee_no='EMP-99'`, want, root.ID).Scan(&ok)
		if err != nil || !ok {
			t.Fatalf("upgrade %d overwrote existing facts or copied private data: %v", i, err)
		}
		if i == 0 {
			if _, err = pool.Exec(ctx, `UPDATE hr_employees SET assignment=assignment||'{"job":"Technician"}'::jsonb WHERE employee_no='EMP-99'`); err != nil {
				t.Fatal(err)
			}
		}
	}
}

func TestHROldProvisioningAfterDeparture(t *testing.T) {
	f := newHire(t)
	ready := f.approve(t)
	result := f.confirm(t, ready, "original-arrival")
	if result.Status != c.StatusSucceeded {
		t.Fatalf("arrival: %+v", result)
	}
	key := decodePayload[hrObj](t, result.Data)
	for _, update := range []string{`assignment=assignment||'{"job":"Engineer"}'::jsonb`, `assignment=assignment||'{"job":"Operator"}'::jsonb,status='departed'`} {
		if _, err := f.pool.Exec(t.Context(), "UPDATE hr_employees SET "+update+" WHERE tenant_id='tenant-a' AND onboarding_id=$1", ready["id"]); err != nil {
			t.Fatal(err)
		}
		summary := f.run(t, "hr.provisioning.get", hrObj{"id": ready["id"]})["employee"].(hrObj)
		if summary["state"] != "review" || summary["issue"] != "assignment" {
			t.Fatal("old hiring data is still marked actionable")
		}
		if detail := f.run(t, "hr.employee.get", hrObj{"id": fmt.Sprint(summary["id"])}); detail["provision"] != "review" {
			t.Fatal("staff detail offered stale provisioning")
		}
		if _, err := f.call(t, f.root, "hr.provisioning.run", key); err == nil || f.writer.creates != 0 || f.writer.reads != 0 {
			t.Fatal("stale directory action was attempted")
		}
	}
}
