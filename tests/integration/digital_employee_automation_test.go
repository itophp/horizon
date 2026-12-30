//go:build integration

package tests

import (
	"context"
	"testing"
	"time"

	"horizon/applications/digitalemployees"
	genidentity "horizon/foundation/gen/identity"
	"horizon/foundation/kernel/capability/contracts"
	"horizon/foundation/system/identity"
	db "horizon/internal/repository/dbgen/digitalemployeedb"
)

const automaticFile = "digitalEmployee.automation.file"

func trialWorkerActor(t *testing.T) projectActor {
	t.Helper()
	system, err := identity.NewPrincipal(&genidentity.AccountRecord{Status: "active"}, "tenant-a", nil)
	if err != nil {
		t.Fatal(err)
	}
	return projectActor{ctx: identity.WithPrincipal(t.Context(), system)}
}

func checkTrialQueue(t *testing.T, h *projectHarness, expected ...trialTask) {
	t.Helper()
	rows, err := db.New(h.pool).ListAutomatic(t.Context(), db.ListAutomaticParams{PageSize: 100})
	if err != nil || len(rows) != len(expected) {
		t.Fatalf("expected %d automatic tasks, got %+v (%v)", len(expected), rows, err)
	}
	for i, task := range expected {
		row := rows[i]
		if !task.Automatic || row.ID != task.ID || row.Revision != task.Revision || row.TenantID != "tenant-a" {
			t.Fatalf("queue returned %+v for %+v", row, task)
		}
	}
}

// A poll result can be out of date by the time the worker reaches the gateway.
// Check each skip against its own invocation, not just a total event count.
func checkTrialSkipped(t *testing.T, h *projectHarness, task trialTask, key string) {
	t.Helper()
	result, err := h.callWith(t, trialWorkerActor(t), automaticFile, task.input(), key, contracts.OriginEvent)
	succeeded(t, result, err)
	var skipped int
	if err := h.pool.QueryRow(t.Context(), `
		SELECT count(*) FROM cap_outbox WHERE tenant_id='tenant-a' AND invocation_id=$1
		AND event_type='digitalEmployee.automation.skipped'`, result.InvocationID).Scan(&skipped); err != nil || skipped != 1 || len(result.EventIDs) != 1 {
		t.Fatalf("stale automatic claim %s: result=%+v skipped=%d err=%v", key, result, skipped, err)
	}
}

func runTrialIntake(t *testing.T, h *projectHarness, task trialTask) {
	t.Helper()
	plugin := digitalemployees.Plugin{Module: digitalemployees.New(h.pool)}
	run := plugin.Workers()[0]
	wait, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	stopped := make(chan struct{})
	go func() {
		defer close(stopped)
		run(wait, h.gw, nil)
	}()
	defer func() {
		cancel()
		<-stopped
	}()
	tick := time.NewTicker(20 * time.Millisecond)
	defer tick.Stop()
	for {
		var filed bool
		if err := h.pool.QueryRow(wait, `SELECT state='done' AND receipt_id IS NOT NULL
			FROM digital_employee_tasks WHERE tenant_id='tenant-a' AND id=$1`, task.ID).Scan(&filed); err != nil {
			t.Fatal(err)
		}
		if filed {
			return
		}
		select {
		case <-wait.Done():
			t.Fatal("the registered worker did not file the approved task")
		case <-tick.C:
		}
	}
}

type trialApproval struct {
	ID, EmployeeID, ApprovalID int64
	AutoEnabled                bool
}

func checkTrialApproval(t *testing.T, c iamClient, duty, expected int64) int64 {
	t.Helper()
	data := decodeData[struct{ Items []trialApproval }](t, c.invoke(t, "digitalEmployee.duty.list", map[string]any{}, true))
	for _, row := range data.Items {
		if row.ID == duty {
			if row.ApprovalID != expected || row.AutoEnabled != (expected > 0) {
				t.Fatalf("wanted approval %d, got %+v", expected, row)
			}
			return row.EmployeeID
		}
	}
	t.Fatalf("duty %d missing", duty)
	return 0
}

func TestDigitalEmployeeAutomaticIntake(t *testing.T) {
	c, pool, admin := digitalEmployeeFixture(t)
	h := projectHarnessForPool(t, pool, admin)
	duty := newTrialDuty(t, c, "mail")
	employee := checkTrialApproval(t, c, duty, 0)
	history := time.Now().Add(-time.Hour)
	sendTrialMail(t, c, duty, "prior", "prior", "H01", history)
	approval := trialWrite(t, c, "automation.approve", map[string]any{"id": duty})
	checkTrialApproval(t, c, duty, approval)
	// Neither redelivery of an earlier signal nor a first delivery of a historical
	// observation should gain the new authorization.
	sendTrialMail(t, c, duty, "prior", "prior", "H01", history)
	sendTrialMail(t, c, duty, "historical", "historical", "H01", history)
	for _, sample := range []string{"H02", "H03", "H04", "H05", "H06", "H07", "C01"} {
		sendTrialMail(t, c, duty, sample, sample, sample, time.Now())
	}
	for _, key := range []string{"prior", "historical", "H02"} {
		task := trialTaskFor(t, c, key, "intake")
		if task.State != "open" || task.Automatic {
			t.Fatalf("unexpected eligibility: %+v", task)
		}
		checkTrialSkipped(t, h, task, "ineligible-"+key)
	}
	checkTrialQueue(t, h)
	// A late H01 after authorization does not replace the newer manual review.
	now := time.Now()
	sendTrialMail(t, c, duty, "versioned", "latest", "H03", now.Add(time.Second))
	sendTrialMail(t, c, duty, "versioned", "late", "H01", now)
	var late, unexpected int
	if err := pool.QueryRow(t.Context(), `
	  SELECT (SELECT count(*) FROM digital_employee_records WHERE event_key='late' AND reason='late'),
	   (SELECT count(*) FROM digital_employee_tasks WHERE event_key IN ('late','H04','H07'))`).Scan(&late, &unexpected); err != nil || late != 1 || unexpected != 0 {
		t.Fatalf("late=%d unexpected tasks=%d err=%v", late, unexpected, err)
	}
	sendTrialMail(t, c, duty, "eligible", "eligible", "H01", time.Now())
	task := trialTaskFor(t, c, "eligible", "intake")
	checkTrialQueue(t, h, task)
	runTrialIntake(t, h, task)
	checkTrialSkipped(t, h, task, "second-claim")
	checkTrialQueue(t, h)
	receipt := onlyTrialReceipt(t, c)
	if !receipt.Automatic || receipt.TaskID != task.ID || receipt.ObjectRef != "eligible" || receipt.EventKey != "eligible" || receipt.Sample != "H01" || receipt.Part != 1 {
		t.Fatalf("wrong trial receipt: %+v", receipt)
	}
	var filed, events int
	if err := pool.QueryRow(t.Context(), `
		SELECT count(*), (SELECT count(*) FROM cap_outbox o JOIN cap_invocations v USING (tenant_id,invocation_id)
		 WHERE o.tenant_id='tenant-a' AND o.event_type='digitalEmployee.automation.filed' AND v.capability=$1
		 AND v.account_id=0 AND v.origin='event' AND v.status='succeeded')
		FROM digital_employee_receipts r JOIN digital_employee_tasks t ON t.tenant_id=r.tenant_id AND t.receipt_id=r.id
		WHERE r.tenant_id='tenant-a' AND r.actor_id=0 AND t.approval_id=$2 AND t.id=$3`, automaticFile, approval, task.ID).Scan(&filed, &events); err != nil || filed != 1 || events != 1 {
		t.Fatalf("filed=%d system outbox=%d err=%v", filed, events, err)
	}
	trialWrite(t, c, "duty.pause", map[string]any{"id": duty})
	next := trialWrite(t, c, "duty.publish", map[string]any{"employeeId": employee, "source": "mail", "goal": "新版本", "criteria": "需另行授权"})
	trialWrite(t, c, "duty.enable", map[string]any{"id": next})
	checkTrialApproval(t, c, next, 0)
	sendTrialMail(t, c, next, "v2", "v2", "H01", time.Now())
	checkTrialQueue(t, h)
}

func TestDigitalEmployeeAutomaticInvalidation(t *testing.T) {
	c, pool, admin := digitalEmployeeFixture(t)
	h := projectHarnessForPool(t, pool, admin)
	duty := newTrialDuty(t, c, "mail")
	dutyInput := map[string]any{"id": duty}
	approval := trialWrite(t, c, "automation.approve", dutyInput)
	claim := func(key string) trialTask {
		t.Helper()
		sendTrialMail(t, c, duty, key, key, "H01", time.Now())
		task := trialTaskFor(t, c, key, "intake")
		checkTrialQueue(t, h, task)
		return task
	}
	stale := func(task trialTask, state string) {
		t.Helper()
		checkTrialQueue(t, h)
		checkTrialSkipped(t, h, task, "stale-"+task.EventKey)
		latest := trialTaskFor(t, c, task.EventKey, "intake")
		if latest.ID != task.ID || latest.Revision <= task.Revision || latest.Automatic || latest.State != state || latest.ReceiptID != 0 {
			t.Fatalf("expected invalidated %s task: %+v", state, latest)
		}
		// Supplying today's revision cannot restore an old authorization.
		checkTrialSkipped(t, h, latest, "current-"+task.EventKey)
	}
	revoked := claim("revoked")
	undo := map[string]any{"id": duty, "approvalId": approval}
	trialWrite(t, c, "automation.revoke", undo)
	checkTrialApproval(t, c, duty, 0)
	next := trialWrite(t, c, "automation.approve", dutyInput)
	if next == approval {
		t.Fatal("a new authorization reused an earlier grant")
	}
	trialReject(t, c.invoke(t, "digitalEmployee.automation.revoke", undo, true), "conflict")
	checkTrialApproval(t, c, duty, next)
	stale(revoked, "open")

	held := claim("held")
	trialWrite(t, c, "task.take", held.input())
	checkTrialQueue(t, h)
	checkTrialSkipped(t, h, held, "held-by-human")
	trialWrite(t, c, "task.release", trialTaskFor(t, c, "held", "intake").input())
	stale(held, "open")

	updated := claim("held-before-refresh")
	trialWrite(t, c, "task.take", updated.input())
	sendTrialMail(t, c, duty, updated.ObjectRef, "held-after-refresh", "H01", time.Now().Add(time.Second))
	stale(updated, "superseded")
	refreshed := trialTaskFor(t, c, "held-after-refresh", "intake")
	if refreshed.State != "held" || !refreshed.Mine || refreshed.Automatic {
		t.Fatalf("the same attachment changed hands after refresh: %+v", refreshed)
	}
	trialWrite(t, c, "task.release", refreshed.input())
	stale(refreshed, "open")

	replaced := claim("replaced")
	sendTrialMail(t, c, duty, "replaced", "possible-duplicate", "H03", time.Now().Add(time.Second))
	stale(replaced, "superseded")
	trialReject(t, c.invoke(t, "digitalEmployee.task.file", replaced.input(), true), "conflict")
	if trialTaskFor(t, c, "possible-duplicate", "verify").State != "open" {
		t.Fatal("the new snapshot should require manual review")
	}

	paused := claim("paused")
	trialWrite(t, c, "duty.pause", dutyInput)
	checkTrialQueue(t, h)
	checkTrialSkipped(t, h, paused, "while-paused")
	trialWrite(t, c, "duty.enable", dutyInput)
	stale(paused, "open")
	var receipts int
	if err := pool.QueryRow(t.Context(), "SELECT count(*) FROM digital_employee_receipts").Scan(&receipts); err != nil || receipts != 0 {
		t.Fatalf("stale claims must not file: receipts=%d err=%v", receipts, err)
	}
}

func TestDigitalEmployeeAutomaticAccess(t *testing.T) {
	c, pool, admin := digitalEmployeeFixture(t)
	h := projectHarnessForPool(t, pool, admin)
	worker := trialWorkerActor(t)
	duty, order := newTrialDuty(t, c, "mail"), newTrialDuty(t, c, "order")
	trialReject(t, c.invoke(t, "digitalEmployee.automation.approve", map[string]any{"id": order}, true), "conflict")
	trialWrite(t, c, "automation.approve", map[string]any{"id": duty})
	sendTrialMail(t, c, duty, "mail", "mail", "H01", time.Now())
	task := trialTaskFor(t, c, "mail", "intake")
	checkTrialQueue(t, h, task)
	result, err := h.callWith(t, h.root, automaticFile, task.input(), "human-as-event", contracts.OriginEvent)
	rejected(t, result, err, "forbidden")
	for _, origin := range []contracts.Origin{contracts.OriginHumanUI, contracts.OriginAgent, contracts.OriginAPI, contracts.OriginAutomation, contracts.OriginWorkflow} {
		result, err = h.callWith(t, worker, automaticFile, task.input(), "worker-as-"+string(origin), origin)
		rejected(t, result, err, "forbidden")
	}
	checkTrialQueue(t, h, task)
	const plugin = "com.horizon.digitalemployees"
	var revision int64
	if err := pool.QueryRow(t.Context(), "SELECT revision FROM runtime_installations WHERE tenant_id='tenant-a' AND plugin_id=$1", plugin).Scan(&revision); err != nil {
		t.Fatal(err)
	}
	checkSucceeded(t, c.invoke(t, "application.runtime.application.disable", map[string]any{
		"pluginId": plugin, "applicationId": "digitalemployees", "revision": revision,
	}, true))
	checkTrialQueue(t, h)
	result, err = h.callWith(t, worker, automaticFile, task.input(), "disabled", contracts.OriginEvent)
	rejected(t, result, err, "unavailable")
}
