//go:build integration

package tests

import (
	"fmt"
	"testing"
	"time"

	"horizon/applications/digitalemployees"
	"horizon/deployment"
	genidentity "horizon/foundation/gen/identity"
	"horizon/foundation/kernel/capability/contracts"
	"horizon/foundation/system/identity"
)

type trialTask struct {
	ID, ItemID, DutyID, Revision, Part, ParentID, ReceiptID int64
	Kind, State, EventKey, ObjectRef, Sample, Note          string
	Automatic, Mine, Available                              bool
}

func (task trialTask) input() map[string]any {
	return map[string]any{"id": task.ID, "revision": task.Revision}
}

func newTrialDuty(t *testing.T, c iamClient, source string) int64 {
	t.Helper()
	employee := trialWrite(t, c, "employee.create", map[string]any{
		"name": "试点员工", "role": source, "owner": "周主管", "scope": "合成资料",
	})
	duty := trialWrite(t, c, "duty.publish", map[string]any{
		"employeeId": employee, "source": source, "goal": "识别事项", "criteria": "仅核查合成资料",
	})
	trialWrite(t, c, "duty.enable", map[string]any{"id": duty})
	return duty
}

func sendTrialMail(t *testing.T, c iamClient, duty int64, object, key, sample string, at time.Time) int64 {
	t.Helper()
	return trialWrite(t, c, "signal.receive", map[string]any{
		"id": duty, "objectRef": object, "eventKey": key, "sample": sample,
		"observedAt": at.UTC().Format(time.RFC3339Nano),
	})
}

func trialTaskFor(t *testing.T, c iamClient, key, kind string) trialTask {
	t.Helper()
	data := decodeData[struct{ Items []trialTask }](t, c.invoke(t, "digitalEmployee.task.list", map[string]any{"page": 1, "pageSize": 50}, true))
	for _, task := range data.Items {
		if task.EventKey == key && task.Kind == kind {
			return task
		}
	}
	t.Fatalf("missing %s task for %s", kind, key)
	return trialTask{}
}

func TestDigitalEmployeeManualProcessing(t *testing.T) {
	c, pool, admin := digitalEmployeeFixture(t)
	duty := newTrialDuty(t, c, "mail")
	item := sendTrialMail(t, c, duty, "two-attachments", "split", "H02", time.Now())
	first := trialTaskFor(t, c, "split", "intake")
	second := trialTaskFor(t, c, "split", "verify")
	if first.Part != 1 || second.Part != 2 || first.ItemID != item || second.ItemID != item || first.ID == second.ID {
		t.Fatal("attachments must have distinct tasks on the same item")
	}
	trialReject(t, c.invoke(t, "digitalEmployee.task.complete", first.input(), true), "conflict")
	trialReject(t, c.invoke(t, "digitalEmployee.task.file", second.input(), true), "conflict")
	trialWrite(t, c, "task.file", first.input())
	filed := trialTaskFor(t, c, "split", "intake")
	if filed.State != "done" || filed.ReceiptID == 0 || trialTaskFor(t, c, "split", "verify").State != "open" {
		t.Fatal("filing one readable attachment must not complete the encrypted attachment")
	}
	trialReject(t, c.invoke(t, "digitalEmployee.task.file", first.input(), true), "conflict")
	id := createIAMGovernanceUser(t, c, "trial-handler")
	var grants []*genidentity.PermissionGrant
	for _, action := range []string{"task.list", "task.take", "task.release", "task.complete"} {
		grants = append(grants, &genidentity.PermissionGrant{Permission: "digitalEmployee." + action, Effect: "allow", Scope: "ALL"})
	}
	seedTenantRole(t, pool, "tenant-a", "trial-handler", admin.ID, id, grants)
	handler := loginTenantIAM(t, c.handler, "trial-handler", "tenant-a")
	trialWrite(t, handler, "task.take", second.input())
	held := trialTaskFor(t, handler, "split", "verify")
	other := trialTaskFor(t, c, "split", "verify")
	if held.State != "held" || !held.Mine || other.Mine || other.Available || held.Revision <= second.Revision {
		t.Fatal("the owner and other managers must see their own handling rights")
	}
	for _, action := range []string{"task.release", "task.complete", "task.decline"} {
		trialReject(t, c.invoke(t, "digitalEmployee."+action, held.input(), true), "forbidden")
	}
	trialReject(t, handler.invoke(t, "digitalEmployee.task.file", held.input(), true), "forbidden")
	trialWrite(t, handler, "task.release", held.input())
	released := trialTaskFor(t, c, "split", "verify")
	if released.State != "open" || !released.Available {
		t.Fatal("returning work must restore shared handling")
	}
	trialReject(t, c.invoke(t, "digitalEmployee.task.take", second.input(), true), "conflict")
	complete := released.input()
	complete["note"] = "加密附件已由招聘专员核查"
	trialWrite(t, c, "task.complete", complete)
	verified := trialTaskFor(t, c, "split", "verify")
	if verified.State != "done" || verified.Note != complete["note"] || verified.ReceiptID != 0 {
		t.Fatal("review should record the human outcome without creating another receipt")
	}
	sendTrialMail(t, c, duty, "unclear", "unclear", "H06", time.Now())
	decline := trialTaskFor(t, c, "unclear", "verify").input()
	decline["note"] = "未能确认求职意图"
	trialWrite(t, c, "task.decline", decline)
	if trialTaskFor(t, c, "unclear", "verify").State != "declined" {
		t.Fatal("refusal did not reach a terminal state")
	}
}

func TestDigitalEmployeeForwardAndReturn(t *testing.T) {
	c, _, _ := digitalEmployeeFixture(t)
	mail, order := newTrialDuty(t, c, "mail"), newTrialDuty(t, c, "order")
	sendTrialMail(t, c, mail, "customer", "customer", "C01", time.Now())
	parent := trialTaskFor(t, c, "customer", "customer")
	targets := decodeData[struct {
		Items []struct{ ID, TaskID, Revision int64 }
	}](t,
		c.invoke(t, "digitalEmployee.task.targets", map[string]any{"taskId": parent.ID, "page": 1, "pageSize": 20}, true))
	if len(targets.Items) != 1 || targets.Items[0].ID != order || targets.Items[0].TaskID != parent.ID || targets.Items[0].Revision != parent.Revision {
		t.Fatal("forwarding choices must preserve the task revision and offer only active order duties")
	}
	forward := parent.input()
	forward["targetDutyId"] = order
	trialWrite(t, c, "duty.pause", map[string]any{"id": order})
	trialReject(t, c.invoke(t, "digitalEmployee.task.forward", forward, true), "conflict")
	trialWrite(t, c, "duty.enable", map[string]any{"id": order})
	id := trialWrite(t, c, "task.forward", forward)
	trialReject(t, c.invoke(t, "digitalEmployee.task.forward", forward, true), "conflict")
	waiting := trialTaskFor(t, c, "customer", "customer")
	child := trialTaskFor(t, c, "customer", "followup")
	if waiting.State != "waiting" || child.ID != id || child.ParentID != parent.ID || child.DutyID != order || child.State != "open" {
		t.Fatal("customer and follow-up tasks are not linked")
	}
	trialReject(t, c.invoke(t, "digitalEmployee.task.complete", waiting.input(), true), "conflict")
	result := child.input()
	result["note"] = "可发量尚待复核，不对外承诺交期"
	trialWrite(t, c, "task.complete", result)
	returned := trialTaskFor(t, c, "customer", "customer")
	if returned.State != "open" || returned.Note != result["note"] || returned.Revision <= waiting.Revision {
		t.Fatal("child outcome must reopen the customer task for a separate decision")
	}
	trialWrite(t, c, "task.complete", returned.input())
	if trialTaskFor(t, c, "customer", "customer").State != "done" {
		t.Fatal("customer task not completed")
	}

	// A replacement observation invalidates the pending child as well as its
	// parent. A completion in flight cannot reopen a superseded request.
	sendTrialMail(t, c, mail, "replaced", "customer-2", "H05", time.Now())
	request := trialTaskFor(t, c, "customer-2", "customer")
	forward = request.input()
	forward["targetDutyId"] = order
	trialWrite(t, c, "task.forward", forward)
	pending := trialTaskFor(t, c, "customer-2", "followup")
	sendTrialMail(t, c, mail, "replaced", "no-longer-needed", "H07", time.Now().Add(time.Second))
	trialReject(t, c.invoke(t, "digitalEmployee.task.complete", pending.input(), true), "conflict")
	for _, kind := range []string{"customer", "followup"} {
		if trialTaskFor(t, c, "customer-2", kind).State != "superseded" {
			t.Fatalf("superseded %s task still active", kind)
		}
	}
}

func TestDigitalEmployeeHandlingAccess(t *testing.T) {
	ctx := t.Context()
	handler, pool, admin := iamFixture(t)
	if err := (digitalemployees.Plugin{Module: digitalemployees.New(pool)}).Start(ctx); err != nil {
		t.Fatal(err)
	}
	c := loginTenantIAM(t, handler, admin.Username, "tenant-a")
	installDigitalEmployees(t, c)
	h := projectHarnessForPool(t, pool, admin)
	duty := newTrialDuty(t, c, "mail")
	sendTrialMail(t, c, duty, "mail-1", "mail-1", "H01", time.Now())
	task := trialTaskFor(t, c, "mail-1", "intake")
	approve, revoke, file := "digitalEmployee.automation.approve", "digitalEmployee.automation.revoke", "digitalEmployee.task.file"
	reader := h.account(t, "trial-reader", "digitalEmployee.task.list")
	filer := h.account(t, "trial-filer", file)
	approver := h.account(t, "trial-approver", approve)
	revoker := h.account(t, "trial-revoker", revoke)
	input := map[string]any{"id": duty}
	forbid := func(actor projectActor, name string, in map[string]any) {
		t.Helper()
		res, err := h.call(t, actor, name, in)
		rejected(t, res, err, "forbidden")
	}
	h.ok(t, reader, "digitalEmployee.task.list", map[string]any{})
	forbid(reader, file, task.input())
	forbid(reader, "digitalEmployee.receipt.list", map[string]any{})
	forbid(filer, approve, input)
	forbid(revoker, approve, input)
	forbid(approver, file, task.input())
	approval := rowID(t, h.ok(t, approver, approve, input))
	undo := map[string]any{"id": duty, "approvalId": approval}
	forbid(approver, revoke, undo)
	forbid(filer, revoke, undo)
	for _, origin := range []contracts.Origin{contracts.OriginAgent, contracts.OriginWorkflow, contracts.OriginAPI, contracts.OriginEvent} {
		res, err := h.callWith(t, h.root, file, task.input(), fmt.Sprintf("file-as-%s", origin), origin)
		rejected(t, res, err, "forbidden")
	}
	other, err := identity.BootstrapWithTenantProvisioning(ctx, pool, "tenant-b", "trial-other", "TestOnly!2026Secure", deployment.ProvisionIdentityTenant)
	if err != nil {
		t.Fatal(err)
	}
	b := loginTenantIAM(t, handler, other.Username, "tenant-b")
	installDigitalEmployees(t, b)
	trialReject(t, b.invoke(t, file, task.input(), true), "not_found")
	trialReject(t, b.invoke(t, revoke, undo, true), "not_found")
	trialReject(t, b.invoke(t, approve, input, true), "not_found")
	trialReject(t, b.invoke(t, "digitalEmployee.task.targets", map[string]any{"taskId": task.ID}, true), "not_found")
	h.ok(t, revoker, revoke, undo)
	h.ok(t, filer, file, task.input())
	for _, action := range []string{"task.list", "receipt.list"} {
		data := decodeData[struct{ Total int }](t, b.invoke(t, "digitalEmployee."+action, map[string]any{}, true))
		if data.Total != 0 {
			t.Fatalf("cross-tenant leak in %s", action)
		}
	}
	// The ledger key includes the tenant, even if two tenants use the same synthetic inputs.
	sendTrialMail(t, b, newTrialDuty(t, b, "mail"), "mail-1", "mail-1", "H01", time.Now())
	trialWrite(t, b, "task.file", trialTaskFor(t, b, "mail-1", "intake").input())
	if onlyTrialReceipt(t, c).ID == onlyTrialReceipt(t, b).ID {
		t.Fatal("reused a receipt from another tenant")
	}
	sendTrialMail(t, c, duty, "msg", "customer", "C01", time.Now())
	forward := trialTaskFor(t, c, "customer", "customer").input()
	forward["targetDutyId"] = newTrialDuty(t, b, "order")
	trialReject(t, c.invoke(t, "digitalEmployee.task.forward", forward, true), "not_found")
}

type trialReceipt struct {
	ID, TaskID, Part            int64
	Sample, EventKey, ObjectRef string
	Automatic                   bool
}

func onlyTrialReceipt(t *testing.T, c iamClient) trialReceipt {
	t.Helper()
	data := decodeData[struct {
		Total int
		Items []trialReceipt
	}](t, c.invoke(t, "digitalEmployee.receipt.list", map[string]any{"page": 1, "pageSize": 20}, true))
	if data.Total != 1 || len(data.Items) != 1 {
		t.Fatalf("expected a single trial receipt: %+v", data)
	}
	return data.Items[0]
}

func TestDigitalEmployeeConcurrentFiling(t *testing.T) {
	c, pool, admin := digitalEmployeeFixture(t)
	h := projectHarnessForPool(t, pool, admin)
	manual, automatic := newTrialDuty(t, c, "mail"), newTrialDuty(t, c, "mail")
	trialWrite(t, c, "automation.approve", map[string]any{"id": automatic})
	// Two employees saw the same message in this tenant's synthetic mailbox.
	// Their item, event and invocation IDs differ; only the source and part match.
	sendTrialMail(t, c, manual, "same-source", "manual", "H01", time.Now())
	sendTrialMail(t, c, automatic, "same-source", "automatic", "H01", time.Now())
	a, b := trialTaskFor(t, c, "manual", "intake"), trialTaskFor(t, c, "automatic", "intake")
	if a.ItemID == b.ItemID || a.Automatic || !b.Automatic {
		t.Fatal("expected distinct manual and approved tasks")
	}
	worker := trialWorkerActor(t)
	start := make(chan struct{})
	errs := make(chan error, 2)
	go func() {
		<-start
		_, err := h.callWith(t, h.root, "digitalEmployee.task.file", a.input(), "manual", contracts.OriginHumanUI)
		errs <- err
	}()
	go func() {
		<-start
		_, err := h.callWith(t, worker, automaticFile, b.input(), "automatic", contracts.OriginEvent)
		errs <- err
	}()
	close(start)
	for range 2 {
		if err := <-errs; err != nil {
			t.Errorf("concurrent filing failed: %v", err)
		}
	}
	a, b = trialTaskFor(t, c, "manual", "intake"), trialTaskFor(t, c, "automatic", "intake")
	r := onlyTrialReceipt(t, c)
	if a.State != "done" || b.State != "done" || a.ReceiptID == 0 || a.ReceiptID != b.ReceiptID || r.ID != a.ReceiptID {
		t.Fatalf("both tasks should reference the sole receipt: %+v %+v %+v", a, b, r)
	}
	creator := a
	if r.Automatic {
		creator = b
	}
	if r.TaskID != creator.ID || r.ObjectRef != "same-source" || r.EventKey != creator.EventKey || r.Sample != "H01" || r.Part != 1 {
		t.Fatalf("receipt lost its original provenance: %+v", r)
	}
	created, reused := "digitalEmployee.task.filed", "digitalEmployee.automation.receiptReused"
	if r.Automatic {
		created, reused = "digitalEmployee.automation.filed", "digitalEmployee.task.receiptReused"
	}
	var nCreated, nReused int
	if err := pool.QueryRow(t.Context(), `
		SELECT count(*) FILTER (WHERE event_type=$1),count(*) FILTER (WHERE event_type=$2)
		FROM cap_outbox WHERE tenant_id='tenant-a'`, created, reused).Scan(&nCreated, &nReused); err != nil || nCreated != 1 || nReused != 1 {
		t.Fatalf("filing and reuse must be distinguishable: created=%d reused=%d err=%v", nCreated, nReused, err)
	}
}
