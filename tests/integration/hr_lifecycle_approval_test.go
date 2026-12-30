//go:build integration

package tests

import (
	"encoding/json"
	"strings"
	"testing"

	c "horizon/foundation/kernel/capability/contracts"
	"horizon/foundation/system/identity"
)

func publishChangeTemplate(t *testing.T, f *hireFixture, kind string) {
	t.Helper()
	created := f.run(t, "hr.lifecycle.template", hrObj{"kind": kind, "hrManagerId": f.hrManager})
	draft := f.run(t, "approval.template.get", hrObj{"templateCode": created["templateCode"]})
	key := "publish-" + kind
	result, err := f.callWith(t, f.root, "approval.template.publish", hrObj{"design": draft["design"], "expectedRevision": draft["revision"], "requestId": key}, key, c.OriginHumanUI)
	if err != nil || f.remote.creates != 1 {
		t.Fatalf("publish %s: %v %+v", kind, err, result)
	}
}

func employeeChange(t *testing.T, f *hireFixture, employee, id string) hrObj {
	t.Helper()
	detail := f.run(t, "hr.employee.get", hrObj{"id": employee})
	for _, raw := range detail["changes"].([]any) {
		if row := raw.(hrObj); row["id"] == id {
			return row
		}
	}
	t.Fatalf("employee history missing change %s", id)
	return nil
}

func syncChangeApproval(t *testing.T, f *hireFixture, pending hrObj) {
	t.Helper()
	instance := pending["approval"].(hrObj)["instanceId"]
	input := hrObj{"instanceId": instance, "requestId": "sync-change"}
	if _, err := f.callWith(t, f.root, "approval.instance.refresh", input, "sync-change", c.OriginHumanUI); err != nil {
		t.Fatal(err)
	}
	if err := f.worker.SyncPending(t.Context(), f.gw, "tenant-a"); err != nil {
		t.Fatal(err)
	}
}

func TestHRLifecycleApproval(t *testing.T) {
	f := newHire(t)
	id := insertHRStaff(t, f)
	plan := f.run(t, "hr.probation.plan", hrObj{"id": id, "revision": 1, "status": "probation", "probationDue": "2026-06-07"})
	principal, err := f.iam.PrincipalForTask(t.Context(), "tenant-a", f.manager)
	if err != nil {
		t.Fatal(err)
	}
	manager := projectActor{id: f.manager, ctx: identity.WithPrincipal(t.Context(), principal)}
	review := hrObj{"id": id, "revision": plan["revision"], "role": "manager", "review": "Original manager feedback"}
	evaluation := decodePayload[hrObj](t, f.ok(t, manager, "hr.probation.evaluate", review).Data)
	req := f.run(t, "hr.lifecycle.request", hrObj{
		"id": id, "revision": evaluation["revision"], "kind": "transfer", "effectiveDate": "2026-04-15",
		"type": "调岗", "reason": "Private HR reason", "assignment": hrObj{"job": "Team Leader", "supervisorId": f.hrManager, "departmentId": f.hrDept},
	})
	changeID := req["id"].(string)
	read := func() hrObj { return employeeChange(t, f, id, changeID) }
	preview := hrObj{"id": changeID, "revision": req["revision"], "applicantDepartmentId": f.hrDept}
	if _, err := f.call(t, f.root, "hr.lifecycle.preview", preview); err == nil {
		t.Fatal("unpublished template allowed")
	}
	publishChangeTemplate(t, f, "transfer")
	f.run(t, "hr.lifecycle.preview", preview)
	record := read()
	binding := record["approval"].(hrObj)
	nodes := binding["nodes"].([]any)
	if binding["templateCode"] != "HR_TRANSFER" || len(nodes) != 2 ||
		nodes[0].(hrObj)["accountIds"].([]any)[0] != float64(f.manager) ||
		nodes[1].(hrObj)["accountIds"].([]any)[0] != float64(f.hrManager) {
		t.Fatalf("incorrect transfer route: %+v", binding)
	}
	submit := hrObj{"id": changeID, "revision": record["revision"], "previewId": "old"}
	if _, err := f.call(t, f.root, "hr.lifecycle.submit", submit); err == nil {
		t.Fatal("foreign preview submitted")
	}
	submit["previewId"] = binding["previewId"]
	other := f.account(t, "otherhr", "hr.lifecycle.submit")
	if _, err := f.call(t, other, "hr.lifecycle.submit", submit); err == nil || f.remote.submits != 0 {
		t.Fatal("another operator submitted the preview")
	}
	for i := range 2 {
		result, err := f.callWith(t, f.root, "hr.lifecycle.submit", submit, "submit-transfer", c.OriginHumanUI)
		if err != nil || result.Replayed != (i == 1) || f.remote.submits != 1 {
			t.Fatalf("submit attempt %d: %+v %v", i, result, err)
		}
	}
	sent, err := json.Marshal(f.remote.sent.Contents)
	if err != nil {
		t.Fatal(err)
	}
	for _, private := range []string{"Private HR reason", "13800000000", "EMP-100", "private-id", "Private Family", "Original manager feedback"} {
		if strings.Contains(string(sent), private) {
			t.Fatal("private fields sent to approval")
		}
	}
	if !strings.Contains(string(sent), "Team Leader") {
		t.Fatalf("missing proposed job in approval %s", sent)
	}
	pending := read()
	if pending["status"] != "approval" {
		t.Fatalf("submitted decision not linked: %+v", pending)
	}
	apply := hrObj{"id": changeID, "revision": pending["revision"]}
	if _, err = f.call(t, f.root, "hr.lifecycle.apply", apply); err == nil {
		t.Fatal("accepted submission treated as approval")
	}
	syncChangeApproval(t, f, pending)
	if state := read()["status"]; state != "ready" {
		t.Fatalf("sync did not unblock transfer: %s", state)
	}
	f.remote.detail.Status = 6
	if _, err = f.call(t, f.root, "hr.lifecycle.apply", apply); err == nil {
		t.Fatal("a revoked decision was applied")
	}
	current := func() hrObj { return f.run(t, "hr.employee.get", hrObj{"id": id}) }
	if current()["assignment"].(hrObj)["job"] == "Team Leader" {
		t.Fatal("assignment changed without a confirmed HR decision")
	}
	f.remote.detail.Status = 2
	f.run(t, "hr.lifecycle.apply", apply)
	if _, err = f.call(t, f.root, "hr.lifecycle.apply", apply); err == nil {
		t.Fatal("a stale change was applied twice")
	}
	updated := current()
	applied := read()
	if applied["status"] != "applied" || updated["assignment"].(hrObj)["job"] != "Team Leader" ||
		applied["before"].(hrObj)["job"] == "Team Leader" || applied["after"].(hrObj)["job"] != "Team Leader" ||
		updated["department"] != "HR" || updated["supervisor"] != "HR Lead" ||
		f.writer.creates != 0 || f.remote.submits != 1 {
		t.Fatalf("unexpected result: %+v", updated)
	}
	review["revision"] = updated["revision"]
	if _, err := f.call(t, manager, "hr.probation.evaluate", review); err == nil {
		t.Fatal("previous supervisor could still evaluate a transferred employee")
	}
	if rows := decodePayload[hrObj](t, f.ok(t, manager, "hr.probation.list", hrObj{}).Data)["items"].([]any); len(rows) != 0 {
		t.Fatal("previous supervisor could still read a transferred employee's reviews")
	}
	next, err := f.iam.PrincipalForTask(t.Context(), "tenant-a", f.hrManager)
	if err != nil {
		t.Fatal(err)
	}
	successor := projectActor{id: f.hrManager, ctx: identity.WithPrincipal(t.Context(), next)}
	rows := decodePayload[hrObj](t, f.ok(t, successor, "hr.probation.list", hrObj{}).Data)["items"].([]any)
	if len(rows) != 1 || rows[0].(hrObj)["managerReview"] != "" {
		t.Fatal("new supervisor inherited the previous supervisor's editable evaluation")
	}
	review["review"] = "New manager feedback"
	f.ok(t, successor, "hr.probation.evaluate", review)
	notes := current()["history"].([]any)
	if notes[0].(hrObj)["review"] != "New manager feedback" || notes[2].(hrObj)["review"] != "Original manager feedback" {
		t.Fatal("HR history lost a manager's evaluation during the transfer")
	}
}

func TestHRLifecycleRegularization(t *testing.T) {
	for _, scenario := range []string{"early", "rejected", "future", "stale"} {
		t.Run(scenario, func(t *testing.T) {
			f := newHire(t)
			id := insertHRStaff(t, f)
			get := func() hrObj { return f.run(t, "hr.employee.get", hrObj{"id": id}) }
			publishChangeTemplate(t, f, "regularization")
			plan := hrObj{"id": id, "revision": 1, "status": "probation", "probationDue": "2026-08-01", "goals": "Private goals"}
			employee := f.run(t, "hr.probation.plan", plan)
			date := "2026-07-15"
			if scenario == "future" {
				date = "2999-01-01"
			}
			req := f.run(t, "hr.lifecycle.request", hrObj{"id": id, "revision": employee["revision"], "kind": "regularization", "effectiveDate": date})
			changeID := req["id"].(string)
			read := func() hrObj { return employeeChange(t, f, id, changeID) }
			f.run(t, "hr.lifecycle.preview", hrObj{"id": changeID, "revision": req["revision"], "applicantDepartmentId": f.hrDept})
			preview := read()
			binding := preview["approval"].(hrObj)
			if binding["templateCode"] != "HR_REGULARIZATION" || binding["values"].(hrObj)["effectiveDate"] != date {
				t.Fatalf("incorrect preview %+v", binding)
			}
			submit := hrObj{"id": changeID, "revision": preview["revision"], "previewId": binding["previewId"]}
			if scenario == "stale" {
				plan["revision"], plan["goals"] = employee["revision"], "Updated goals"
				f.run(t, "hr.probation.plan", plan)
				if _, err := f.call(t, f.root, "hr.lifecycle.submit", submit); err == nil || f.remote.submits != 0 {
					t.Fatal("a stale review was submitted")
				}
				return
			}
			apply := f.run(t, "hr.lifecycle.submit", submit)
			sent, err := json.Marshal(f.remote.sent.Contents)
			if err != nil || strings.Contains(string(sent), "Private goals") {
				t.Fatalf("unexpected review projection %v %s", err, sent)
			}
			if scenario == "rejected" {
				f.remote.detail.Status = 3
			}
			syncChangeApproval(t, f, read())
			state := read()["status"]
			if scenario == "rejected" && state != "returned" || scenario != "rejected" && state != "ready" {
				t.Fatalf("unexpected sync status %s", state)
			}
			if get()["status"] != "probation" {
				t.Fatal("the channel decision changed employment status")
			}
			if scenario != "early" {
				if _, err = f.call(t, f.root, "hr.lifecycle.apply", apply); err == nil || get()["status"] != "probation" {
					t.Fatal("rejected or future regularization took effect")
				}
				if scenario == "rejected" {
					f.run(t, "hr.lifecycle.preview", hrObj{"id": changeID, "revision": apply["revision"], "applicantDepartmentId": f.hrDept})
					next := read()
					if next["status"] != "preview" || next["approval"].(hrObj)["previewId"] == binding["previewId"] {
						t.Fatal("rejected application reused the previous preview")
					}
					submit["revision"] = next["revision"]
					if _, err = f.call(t, f.root, "hr.lifecycle.submit", submit); err == nil || f.remote.submits != 1 {
						t.Fatal("previously rejected preview was resubmitted")
					}
				}
				return
			}
			f.run(t, "hr.lifecycle.apply", apply)
			if get()["status"] != "regular" || read()["status"] != "applied" || f.writer.creates != 0 {
				t.Fatal("confirmed early regularization was not applied independently of directory provisioning")
			}
		})
	}
}

func TestHRLifecycleDepartureHandover(t *testing.T) {
	f := newHire(t)
	id := insertHRStaff(t, f)
	subject := f.account(t, "departing-employee")
	// Model a previously verified link. Import must not infer an account from a name.
	if _, err := f.pool.Exec(t.Context(), `UPDATE hr_employees SET account_id=$1 WHERE tenant_id='tenant-a' AND id::text=$2`, subject.id, id); err != nil {
		t.Fatal(err)
	}
	principal, err := f.iam.PrincipalForTask(t.Context(), "tenant-a", f.manager)
	if err != nil {
		t.Fatal(err)
	}
	manager := projectActor{id: f.manager, ctx: identity.WithPrincipal(t.Context(), principal)}
	evaluate := func(actor projectActor, revision any, role, review string) hrObj {
		t.Helper()
		input := hrObj{"id": id, "revision": revision, "role": role, "review": review}
		return decodePayload[hrObj](t, f.ok(t, actor, "hr.probation.evaluate", input).Data)
	}
	myReviews := func() []any {
		t.Helper()
		return decodePayload[hrObj](t, f.ok(t, subject, "hr.probation.list", hrObj{}).Data)["items"].([]any)
	}
	plan := f.run(t, "hr.probation.plan", hrObj{"id": id, "revision": 1, "status": "probation", "probationDue": "2026-06-07"})
	self := evaluate(subject, plan["revision"], "self", "Initial self assessment")
	reviewed := evaluate(manager, self["revision"], "manager", "Private manager opinion")
	publishChangeTemplate(t, f, "departure")
	req := f.run(t, "hr.lifecycle.request", hrObj{"id": id, "revision": reviewed["revision"], "kind": "departure", "effectiveDate": "2026-04-15", "type": "主动离职", "reason": "private"})
	changeID := req["id"].(string)
	read := func() hrObj { return employeeChange(t, f, id, changeID) }
	f.run(t, "hr.lifecycle.preview", hrObj{"id": changeID, "revision": req["revision"], "applicantDepartmentId": f.hrDept})
	preview := read()
	pending := f.run(t, "hr.lifecycle.submit", hrObj{"id": changeID, "revision": preview["revision"], "previewId": preview["approval"].(hrObj)["previewId"]})
	sent, err := json.Marshal(f.remote.sent.Contents)
	if err != nil || strings.Contains(string(sent), "Private manager opinion") || strings.Contains(string(sent), "Initial self assessment") {
		t.Fatal("departure approval disclosed probation reviews")
	}
	handover := hrObj{"id": changeID, "revision": pending["revision"], "key": "handover", "result": "Returned documents"}
	if _, err := f.call(t, f.root, "hr.lifecycle.task", handover); err == nil {
		t.Fatal("handover recorded before approval")
	}
	syncChangeApproval(t, f, read())
	mine := myReviews()
	if len(mine) != 1 || mine[0].(hrObj)["managerReview"] != "" || mine[0].(hrObj)["selfReview"] != "Initial self assessment" {
		t.Fatal("employee saw a private manager opinion or lost their own review")
	}
	evaluate(subject, mine[0].(hrObj)["revision"], "self", "Updated self assessment")
	if current := read(); current["status"] != "ready" || current["stale"] != false {
		t.Fatal("a self assessment invalidated an approved departure")
	}
	receipt := f.run(t, "hr.lifecycle.task", handover)
	if _, err := f.call(t, f.root, "hr.lifecycle.apply", pending); err == nil {
		t.Fatal("stale personnel record overwrote the handover")
	}
	if result, err := f.call(t, f.root, "hr.lifecycle.apply", receipt); c.Code(err) != "invalid" || result == nil || result.Issue == nil || result.Issue.Reason != "hrSettlementRequired" {
		t.Fatalf("handover cannot substitute for settlement review: %v %+v", err, result)
	}
	reviewNoPayable(t, f, changeID)
	applied := f.run(t, "hr.lifecycle.apply", hrObj{"id": changeID, "revision": read()["revision"]})
	employee := f.run(t, "hr.employee.get", hrObj{"id": id})
	if employee["status"] != "departed" || read()["status"] != "applied" {
		t.Fatal("departure did not take effect")
	}
	notes := employee["probation"].(hrObj)
	if notes["selfReview"] != "Updated self assessment" || notes["managerReview"] != "Private manager opinion" || len(myReviews()) != 0 {
		t.Fatal("departure lost HR records or left probation open for the employee")
	}
	if _, err := f.call(t, subject, "hr.probation.evaluate", hrObj{
		"id": id, "revision": employee["revision"], "role": "self", "review": "Too late",
	}); err == nil {
		t.Fatal("departed employee edited a probation review")
	}
	task := hrObj{"id": changeID, "revision": applied["revision"], "key": "account", "result": "Access checked manually"}
	f.run(t, "hr.lifecycle.task", task)
	tasks := read()["tasks"].(hrObj)
	if len(tasks) != 7 || tasks["handover"].(hrObj)["result"] != handover["result"] ||
		tasks["account"].(hrObj)["result"] != task["result"] || tasks["account"].(hrObj)["at"] == "" ||
		tasks["wecom"].(hrObj)["result"] != nil || f.writer.creates != 0 || f.writer.reads != 0 {
		t.Fatalf("handover and manual receipts were not kept distinct: %+v", tasks)
	}
	if _, err := f.call(t, f.root, "hr.lifecycle.request", hrObj{
		"id": id, "revision": employee["revision"], "kind": "departure", "effectiveDate": "2026-04-16", "type": "主动离职",
	}); err == nil {
		t.Fatal("second departure accepted")
	}
}

func requireHRReceiptCheck(t *testing.T, f *hireFixture, actor projectActor, input hrObj) {
	t.Helper()
	result, err := f.call(t, actor, "hr.lifecycle.cancel", input)
	if c.Code(err) != "invalid" || result == nil || result.Issue == nil || result.Issue.Reason != "hrCheckReceipt" {
		t.Fatalf("expected a blocked cancellation pending receipt verification: %v %+v", err, result)
	}
}

func TestHRLifecycleUnclaimedReservation(t *testing.T) {
	f := newHire(t)
	id := insertHRStaff(t, f)
	publishChangeTemplate(t, f, "departure")
	req := f.run(t, "hr.lifecycle.request", hrObj{"id": id, "revision": 1, "kind": "departure", "effectiveDate": "2026-04-15"})
	changeID := req["id"].(string)
	read := func() hrObj { return employeeChange(t, f, id, changeID) }
	f.run(t, "hr.lifecycle.preview", hrObj{"id": changeID, "revision": req["revision"], "applicantDepartmentId": f.hrDept})

	// Simulate a crash after HR commits its reservation and before approval claims it.
	const key = "interrupted-departure"
	var draftID, previewID string
	var revision int64
	err := f.pool.QueryRow(t.Context(), `UPDATE hr_changes SET stage='submitted',revision=revision+1,
        approval=approval||jsonb_build_object('submissionKey',$2::text,'submittedAt',now())
        WHERE tenant_id='tenant-a' AND id=$1 AND stage='preview'
        RETURNING approval->>'draftId',approval->>'previewId',revision`, changeID, key).Scan(&draftID, &previewID, &revision)
	if err != nil {
		t.Fatal(err)
	}
	cancel := hrObj{"id": changeID, "revision": revision, "reason": "Interrupted before approval submission"}
	if row := read(); row["status"] != "unknown" || row["recoverable"] != false {
		t.Fatal("absence of a claim alone made a live preview recoverable")
	}
	requireHRReceiptCheck(t, f, f.root, cancel)

	draft := f.run(t, "approval.draft.get", hrObj{"draftId": draftID})
	old := hrObj{"draftId": draftID, "previewId": previewID, "expectedRevision": draft["revision"], "requestId": key}
	const saveKey = "invalidate-original-preview"
	draft["expectedRevision"], draft["requestId"] = draft["revision"], saveKey
	delete(draft, "revision")
	if _, err := f.callWith(t, f.root, "approval.draft.save", draft, saveKey, c.OriginHumanUI); err != nil {
		t.Fatal(err)
	}
	if row := read(); row["recoverable"] != true {
		t.Fatal("original applicant cannot close an unclaimed, superseded preview")
	}
	other := f.account(t, "different-hr", "hr.employee.get", "hr.lifecycle.cancel")
	detail := decodePayload[hrObj](t, f.ok(t, other, "hr.employee.get", hrObj{"id": id}).Data)
	if detail["changes"].([]any)[0].(hrObj)["recoverable"] != false {
		t.Fatal("another HR operator was offered recovery of the applicant's draft")
	}
	requireHRReceiptCheck(t, f, other, cancel)
	f.run(t, "hr.lifecycle.cancel", cancel)
	if row := read(); row["status"] != "cancelled" || row["recoverable"] != false {
		t.Fatal("closed personnel change still marked recoverable")
	}
	if _, err := f.callWith(t, f.root, "approval.instance.submit", old, key, c.OriginHumanUI); c.Code(err) != "conflict" || f.remote.submits != 0 {
		t.Fatal("late submission used the invalidated preview")
	}
}

func TestHRLifecycleUnknownSubmission(t *testing.T) {
	f := newHire(t)
	id := insertHRStaff(t, f)
	publishChangeTemplate(t, f, "departure")
	req := f.run(t, "hr.lifecycle.request", hrObj{"id": id, "revision": 1, "kind": "departure", "effectiveDate": "2026-04-15", "type": "主动离职", "reason": "private"})
	changeID := req["id"].(string)
	input := hrObj{"id": changeID, "revision": req["revision"], "applicantDepartmentId": f.hrDept}
	f.run(t, "hr.lifecycle.preview", input)
	preview := employeeChange(t, f, id, changeID)
	f.remote.loseReceipt = true
	result := f.run(t, "hr.lifecycle.submit", hrObj{"id": changeID, "revision": preview["revision"], "previewId": preview["approval"].(hrObj)["previewId"]})
	if row := employeeChange(t, f, id, changeID); row["status"] != "unknown" || row["recoverable"] != false || row["approval"].(hrObj)["instanceId"] == "" {
		t.Fatalf("uncertain submission misreported: %+v", row)
	}
	requireHRReceiptCheck(t, f, f.root, result)
	input["revision"] = result["revision"]
	if _, err := f.call(t, f.root, "hr.lifecycle.preview", input); err == nil {
		t.Fatal("unknown submission was replaced")
	}
	if _, err := f.call(t, f.root, "hr.lifecycle.apply", result); err == nil || f.remote.submits != 1 {
		t.Fatal("unknown submission was applied or resent")
	}
}
