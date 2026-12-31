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

func TestHRSelfService(t *testing.T) {
	f := newHire(t)
	ready := f.approve(t)
	if result := f.confirm(t, ready, "self-arrival"); result.Status != c.StatusSucceeded {
		t.Fatal("arrival failed", result.Issue)
	}
	subject, other := f.account(t, "my-hr"), f.account(t, "other-hr")
	var employeeID string
	if err := f.pool.QueryRow(t.Context(), `UPDATE hr_employees SET account_id=$1 WHERE tenant_id='tenant-a' AND onboarding_id=$2 RETURNING id::text`, subject.id, ready["id"]).Scan(&employeeID); err != nil {
		t.Fatal(err)
	}
	my := func(a projectActor) hrObj {
		t.Helper()
		return decodePayload[hrObj](t, f.ok(t, a, "hr.self.get", hrObj{}).Data)
	}
	if u := my(other); u["linked"] != false || u["employee"] != nil || len(u["items"].([]any)) != 0 {
		t.Fatal("unlinked employee data")
	}
	original := my(subject)
	if original["linked"] != true || original["profile"].(hrObj)["mobile"] != "13800000000" || len(original["history"].([]any)) != 1 {
		t.Fatal("missing current data")
	}
	b, err := json.Marshal(original)
	if err != nil || strings.Contains(string(b), "private-id") || strings.Contains(string(b), "Private Family") {
		t.Fatal("unsafe employee projection", err)
	}
	if _, err = f.call(t, other, "hr.self.get", hrObj{"id": employeeID}); err == nil {
		t.Fatal("foreign id accepted")
	}
	f.requireSameRead(t, subject, "hr.self.get", hrObj{})
	profile := hrObj{"mobile": "13900000000", "address": "Private address", "email": "my@example.test", "contacts": []any{hrObj{"name": "Emergency", "relation": "Family", "phone": "13000000000", "priority": "1"}}}
	update := hrObj{"kind": "profile", "profile": profile, "revision": 1}
	if _, err = f.call(t, other, "hr.self.request", update); err == nil {
		t.Fatal("unlinked submission")
	}
	if _, err = f.callWith(t, other, "hr.self.request", update, "agent-unlinked", c.OriginAgent); err == nil {
		t.Fatal("agent submitted an unlinked profile")
	}
	if _, err = f.call(t, subject, "hr.self.request", hrObj{"kind": "profile", "profile": original["profile"], "revision": 1}); err == nil {
		t.Fatal("unchanged submission")
	}
	submit := func(input hrObj) any {
		t.Helper()
		return decodePayload[hrObj](t, f.ok(t, subject, "hr.self.request", input).Data)["id"]
	}
	proposal, err := f.callWith(t, subject, "hr.self.request", update, "agent-profile", c.OriginAgent)
	succeeded(t, proposal, err)
	pending := decodePayload[hrObj](t, proposal.Data)["id"]
	dossier := f.run(t, "hr.onboarding.get", hrObj{"id": ready["id"]})
	edited := dossier["profile"].(hrObj)
	edited["address"] = "HR correction"
	f.run(t, "hr.onboarding.save", hrObj{"id": ready["id"], "revision": dossier["revision"], "profile": edited})
	if _, err = f.call(t, subject, "hr.self.request", update); err == nil {
		t.Fatal("accepted a self edit begun before an HR correction")
	}
	if _, err = f.call(t, f.root, "hr.service.decide", hrObj{"id": pending, "revision": 1, "decision": "approve"}); err == nil {
		t.Fatal("overwrote a more recent HR correction")
	}
	f.run(t, "hr.service.decide", hrObj{"id": pending, "revision": 1, "decision": "reject"})
	revised := my(subject)
	if revised["profile"].(hrObj)["address"] != "HR correction" {
		t.Fatal("lost corrected contact details")
	}
	update["revision"] = revised["employee"].(hrObj)["revision"]
	first, second := submit(update), submit(update)
	if my(subject)["profile"].(hrObj)["mobile"] == profile["mobile"] {
		t.Fatal("applied before review")
	}
	queue := f.run(t, "hr.service.list", hrObj{"page": 1, "pageSize": 1})
	row := queue["items"].([]any)[0].(hrObj)
	if row["requestId"] != second || queue["pending"] != float64(2) || row["profile"] != nil || row["before"] != nil || len(queue["items"].([]any)) != 1 {
		t.Fatal("incorrect queue or leaked personal details")
	}
	detail := hrObj{"id": first}
	if f.run(t, "hr.service.get", detail)["items"].([]any)[0].(hrObj)["before"].(hrObj)["mobile"] != "13800000000" {
		t.Fatal("missing comparison")
	}
	approve := func(id any) hrObj { return hrObj{"id": id, "revision": 1, "decision": "approve"} }
	seedTenantRole(t, f.pool, "tenant-a", "service-owner", f.root.id, other.id, []*genidentity.PermissionGrant{
		{Permission: "hr.service.get", Effect: "allow", Scope: "OWN"},
		{Permission: "hr.service.decide", Effect: "allow", Scope: "OWN"},
		{Permission: "hr.service.list", Effect: "allow", Scope: "OWN"},
	})
	principal, err := f.iam.PrincipalForTask(t.Context(), "tenant-a", other.id)
	if err != nil {
		t.Fatal(err)
	}
	other.ctx = identity.WithPrincipal(t.Context(), principal)
	if decodePayload[hrObj](t, f.ok(t, other, "hr.service.list", hrObj{}).Data)["total"] != float64(0) {
		t.Fatal("own scope counted other requests")
	}
	foreign := f.foreignHR(t)
	if my(foreign)["linked"] != false || decodePayload[hrObj](t, f.ok(t, foreign, "hr.service.list", hrObj{}).Data)["total"] != float64(0) {
		t.Fatal("other tenant read employee service data")
	}
	for _, a := range []projectActor{subject, other, foreign} {
		if _, err = f.call(t, a, "hr.service.get", detail); err == nil {
			t.Fatal("out of scope HR detail")
		}
		if _, err = f.call(t, a, "hr.service.decide", approve(first)); err == nil {
			t.Fatal("out of scope decision")
		}
	}
	var before, after string
	login := func(dest *string) {
		t.Helper()
		if err := f.pool.QueryRow(t.Context(), `SELECT to_jsonb(a)::text FROM iam_accounts a WHERE tenant_id='tenant-a' AND id=$1`, subject.id).Scan(dest); err != nil {
			t.Fatal(err)
		}
	}
	login(&before)
	f.run(t, "hr.service.decide", approve(first))
	login(&after)
	if before != after {
		t.Fatal("HR edit changed IAM")
	}
	for _, k := range []any{first, second} {
		if _, err = f.call(t, f.root, "hr.service.decide", approve(k)); err == nil {
			t.Fatal("duplicate or stale decision")
		}
	}
	f.run(t, "hr.service.decide", hrObj{"id": second, "revision": 1, "decision": "reject", "note": "outdated"})
	if _, err = f.call(t, subject, "hr.self.request", update); err == nil {
		t.Fatal("stale profile submission")
	}
	staff := f.run(t, "hr.employee.get", hrObj{"id": employeeID})
	if staff["address"] != profile["address"] || len(staff["contacts"].([]any)) != 1 || my(subject)["profile"].(hrObj)["email"] != profile["email"] {
		t.Fatal("approved contact details not visible")
	}
	if f.run(t, "hr.onboarding.get", hrObj{"id": ready["id"]})["profile"].(hrObj)["mobile"] != "13800000000" {
		t.Fatal("onboarding snapshot changed")
	}

	rev := my(subject)["employee"].(hrObj)["revision"]
	proof := submit(hrObj{"kind": "certificate", "revision": rev, "reason": "Visa"})
	issue := approve(proof)
	if _, err = f.call(t, f.root, "hr.service.decide", issue); err == nil {
		t.Fatal("empty certificate issued")
	}
	issue["certificate"] = "Employment verified"
	f.run(t, "hr.service.decide", issue)
	departure := submit(hrObj{"kind": "departure", "revision": rev, "effectiveDate": "2026-12-31", "lastWorkingDay": "2026-12-28", "reason": "Voluntary"})
	reviewer := f.account(t, "service-reviewer", "hr.service.decide")
	if _, err = f.call(t, reviewer, "hr.service.decide", approve(departure)); err == nil {
		t.Fatal("missing permission to create a departure case")
	}
	f.run(t, "hr.service.decide", approve(departure))
	var receipts int
	if err = f.pool.QueryRow(t.Context(), `SELECT count(*) FROM cap_outbox o
 JOIN hr_service_requests r ON r.tenant_id=o.tenant_id AND r.id=$1
 WHERE r.tenant_id='tenant-a' AND ((o.aggregate_id=r.id AND o.event_type='hr.service.decided')
 OR (o.aggregate_id=r.change_id AND o.event_type='hr.lifecycle.requested'))`, departure).Scan(&receipts); err != nil || receipts != 2 {
		t.Fatal("missing service or change event", receipts, err)
	}
	employee := my(subject)
	results := map[any]hrObj{}
	for _, v := range employee["items"].([]any) {
		r := v.(hrObj)
		results[r["id"]] = r
	}
	if results[proof]["certificate"] != issue["certificate"] || results[second]["status"] != "rejected" || results[departure]["changeStatus"] != "draft" || results[departure]["status"] != "forwarded" {
		t.Fatal("incomplete employee receipts")
	}
	var ok bool
	if err = f.pool.QueryRow(t.Context(), `SELECT e.status='active' AND x.stage='draft' AND x.kind='departure' AND x.tasks?'handover' AND x.tasks?'account' AND x.details->>'reason'='Voluntary' AND x.details->>'lastWorkingDay'='2026-12-28'
 FROM hr_service_requests r JOIN hr_changes x ON x.tenant_id=r.tenant_id AND x.id=r.change_id JOIN hr_employees e ON e.tenant_id=r.tenant_id AND e.id=r.employee_id
 WHERE r.id=$1 AND r.tenant_id='tenant-a'`, departure).Scan(&ok); err != nil || !ok {
		t.Fatal("departure did not preserve the approval boundary", err)
	}
	if _, err = f.pool.Exec(t.Context(), `UPDATE hr_employees SET assignment_revision=assignment_revision+1 WHERE tenant_id='tenant-a' AND id::text=$1`, employeeID); err != nil {
		t.Fatal(err)
	}
	if f.run(t, "hr.service.get", hrObj{"id": departure})["items"].([]any)[0].(hrObj)["changeStale"] != true {
		t.Fatal("outdated departure still actionable")
	}
	if _, err = f.pool.Exec(t.Context(), `UPDATE hr_employees SET account_id=$1 WHERE tenant_id='tenant-a' AND id::text=$2`, other.id, employeeID); err != nil {
		t.Fatal(err)
	}
	if my(subject)["linked"] != false || len(my(other)["items"].([]any)) != 0 {
		t.Fatal("relinked account can read original applicant receipts")
	}
}
