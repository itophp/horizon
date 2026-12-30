//go:build integration

package tests

import (
	"testing"
	"time"

	db "horizon/internal/repository/dbgen/digitalemployeedb"
)

func TestDigitalEmployeeQueueBoundaries(t *testing.T) {
	c, pool, admin := digitalEmployeeFixture(t)
	ctx := t.Context()
	h := projectHarnessForPool(t, pool, admin)
	add := func(key string) (int64, trialTask) {
		t.Helper()
		duty := newTrialDuty(t, c, "mail")
		trialWrite(t, c, "automation.approve", map[string]any{"id": duty})
		sendTrialMail(t, c, duty, key, key, "H01", time.Now().UTC())
		return duty, trialTaskFor(t, c, key, "intake")
	}
	duty, first := add("busy")
	q := db.New(pool)
	head, err := q.ListAutomatic(ctx, db.ListAutomaticParams{PageSize: 1})
	if err != nil || len(head) != 1 || head[0].ID != first.ID || head[0].ThroughID != first.ID {
		t.Fatalf("invalid queue boundary: %+v %v", head, err)
	}
	_, second := add("next")
	// A continuous stream of new tasks must not prevent the cursor wrapping
	// back to an earlier failure. Only the next scan includes later arrivals.
	tail, err := q.ListAutomatic(ctx, db.ListAutomaticParams{PageSize: 1, AfterID: first.ID, ThroughID: head[0].ThroughID})
	if err != nil || len(tail) != 0 {
		t.Fatalf("scan did not end: %+v %v", tail, err)
	}
	checkTrialQueue(t, h, first, second)
	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx)
	if _, err := tx.Exec(ctx, "SELECT id FROM digital_employee_duties WHERE tenant_id='tenant-a' AND id=$1 FOR UPDATE", duty); err != nil {
		t.Fatal(err)
	}
	runTrialIntake(t, h, second)
	checkTrialQueue(t, h, first)
	if err := tx.Rollback(ctx); err != nil {
		t.Fatal(err)
	}
	runTrialIntake(t, h, first)
	checkTrialQueue(t, h)
}
