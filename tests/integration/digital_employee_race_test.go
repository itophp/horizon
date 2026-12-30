//go:build integration

package tests

import (
	"context"
	"sync"
	"testing"
	"time"

	"horizon/foundation/kernel/capability/contracts"
)

func TestDigitalEmployeeHeldForwardReturn(t *testing.T) {
	c, pool, admin := digitalEmployeeFixture(t)
	h := projectHarnessForPool(t, pool, admin)
	other := h.account(t, "second-handler", "digitalEmployee.task.decline", "digitalEmployee.task.take", "digitalEmployee.task.release")
	mail, order := newTrialDuty(t, c, "mail"), newTrialDuty(t, c, "order")
	for _, key := range []string{"declined-with-note", "declined-without-note"} {
		sendTrialMail(t, c, mail, key, key, "C01", time.Now())
		trialWrite(t, c, "task.take", trialTaskFor(t, c, key, "customer").input())
		forward := trialTaskFor(t, c, key, "customer").input()
		forward["targetDutyId"] = order
		trialWrite(t, c, "task.forward", forward)
		waiting := trialTaskFor(t, c, key, "customer")
		child := trialTaskFor(t, c, key, "followup")
		if waiting.State != "waiting" || !waiting.Mine || child.ParentID != waiting.ID {
			t.Fatalf("missing original owner or child link: %+v %+v", waiting, child)
		}
		decline := child.input()
		var note string
		if key == "declined-with-note" {
			note = "生产信息不全，无法承诺交期"
			decline["note"] = note
		}
		h.ok(t, other, "digitalEmployee.task.decline", decline)
		returned := trialTaskFor(t, c, key, "customer")
		if returned.State != "held" || !returned.Mine || !returned.Available || returned.Revision <= waiting.Revision || returned.Note != note || trialTaskFor(t, c, key, "followup").State != "declined" {
			t.Fatalf("decline did not return the task to its owner: %+v", returned)
		}
		res, err := h.call(t, other, "digitalEmployee.task.release", returned.input())
		rejected(t, res, err, "forbidden")
		trialWrite(t, c, "task.release", returned.input())
		h.ok(t, other, "digitalEmployee.task.take", trialTaskFor(t, c, key, "customer").input())
		changed := trialTaskFor(t, c, key, "customer")
		if changed.Mine || changed.Available || changed.State != "held" {
			t.Fatalf("previous owner retained access: %+v", changed)
		}
		trialReject(t, c.invoke(t, "digitalEmployee.task.complete", returned.input(), true), "conflict")
		trialReject(t, c.invoke(t, "digitalEmployee.task.release", changed.input(), true), "forbidden")
		h.ok(t, other, "digitalEmployee.task.release", changed.input())
	}
}

type trialAttempt struct {
	actor  projectActor
	name   string
	input  map[string]any
	origin contracts.Origin
}

type trialOutcome struct {
	result *contracts.Result
	err    error
}

// Only the gateway and database are shared. The sequential test harness's
// call counter is not safe to share, so use independent invocation keys.
func raceTrialCalls(t *testing.T, h *projectHarness, left, right trialAttempt) (trialOutcome, trialOutcome) {
	t.Helper()
	start := make(chan struct{})
	var outcomes [2]trialOutcome
	var calls sync.WaitGroup
	for i, op := range []trialAttempt{left, right} {
		calls.Go(func() {
			<-start
			key := []string{"first-", "second-"}[i] + op.name
			outcomes[i].result, outcomes[i].err = h.callWith(t, op.actor, op.name, op.input, key, op.origin)
		})
	}
	close(start)
	calls.Wait()
	return outcomes[0], outcomes[1]
}

func checkTrialEvent(t *testing.T, h *projectHarness, r *contracts.Result, event string) {
	t.Helper()
	var actual string
	if err := h.pool.QueryRow(t.Context(), `SELECT event_type FROM cap_outbox WHERE tenant_id='tenant-a' AND invocation_id=$1`, r.InvocationID).Scan(&actual); err != nil || len(r.EventIDs) != 1 || actual != "digitalEmployee."+event {
		t.Fatalf("expected %s for %s, got %s, events=%d err=%v", event, r.InvocationID, actual, len(r.EventIDs), err)
	}
}

func TestDigitalEmployeeSameTaskFilingRace(t *testing.T) {
	c, pool, admin := digitalEmployeeFixture(t)
	h := projectHarnessForPool(t, pool, admin)
	duty := newTrialDuty(t, c, "mail")
	trialWrite(t, c, "automation.approve", map[string]any{"id": duty})
	sendTrialMail(t, c, duty, "same-task", "same-task", "H01", time.Now())
	task := trialTaskFor(t, c, "same-task", "intake")
	checkTrialQueue(t, h, task)
	manual, automatic := raceTrialCalls(t, h,
		trialAttempt{h.root, "digitalEmployee.task.file", task.input(), contracts.OriginHumanUI},
		trialAttempt{trialWorkerActor(t), automaticFile, task.input(), contracts.OriginEvent})
	succeeded(t, automatic.result, automatic.err)
	r := onlyTrialReceipt(t, c)
	done := trialTaskFor(t, c, "same-task", "intake")
	if done.State != "done" || done.Revision != task.Revision+1 || done.ReceiptID != r.ID || r.TaskID != task.ID {
		t.Fatalf("expected a single state transition and receipt: %+v %+v", done, r)
	}
	if r.Automatic {
		rejected(t, manual.result, manual.err, "conflict")
		checkTrialEvent(t, h, automatic.result, "automation.filed")
	} else {
		succeeded(t, manual.result, manual.err)
		checkTrialEvent(t, h, manual.result, "task.filed")
		checkTrialEvent(t, h, automatic.result, "automation.skipped")
	}
	checkTrialQueue(t, h)
}

func TestDigitalEmployeeApprovalRace(t *testing.T) {
	c, pool, admin := digitalEmployeeFixture(t)
	h := projectHarnessForPool(t, pool, admin)
	duty := newTrialDuty(t, c, "mail")
	const approve = "digitalEmployee.automation.approve"
	a := h.account(t, "first-approver", approve)
	b := h.account(t, "second-approver", approve)
	revoker := h.account(t, "separate-revoker", "digitalEmployee.automation.revoke")
	winner, loser := raceTrialCalls(t, h,
		trialAttempt{a, approve, map[string]any{"id": duty}, contracts.OriginHumanUI},
		trialAttempt{b, approve, map[string]any{"id": duty}, contracts.OriginHumanUI})
	approvedBy := a.id
	if winner.err != nil {
		winner, loser = loser, winner
		approvedBy = b.id
	}
	succeeded(t, winner.result, winner.err)
	rejected(t, loser.result, loser.err, "conflict")
	checkTrialEvent(t, h, winner.result, "automation.approved")
	approval := rowID(t, winner.result)
	checkTrialApproval(t, c, duty, approval)
	sendTrialMail(t, c, duty, "revoking", "revoking", "H01", time.Now())
	task := trialTaskFor(t, c, "revoking", "intake")
	checkTrialQueue(t, h, task)
	revoke, automatic := raceTrialCalls(t, h,
		trialAttempt{revoker, "digitalEmployee.automation.revoke", map[string]any{"id": duty, "approvalId": approval}, contracts.OriginHumanUI},
		trialAttempt{trialWorkerActor(t), automaticFile, task.input(), contracts.OriginEvent})
	succeeded(t, revoke.result, revoke.err)
	succeeded(t, automatic.result, automatic.err)
	checkTrialEvent(t, h, revoke.result, "automation.revoked")
	checkTrialApproval(t, c, duty, 0)
	checkTrialQueue(t, h)
	var approvals, receipts int
	if err := pool.QueryRow(t.Context(), `
		SELECT count(*) FILTER (WHERE id=$1 AND approved_by=$2 AND revoked_by=$3 AND revoked_at IS NOT NULL),
			(SELECT count(*) FROM digital_employee_receipts WHERE tenant_id='tenant-a')
		FROM digital_employee_approvals WHERE tenant_id='tenant-a' AND duty_id=$4`, approval, approvedBy, revoker.id, duty).Scan(&approvals, &receipts); err != nil || approvals != 1 {
		t.Fatalf("approval attribution lost: matching=%d err=%v", approvals, err)
	}
	after := trialTaskFor(t, c, "revoking", "intake")
	if after.Automatic || after.Revision != task.Revision+1 {
		t.Fatalf("expected a single transition after the race: %+v", after)
	}
	switch after.State {
	case "open":
		if after.ReceiptID != 0 || receipts != 0 {
			t.Fatal("revocation won, but a receipt was created")
		}
		checkTrialEvent(t, h, automatic.result, "automation.skipped")
	case "done":
		r := onlyTrialReceipt(t, c)
		if !r.Automatic || r.ID != after.ReceiptID || r.TaskID != task.ID {
			t.Fatal("revocation changed the already committed receipt")
		}
		checkTrialEvent(t, h, automatic.result, "automation.filed")
	default:
		t.Fatalf("unexpected state after revocation: %+v", after)
	}
}

func TestDigitalEmployeeLockedDutyDispatch(t *testing.T) {
	c, pool, admin := digitalEmployeeFixture(t)
	h := projectHarnessForPool(t, pool, admin)
	duty := newTrialDuty(t, c, "mail")
	trialWrite(t, c, "automation.approve", map[string]any{"id": duty})
	sendTrialMail(t, c, duty, "locked", "locked", "H01", time.Now())
	task := trialTaskFor(t, c, "locked", "intake")
	checkTrialQueue(t, h, task)
	ctx := t.Context()
	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx)
	var pid int32
	if err := tx.QueryRow(ctx, `SELECT pg_backend_pid() FROM digital_employee_duties
		WHERE tenant_id='tenant-a' AND id=$1 FOR UPDATE`, duty).Scan(&pid); err != nil {
		t.Fatal(err)
	}
	// Keep the duty locked until the real gateway has both encountered the
	// contention as a timer and waited for the lock as a human operator.
	worker := trialWorkerActor(t)
	var cancel context.CancelFunc
	worker.ctx, cancel = context.WithTimeout(worker.ctx, 5*time.Second)
	defer cancel()
	res, err := h.callWith(t, worker, automaticFile, task.input(), "locked-auto", contracts.OriginEvent)
	succeeded(t, res, err)
	checkTrialEvent(t, h, res, "automation.skipped")
	if current := trialTaskFor(t, c, "locked", "intake"); current != task {
		t.Fatalf("the skipped claim must remain eligible: %+v", current)
	}

	operator := h.root
	operator.ctx, cancel = context.WithTimeout(operator.ctx, 10*time.Second)
	defer cancel()
	done := make(chan trialOutcome, 1)
	go func() {
		r, err := h.callWith(t, operator, "digitalEmployee.task.file", task.input(), "locked-manual", contracts.OriginHumanUI)
		done <- trialOutcome{r, err}
	}()
	// Check contention on this connection only; no sleep-based timing assertions.
	tick := time.NewTicker(20 * time.Millisecond)
	defer tick.Stop()
	for {
		var waiting bool
		if err := tx.QueryRow(operator.ctx, `SELECT EXISTS (SELECT FROM pg_stat_activity
			WHERE $1::integer=ANY(pg_blocking_pids(pid)))`, pid).Scan(&waiting); err != nil {
			t.Fatal(err)
		}
		if waiting {
			break
		}
		select {
		case early := <-done:
			t.Fatalf("human invocation did not wait for the lock: %+v", early)
		case <-tick.C:
		case <-operator.ctx.Done():
			t.Fatal("human invocation never reached the locked duty")
		}
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	human := <-done
	succeeded(t, human.result, human.err)
	checkTrialEvent(t, h, human.result, "task.filed")
	if r := onlyTrialReceipt(t, c); r.TaskID != task.ID || r.Automatic {
		t.Fatalf("unexpected receipt after the lock was released: %+v", r)
	}
	checkTrialQueue(t, h)
}
