//go:build integration

package tests

import (
	"context"
	"errors"
	"testing"
	"time"

	"horizon/foundation/ai/harness"
	"horizon/foundation/ai/triggers"
	"horizon/foundation/kernel/capability/contracts"
	"horizon/internal/repository/dbgen"
)

func TestTriggerFinishOutlivesModelDeadline(t *testing.T) {
	_, pool, root := iamFixture(t)
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	const tenant = "tenant-a"
	store := triggers.NewStore(pool)
	policies, err := store.PoliciesForEvent(ctx, tenant, "project.task.assigned")
	if err != nil {
		t.Fatal(err)
	}
	var policy triggers.Policy
	for _, p := range policies {
		if p.ID == "project-task-brief" {
			policy = p
		}
	}
	if policy.ID == "" {
		t.Fatal("missing seeded project-task-brief policy")
	}
	// Call the real trigger Store at the Engine.run timeout boundary.
	// Simulate an already elapsed model deadline instead of invoking a model
	// or waiting three minutes. A valid deadline is the control case.
	for _, expired := range []bool{false, true} {
		eventID := "finish-control"
		if expired {
			eventID = "finish-expired"
		}
		id, ok, err := store.Claim(ctx, tenant, policy, eventID)
		if err != nil || !ok {
			t.Fatalf("initial claim: %v %v", ok, err)
		}
		finishCtx := ctx
		if expired {
			expiredCtx, stop := context.WithDeadline(ctx, time.Now().Add(-time.Second))
			defer stop()
			if !errors.Is(expiredCtx.Err(), context.DeadlineExceeded) {
				t.Fatal("deadline fixture failed")
			}
			finishCtx = expiredCtx
		}
		if err := store.Finish(finishCtx, tenant, id, triggers.Failed, "timeout", 0); err != nil {
			t.Fatal(err)
		}
		var status string
		var finished bool
		if err = pool.QueryRow(ctx, "SELECT status,finished_at IS NOT NULL FROM ai_trigger_executions WHERE tenant_id=$1 AND id=$2", tenant, id).Scan(&status, &finished); err != nil {
			t.Fatal(err)
		}
		_, reclaimed, err := store.Claim(ctx, tenant, policy, eventID)
		if err != nil {
			t.Fatal(err)
		}
		if reclaimed || status != triggers.Failed || !finished {
			t.Fatalf("expired=%v status=%s finished=%v reclaimed=%v", expired, status, finished, reclaimed)
		}
		if err := store.Finish(ctx, tenant, id, triggers.Completed, "", 0); contracts.Code(err) != "conflict" {
			t.Fatalf("late success overwrote failure: %v", err)
		}
	}

	runs := harness.NewStore(pool)
	q := dbgen.New(pool)
	for _, status := range []string{harness.StatusCompleted, harness.StatusFailed, harness.StatusAwaitingApproval} {
		eventID := "trigger-status-" + status
		execution, ok, err := store.Claim(ctx, tenant, policy, eventID)
		if !ok || err != nil {
			t.Fatalf("status claim: %v %v", ok, err)
		}
		in := harness.Run{TenantID: tenant, AccountID: root.ID, DepartmentID: root.DepartmentID, Agent: "trigger-test", Model: "test", Question: "Review", TraceID: eventID, CorrelationID: eventID, CausationID: eventID, Origin: string(contracts.OriginEvent), TriggerPolicy: policy.ID, EventID: eventID}
		run, err := runs.StartTrigger(ctx, execution, in)
		if err != nil {
			t.Fatal(err)
		}
		var running bool
		if err := pool.QueryRow(ctx, `SELECT status='running' AND run_id=$3 AND started_at IS NOT NULL AND finished_at IS NULL FROM ai_trigger_executions WHERE tenant_id=$1 AND id=$2`, tenant, execution, run.ID).Scan(&running); err != nil || !running {
			t.Fatalf("claim not linked at task start: %v", err)
		}
		if _, err := runs.StartTrigger(ctx, execution, in); contracts.Code(err) != "conflict" {
			t.Fatalf("second trigger start: %v", err)
		}
		var n int
		if err := pool.QueryRow(ctx, `SELECT count(*) FROM ai_runs WHERE tenant_id=$1 AND event_id=$2`, tenant, eventID).Scan(&n); err != nil || n != 1 {
			t.Fatalf("orphan task: %d %v", n, err)
		}
		if _, err := pool.Exec(ctx, `UPDATE ai_trigger_executions SET started_at=now()-interval '10 minutes' WHERE tenant_id=$1 AND id=$2`, tenant, execution); err != nil {
			t.Fatal(err)
		}
		if n, err := q.AITriggerReconcileRuns(ctx, 180); err != nil || n != 0 {
			t.Fatalf("active task was reconciled: %d %v", n, err)
		}
		if err := runs.Finish(ctx, tenant, run.ID, harness.Result{Status: status}); err != nil {
			t.Fatal(err)
		}
		if n, err := q.AITriggerReconcileRuns(ctx, 180); err != nil || n != 1 {
			t.Fatalf("lost outcome was not reconciled: %d %v", n, err)
		}
		want := triggers.Completed
		if status == harness.StatusFailed {
			want = triggers.Failed
		}
		var got string
		if err := pool.QueryRow(ctx, `SELECT status FROM ai_trigger_executions WHERE tenant_id=$1 AND id=$2 AND finished_at IS NOT NULL AND run_id=$3`, tenant, execution, run.ID).Scan(&got); err != nil || got != want {
			t.Fatalf("restored status %q, want %s: %v", got, want, err)
		}
		if status == harness.StatusAwaitingApproval {
			if _, err := q.CapAppendEvent(ctx, dbgen.CapAppendEventParams{DeliveryProtocol: 1, TenantID: tenant, EventID: eventID, EventType: policy.EventType, AggregateType: "project_task", AggregateID: "1", Payload: []byte("{}"), AccountID: root.ID}); err != nil {
				t.Fatal(err)
			}
			items, err := q.CapListEvents(ctx, dbgen.CapListEventsParams{TenantID: tenant, AccountID: root.ID, MaxRows: 1})
			if err != nil || len(items) != 1 || items[0].AiStatus != "awaiting_approval" {
				t.Fatalf("waiting task marked completed: %v %v", items, err)
			}
		}
	}
}
