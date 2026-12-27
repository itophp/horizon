//go:build integration

package tests

import (
	"encoding/json"
	"strconv"
	"strings"
	"testing"

	genidentity "horizon/foundation/gen/identity"
	c "horizon/foundation/kernel/capability/contracts"
	"horizon/foundation/system/identity"
)

func TestHRCapacity(t *testing.T) {
	const list, adjust = "hr.capacity.list", "hr.capacity.adjust"
	f := newHire(t)
	view := func(month string) hrObj {
		t.Helper()
		return f.run(t, list, hrObj{"month": month})
	}
	entry := func(report hrObj, dept int64) hrObj {
		t.Helper()
		for _, v := range report["items"].([]any) {
			row := v.(hrObj)
			if row["departmentId"] == float64(dept) {
				return row
			}
		}
		t.Fatalf("no entry for department %d in %v", dept, report)
		return nil
	}
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := f.pool.Exec(t.Context(), sql, args...); err != nil {
			t.Fatal(err)
		}
	}

	// An approved arrival is not an employee. A distinct imported employee
	// with a legacy job name contributes one unit, even before a plan exists.
	ready := f.approve(t)
	exec(`UPDATE hr_onboardings SET appointments='[{"arrivalDate":"2026-04-30"}]' WHERE tenant_id='tenant-a' AND id=$1`, ready["id"])
	employee := insertHRStaff(t, f)
	before := view("2026-03")
	if before["occupied"] != float64(1) || before["unmatched"] != float64(1) || entry(before, f.production)["arrivals"] != float64(0) {
		t.Fatal("unmatched and rescheduled", before)
	}
	create := func(kind, code string) int64 {
		t.Helper()
		out := f.run(t, "hr."+kind+".create", hrObj{"code": code, "name": "Operator"})
		id, err := strconv.ParseInt(out["id"].(string), 10, 64)
		if err != nil {
			t.Fatal(err)
		}
		return id
	}
	job := create("job", "J1")
	grade := create("grade", "G1")
	unplanned := view("2026-04")
	if unplanned["unplanned"] != float64(1) || unplanned["excess"] != float64(0) || entry(unplanned, f.production)["arrivals"] != float64(1) {
		t.Fatal("missing plan counted as zero", unplanned)
	}
	plan := func(month string, base any, count int) hrObj {
		return hrObj{"month": month, "departmentId": f.production, "jobId": job, "baseId": base, "headcount": count}
	}
	first := plan("2026-03", 0, 3)
	var initial any
	for attempt := range 2 {
		result, err := f.callWith(t, f.root, adjust, first, "capacity-create", c.OriginHumanUI)
		if err != nil || result.Replayed != (attempt == 1) {
			t.Fatalf("idempotency %v %+v", err, result)
		}
		initial = decodePayload[hrObj](t, result.Data)["id"]
	}
	march := view("2026-03")
	if march["vacancies"] != float64(2) || entry(march, f.production)["status"] != "vacant" || len(march["history"].([]any)) != 1 {
		t.Fatal("first plan", march)
	}
	if _, err := f.call(t, f.root, adjust, first); c.Code(err) != "conflict" {
		t.Fatal("stale base accepted", err)
	}
	f.run(t, adjust, plan("2026-05", initial, 1))
	correction := f.run(t, adjust, plan("2026-03", initial, 0))["id"]
	history := view("2026-03")["history"].([]any)
	if len(history) != 2 || history[0].(hrObj)["author"] != "HR Operator" || history[1].(hrObj)["id"] != initial {
		t.Fatal("adjustment history", history)
	}
	april := view("2026-04")
	if april["excess"] != float64(1) || entry(april, f.production)["baseId"] != correction || entry(april, f.production)["status"] != "over" || len(april["history"].([]any)) != 0 {
		t.Fatal("zero plan did not carry forward", april)
	}
	if may := view("2026-05"); may["headcount"] != float64(1) || entry(may, f.production)["status"] != "full" {
		t.Fatal("later plan overwritten", may)
	}
	if prior := view("2026-02"); len(prior["items"].([]any)) != 0 {
		t.Fatal("future events leaked", prior)
	}

	// Bind an approved transfer to the same mock provider as the arrival.
	// Neither pending move nor pending arrival changes effective occupancy.
	exec(`WITH approved AS (
 INSERT INTO approval_instances(id,tenant_id,applicant_id,version_id,connection_key,snapshot)
 SELECT 'capacity-move',tenant_id,applicant_id,version_id,connection_key,
 jsonb_set(snapshot,'{templateCode}','"HR_TRANSFER"') FROM approval_instances WHERE tenant_id='tenant-a' LIMIT 1
 RETURNING id,tenant_id,applicant_id,snapshot),
 submission AS (
 INSERT INTO approval_submissions(tenant_id,instance_id,request_id,receipt)
 SELECT tenant_id,id,'move-request','{}' FROM approved)
 INSERT INTO hr_changes(tenant_id,employee_id,owner_id,employee_revision,kind,effective_date,stage,previous_assignment,proposed_assignment,details,approval)
 SELECT e.tenant_id,e.id,e.owner_id,e.assignment_revision,'transfer','2026-04-30','submitted',e.assignment,
 e.assignment||jsonb_build_object('departmentId',$2::bigint),'{}',
 a.snapshot||jsonb_build_object('applicantId',a.applicant_id,'submissionKey','move-request')
 FROM hr_employees e JOIN approved a ON a.tenant_id=e.tenant_id WHERE e.id::text=$1`, employee, f.hrDept)
	pending := view("2026-04")
	if pending["occupied"] != float64(1) || entry(pending, f.production)["outgoing"] != float64(1) || entry(pending, f.hrDept)["incoming"] != float64(1) || entry(pending, f.hrDept)["occupied"] != float64(0) || len(view("2026-03")["items"].([]any)) != 1 {
		t.Fatal("wrong approved pipeline", pending)
	}
	raw, err := json.Marshal(pending)
	if err != nil || strings.Contains(string(raw), "private-id") || strings.Contains(string(raw), "New Hire") || strings.Contains(string(raw), "EMP-100") {
		t.Fatal("private data in projection", err)
	}
	exec(`UPDATE hr_employees SET assignment_revision=assignment_revision+1 WHERE id::text=$1`, employee)
	if rows := view("2026-04")["items"].([]any); len(rows) != 1 || rows[0].(hrObj)["outgoing"] != float64(0) {
		t.Fatal("a superseded transfer counted toward the pending pipeline", rows)
	}
	exec(`UPDATE hr_changes SET employee_revision=employee_revision+1 WHERE employee_id::text=$1`, employee)
	exec(`UPDATE approval_instances SET snapshot=jsonb_set(snapshot,'{syncStatus}','"unknown"') WHERE id='capacity-move' AND tenant_id='tenant-a'`)
	if rows := view("2026-04")["items"].([]any); len(rows) != 1 || rows[0].(hrObj)["outgoing"] != float64(0) {
		t.Fatal("unverified transfer counted", rows)
	}

	reader := f.account(t, "capacity-reader", list)
	f.ok(t, reader, list, hrObj{})
	edit := plan("2026-04", correction, 4)
	own := f.account(t, "capacity-view-own", "hr.directory.options", "identity.departments.read", "hr.job.options")
	seedTenantRole(t, f.pool, "tenant-a", "capacity-own", f.root.id, own.id, []*genidentity.PermissionGrant{
		{Permission: list, Effect: "allow", Scope: "OWN"}, {Permission: adjust, Effect: "allow", Scope: "OWN"},
	})
	principal, err := f.iam.PrincipalForTask(t.Context(), "tenant-a", own.id)
	if err != nil {
		t.Fatal(err)
	}
	own.ctx = identity.WithPrincipal(t.Context(), principal)
	if _, err := f.call(t, own, list, hrObj{}); c.Code(err) != "forbidden" {
		t.Fatal("owner read organization capacity", err)
	}
	for _, actor := range []projectActor{reader, own,
		f.account(t, "capacity-no-job", adjust, "hr.directory.options", "identity.departments.read"),
		f.account(t, "capacity-no-directory", adjust, "hr.job.options", "identity.departments.read"),
		f.account(t, "capacity-no-department", adjust, "hr.job.options", "hr.directory.options"),
	} {
		if _, err := f.call(t, actor, adjust, edit); c.Code(err) != "forbidden" {
			t.Fatal("missing grant accepted", actor.name, err)
		}
	}
	for name, input := range map[string]hrObj{list: {}, adjust: edit} {
		if _, err := f.callWith(t, f.root, name, input, "auto-"+name, c.OriginAgent); c.Code(err) != "forbidden" {
			t.Fatal("agent access", name, err)
		}
	}
	foreign := f.foreignHR(t)
	other := decodePayload[hrObj](t, f.ok(t, foreign, list, hrObj{"month": "2026-03"}).Data)
	if len(other["items"].([]any)) != 0 || len(other["history"].([]any)) != 0 {
		t.Fatal("cross-tenant data", other)
	}
	if _, err := f.call(t, foreign, adjust, first); c.Code(err) != "invalid" {
		t.Fatal("cross-tenant write", err)
	}
	otherJob := decodePayload[hrObj](t, f.ok(t, foreign, "hr.job.create", hrObj{"code": "J1", "name": "Operator"}).Data)
	otherID, err := strconv.ParseInt(otherJob["id"].(string), 10, 64)
	if err != nil {
		t.Fatal(err)
	}
	crossTenant := plan("2026-04", 0, 1)
	crossTenant["jobId"] = otherID
	wrong := plan("2026-04", 0, 1)
	wrong["jobId"] = grade
	for _, invalid := range []hrObj{crossTenant, wrong, plan("2026-13", correction, 1), plan("2026-04", correction, -1)} {
		if _, err := f.call(t, f.root, adjust, invalid); c.Code(err) != "invalid" {
			t.Fatal("invalid plan", invalid, err)
		}
	}

	// Different idempotency keys racing for the same initial version.
	choices := make(chan error, 2)
	for _, key := range []string{"first", "second"} {
		go func() {
			_, err := f.callWith(t, f.root, adjust, edit, key, c.OriginHumanUI)
			choices <- err
		}()
	}
	a, b := <-choices, <-choices
	if !(a == nil && c.Code(b) == "conflict" || b == nil && c.Code(a) == "conflict") {
		t.Fatal("competing adjustment", a, b)
	}
	var events int
	if err := f.pool.QueryRow(t.Context(), `SELECT count(*) FROM cap_outbox o JOIN hr_capacity_adjustments a
 ON o.aggregate_id=a.id::text AND o.tenant_id=a.tenant_id WHERE o.tenant_id='tenant-a' AND o.event_type='hr.capacity.adjusted'`).Scan(&events); err != nil || events != 4 {
		t.Fatal("committed adjustments and events", events, err)
	}
	today := f.run(t, list, hrObj{})["cutoff"]
	f.run(t, adjust, plan("2999-04", entry(view("2026-05"), f.production)["baseId"], 6))
	if future := view("2999-04"); future["headcount"] != float64(6) || future["cutoff"] != today || future["occupied"] != float64(1) {
		t.Fatal("future plan projected unconfirmed occupancy", future)
	}
	f.run(t, "hr.job.setActive", hrObj{"id": strconv.FormatInt(job, 10), "revision": 1, "active": false})
	if _, err := f.call(t, f.root, adjust, plan("2026-03", correction, 5)); c.Code(err) != "invalid" {
		t.Fatal("disabled job accepted", err)
	}
	if current := view("2026-04"); current["vacancies"] != float64(3) || current["unmatched"] != float64(0) {
		t.Fatal("disabled reference lost", current)
	}
}
