//go:build integration

package tests

import (
	"context"
	"testing"
	"time"

	"horizon/foundation/kernel/eventhub"
	"horizon/foundation/kernel/outbox"
	"horizon/internal/repository/dbgen"
)

func TestOutboxConcurrentPublication(t *testing.T) {
	_, pool, root := iamFixture(t)
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	// Provisioning the tenant also enqueues events. Settle those before
	// attaching this test's subscriber or injecting a publication failure.
	if _, err := outbox.NewRelay(pool, nil).Once(ctx); err != nil {
		t.Fatal(err)
	}
	q := dbgen.New(pool)
	hub := eventhub.NewHub()
	dispatched := make(chan string, 4)
	hub.Subscribe(func(ctx context.Context, event eventhub.Event) { dispatched <- event.EventID })
	relay := outbox.NewRelay(pool, hub)
	event := outbox.NewEvent("tenant-a", "example.record.created", "example_record", "41", map[string]any{"id": 41}, outbox.Meta{AccountID: root.ID})
	if err := outbox.AppendTx(ctx, q, event); err != nil {
		t.Fatal(err)
	}
	var id int64
	if err := pool.QueryRow(ctx, `UPDATE cap_outbox SET attempts=4 WHERE tenant_id=$1 AND event_id=$2 RETURNING id`, event.TenantID, event.EventID).Scan(&id); err != nil {
		t.Fatal(err)
	}

	// Pause the first relay after it claims the row but before publication.
	block, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer block.Rollback(ctx)
	if _, err = block.Exec(ctx, "LOCK TABLE cap_events IN SHARE MODE"); err != nil {
		t.Fatal(err)
	}
	result := make(chan error, 1)
	go func() { _, err := relay.Once(ctx); result <- err }()
	ticker := time.NewTicker(15 * time.Millisecond)
	defer ticker.Stop()
	for {
		var waiting bool
		if err := pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM pg_locks WHERE
			relation='cap_events'::regclass AND database=(SELECT oid FROM pg_database WHERE datname=current_database())
			AND mode='RowExclusiveLock' AND NOT granted)`).Scan(&waiting); err != nil {
			t.Fatal(err)
		}
		if waiting {
			break
		}
		select {
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		case <-ticker.C:
		}
	}
	if n, err := outbox.NewRelay(pool, nil).Once(ctx); err != nil || n != 0 {
		t.Fatalf("second relay touched a locked row: %d %v", n, err)
	}
	if err := block.Rollback(ctx); err != nil {
		t.Fatal(err)
	}
	if err := <-result; err != nil {
		t.Fatal(err)
	}
	select {
	case got := <-dispatched:
		if got != event.EventID {
			t.Fatal(got)
		}
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	if n, err := q.CapMarkOutboxFailed(ctx, dbgen.CapMarkOutboxFailedParams{ID: id, Attempts: 5}); err != nil || n != 0 {
		t.Fatalf("late failure changed publication: %d %v", n, err)
	}
	var status string
	var attempts, events int
	if err := pool.QueryRow(ctx, `SELECT o.status,o.attempts,(SELECT count(*) FROM cap_events e WHERE e.tenant_id=o.tenant_id AND e.event_id=o.event_id) FROM cap_outbox o WHERE o.id=$1 AND o.published_at IS NOT NULL`, id).Scan(&status, &attempts, &events); err != nil || status != "published" || attempts != 5 || events != 1 {
		t.Fatalf("status=%s attempts=%d events=%d: %v", status, attempts, events, err)
	}

	// Reconcile a legacy row where the event was appended before its mark.
	if _, err := pool.Exec(ctx, `UPDATE cap_outbox SET status='pending',published_at=NULL WHERE id=$1`, id); err != nil {
		t.Fatal(err)
	}
	if n, err := relay.Once(ctx); err != nil || n != 1 {
		t.Fatalf("reconcile: %d %v", n, err)
	}
	select {
	case duplicate := <-dispatched:
		t.Fatalf("duplicate notification %s", duplicate)
	case <-time.After(100 * time.Millisecond):
	}
}

func TestOutboxFailedPublicationDoesNotBlockBatch(t *testing.T) {
	_, pool, root := iamFixture(t)
	ctx := t.Context()
	// Provisioning the tenant also enqueues events. Settle those before
	// attaching this test's subscriber or injecting a publication failure.
	if _, err := outbox.NewRelay(pool, nil).Once(ctx); err != nil {
		t.Fatal(err)
	}
	q := dbgen.New(pool)
	for _, id := range []string{"retry", "exhausted", "ok"} {
		ev := outbox.NewEvent("tenant-a", "example.record.created", "example_record", id, map[string]any{"id": id}, outbox.Meta{AccountID: root.ID})
		if err := outbox.AppendTx(ctx, q, ev); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := pool.Exec(ctx, `UPDATE cap_outbox SET attempts=4 WHERE aggregate_id='exhausted';
		ALTER TABLE cap_events ADD CONSTRAINT outbox_fault CHECK(aggregate_id NOT IN ('retry','exhausted'))`); err != nil {
		t.Fatal(err)
	}
	n, err := outbox.NewRelay(pool, nil).Once(ctx)
	if n != 1 || err == nil {
		t.Fatalf("expected a partial batch with reported failures, got %d %v", n, err)
	}
	var retry, exhausted, ok, events int
	if err := pool.QueryRow(ctx, `SELECT
		count(*) FILTER(WHERE aggregate_id='retry' AND status='pending' AND attempts=1 AND available_at>now()),
		count(*) FILTER(WHERE aggregate_id='exhausted' AND status='failed' AND attempts=5),
		count(*) FILTER(WHERE aggregate_id='ok' AND status='published' AND attempts=1),
		(SELECT count(*) FROM cap_events WHERE aggregate_id IN ('retry','exhausted','ok'))
		FROM cap_outbox WHERE tenant_id='tenant-a'`).Scan(&retry, &exhausted, &ok, &events); err != nil || retry != 1 || exhausted != 1 || ok != 1 || events != 1 {
		t.Fatalf("retry=%d exhausted=%d ok=%d events=%d: %v", retry, exhausted, ok, events, err)
	}
}

// A committed publication followed by process loss has no pending outbox row
// to wake a replacement subscriber. Historical events must stay inventory-only.
func TestOutboxLegacyNotificationGap(t *testing.T) {
	_, pool, root := iamFixture(t)
	ctx := t.Context()
	q := dbgen.New(pool)
	event := outbox.NewEvent("tenant-a", "project.task.assigned", "project_task", "41", map[string]any{"taskId": 41}, outbox.Meta{AccountID: root.ID})
	if err := outbox.AppendTx(ctx, q, event); err != nil {
		t.Fatal(err)
	}
	if _, err := outbox.NewRelay(pool, nil).Once(ctx); err != nil {
		t.Fatal(err)
	}
	if n, err := outbox.NewRelay(pool, eventhub.NewHub()).Once(ctx); err != nil || n != 0 {
		t.Fatalf("replayed published events: %d %v", n, err)
	}
	var published, matching, claimed int
	if err := pool.QueryRow(ctx, `SELECT count(*),
		(SELECT count(*) FROM ai_trigger_policies WHERE event_type=$3 AND tenant_id IN ($1,'*') AND enabled),
		(SELECT count(*) FROM ai_trigger_executions WHERE tenant_id=$1 AND event_id=$2)
		FROM cap_outbox o JOIN cap_events e USING (tenant_id,event_id)
		WHERE o.tenant_id=$1 AND o.event_id=$2 AND o.status='published'`, event.TenantID, event.EventID, event.Type).Scan(&published, &matching, &claimed); err != nil || published != 1 || matching == 0 || claimed != 0 {
		t.Fatalf("legacy gap: published=%d policies=%d executions=%d: %v", published, matching, claimed, err)
	}
}
