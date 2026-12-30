//go:build integration

package tests

import (
	"context"
	"testing"
	"time"

	"horizon/deployment/database"
	"horizon/foundation/system/memory"
	"horizon/internal/repository/dbgen"
)

func TestMemoryProjectionQueueUpgradeAndIdle(t *testing.T) {
	_, pool, root := iamFixture(t)
	ctx := t.Context()
	// Simulate a pre-upgrade invocation, then reapply the deployment twice.
	if _, err := pool.Exec(ctx, "DROP TRIGGER memory_capture_invocation ON cap_invocations"); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO cap_invocations
	 (tenant_id,account_id,invocation_id,capability,capability_version,origin,status,input_digest,trace_id)
	 VALUES ('tenant-a',$1,'late-result','example.record.create','1.0.0','agent','executing','digest','trace')`, root.ID); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if fresh, err := database.Initialize(ctx, pool.Config().ConnString(), database.Options{SkipAdministrator: true}); err != nil || fresh {
			t.Fatalf("upgrade fresh=%v, err=%v", fresh, err)
		}
	}
	c := memory.NewConsumer(pool)
	check := func(want int) {
		t.Helper()
		var events int
		if err := pool.QueryRow(ctx, `SELECT count(*) FROM memory_events WHERE tenant_id='tenant-a' AND invocation_id='late-result'`).Scan(&events); err != nil || events != want {
			t.Fatalf("projected=%d want=%d err=%v", events, want, err)
		}
	}
	if err := c.Once(ctx); err != nil {
		t.Fatal(err)
	}
	check(2)
	q := dbgen.New(pool)
	if _, err := pool.Exec(ctx, `UPDATE cap_invocations SET status='awaiting_approval'
		WHERE tenant_id='tenant-a' AND invocation_id='late-result'`); err != nil {
		t.Fatal(err)
	}
	if work, err := q.MemoryPendingWork(ctx); err != nil || work.Projections {
		t.Fatalf("intermediate update scheduled a result: %+v %v", work, err)
	}
	if _, err := pool.Exec(ctx, `UPDATE cap_invocations SET status='succeeded',finished_at=now() WHERE tenant_id='tenant-a' AND invocation_id='late-result';
	 INSERT INTO cap_events (tenant_id,event_id,event_type,aggregate_type,aggregate_id)
	  VALUES ('tenant-a','independent','example.record.created','example_record','42');
	 ALTER TABLE memory_events ADD CONSTRAINT test_reject_result CHECK (event_id<>'agent-tool:late-result:succeeded') NOT VALID`); err != nil {
		t.Fatal(err)
	}
	if err := c.Once(ctx); err == nil {
		t.Fatal("expected a projection failure")
	}
	check(2)
	var done bool
	if err := pool.QueryRow(ctx, `SELECT completed_at IS NOT NULL FROM memory_event_inbox
		WHERE tenant_id='tenant-a' AND event_id='independent'`).Scan(&done); err != nil || !done {
		t.Fatalf("projection failure blocked the independent inbox: done=%v err=%v", done, err)
	}
	if _, err := pool.Exec(ctx, "ALTER TABLE memory_events DROP CONSTRAINT test_reject_result"); err != nil {
		t.Fatal(err)
	}
	if err := c.Once(ctx); err != nil {
		t.Fatal(err)
	}
	check(4)
	if err := q.MemoryReconcileProjections(ctx, 100); err != nil {
		t.Fatal(err)
	}
	if work, err := q.MemoryPendingWork(ctx); err != nil || work.Projections || work.Events {
		t.Fatalf("idle queue: %+v %v", work, err)
	}
	// Holding the history tables exclusively proves an empty tick does not
	// even read them, independently of machine speed or planner preferences.
	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx)
	if _, err = tx.Exec(ctx, "LOCK TABLE cap_events,cap_invocations,ai_runs,memory_events IN ACCESS EXCLUSIVE MODE"); err != nil {
		t.Fatal(err)
	}
	idle, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	if err = c.Once(idle); err != nil {
		t.Fatalf("empty tick accessed locked history: %v", err)
	}
}
