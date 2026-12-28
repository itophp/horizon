//go:build integration

package tests

import (
	"context"
	"fmt"
	"testing"
	"time"

	"horizon/applications/projects"
	"horizon/foundation/kernel/capability/contracts"
	"horizon/foundation/kernel/capability/gateway"
)

// Only the ordering of the requests is controlled. Calls use the project
// fixture's real Gateway, handlers, sqlc, transaction and outbox. The extra
// transaction holds one row lock and never writes. pg_locks is scoped to a
// relation in this test's unique schema.
func projectRaceHold(t *testing.T, h *projectHarness, query string, args ...any) func() {
	t.Helper()
	tx, err := h.pool.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = tx.Rollback(context.Background()) })
	var id int64
	if err = tx.QueryRow(t.Context(), query, args...).Scan(&id); err != nil {
		t.Fatal(err)
	}
	return func() {
		if err := tx.Rollback(t.Context()); err != nil {
			t.Fatal(err)
		}
	}
}

type projectRaceResult struct {
	r   *contracts.Result
	err error
}

func projectRaceInvoke(t *testing.T, h *projectHarness, actor projectActor, action, key string, input contracts.Input) <-chan projectRaceResult {
	t.Helper()
	ctx, cancel := context.WithTimeout(actor.ctx, 30*time.Second)
	t.Cleanup(cancel)
	done := make(chan projectRaceResult, 1)
	go func() {
		r, err := h.gw.Invoke(ctx, gateway.Request{
			Name: action, Version: "1.0.0", Input: input, Origin: contracts.OriginHumanUI,
			IdempotencyKey: key, CorrelationID: "project-race",
		})
		done <- projectRaceResult{r, err}
	}()
	return done
}

func projectRaceAwaitWrites(t *testing.T, h *projectHarness, table string, n int) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 12*time.Second)
	defer cancel()
	ticker := time.NewTicker(15 * time.Millisecond)
	defer ticker.Stop()
	for {
		var count int
		err := h.pool.QueryRow(ctx, `SELECT count(DISTINCT pid) FROM pg_locks
            WHERE relation = $1::text::regclass AND database=(SELECT oid FROM pg_database WHERE datname=current_database())
            AND mode IN ('RowExclusiveLock','RowShareLock') AND granted AND cardinality(pg_blocking_pids(pid))>0`, table).Scan(&count)
		if err != nil {
			t.Fatalf("waiting for %v blocked writes on %s: %v", n, table, err)
		}
		if count == n {
			return
		}
		select {
		case <-ctx.Done():
			t.Fatalf("blocked writes on %s=%d, expected %d", table, count, n)
		case <-ticker.C:
		}
	}
}

func TestConcurrentProjectOwnerRemoval(t *testing.T) {
	h := newProjectHarness(t)
	owner := h.account(t, "race-owner", projects.ReadPermission, projects.WritePermission, projects.AdminPermission)
	member := h.account(t, "race-member", projects.ReadPermission, projects.WritePermission)
	projectID := rowID(t, h.ok(t, owner, "project.create", map[string]any{"code": "RACE-1", "name": "Concurrent ownership"}))
	input := contracts.Input{"projectId": projectID, "accountId": member.id}
	h.ok(t, owner, "project.member.add", input)
	release := projectRaceHold(t, h, `SELECT id FROM projects WHERE tenant_id='tenant-a' AND id=$1 FOR UPDATE`, projectID)
	removing := projectRaceInvoke(t, h, owner, "project.member.remove", "race-remove-member", input)
	transfer := projectRaceInvoke(t, h, owner, "project.owner.transfer", "race-transfer-owner", input)
	projectRaceAwaitWrites(t, h, "projects", 2)
	release()
	a, b := <-removing, <-transfer
	wantOwner := owner
	if a.r != nil && a.r.Status == contracts.StatusSucceeded {
		succeeded(t, a.r, a.err)
		rejected(t, b.r, b.err, "conflict")
	} else {
		succeeded(t, b.r, b.err)
		rejected(t, a.r, a.err, "forbidden")
		wantOwner = member
	}
	h.ok(t, wantOwner, "project.get", map[string]any{"id": projectID})
	var id int64
	if err := h.pool.QueryRow(t.Context(), `SELECT p.owner_id FROM projects p
		JOIN project_members m ON m.tenant_id=p.tenant_id AND m.project_id=p.id AND m.account_id=p.owner_id
		WHERE p.tenant_id='tenant-a' AND p.id=$1`, projectID).Scan(&id); err != nil || id != wantOwner.id {
		t.Fatalf("project owner must still be a member: id=%d err=%v", id, err)
	}
}

func TestConcurrentProjectDuplicateAssignment(t *testing.T) {
	h := newProjectHarness(t)
	owner := h.account(t, "race-owner", projects.ReadPermission, projects.WritePermission, projects.AdminPermission)
	member := h.account(t, "race-member", projects.ReadPermission, projects.WritePermission)
	projectID := rowID(t, h.ok(t, owner, "project.create", map[string]any{"code": "RACE-2", "name": "Concurrent assignment"}))
	h.ok(t, owner, "project.member.add", map[string]any{"projectId": projectID, "accountId": member.id})
	taskID := rowID(t, h.ok(t, owner, "project.task.create", map[string]any{"projectId": projectID, "title": "Concurrent task"}))
	release := projectRaceHold(t, h, `SELECT id FROM project_tasks WHERE tenant_id='tenant-a' AND id=$1 FOR UPDATE`, taskID)
	first := projectRaceInvoke(t, h, owner, "project.task.assign", "race-assign-first", contracts.Input{"id": taskID, "assigneeId": member.id})
	second := projectRaceInvoke(t, h, owner, "project.task.assign", "race-assign-second", contracts.Input{"id": taskID, "assigneeId": member.id})
	projectRaceAwaitWrites(t, h, "project_tasks", 2)
	release()
	a, b := <-first, <-second
	if a.r == nil || a.r.Status != contracts.StatusSucceeded {
		a, b = b, a
	}
	succeeded(t, a.r, a.err)
	rejected(t, b.r, b.err, "conflict")
	if len(a.r.EventIDs) != 1 {
		t.Fatalf("assignment events: %v", a.r.EventIDs)
	}
	var count int
	err := h.pool.QueryRow(t.Context(), `SELECT count(*) FROM cap_outbox WHERE tenant_id='tenant-a'
		AND aggregate_id=$1 AND event_type='project.task.assigned'`, fmt.Sprint(taskID)).Scan(&count)
	if err != nil || count != 1 {
		t.Fatalf("expected one assignment event, got %d: %v", count, err)
	}
}

func TestPlanOwnerRequiresTransferBeforeRemoval(t *testing.T) {
	h := newProjectHarness(t)
	owner := h.account(t, "plan-lead", projects.ReadPermission, projects.WritePermission, projects.AdminPermission)
	member := h.account(t, "plan-plan-owner", projects.ReadPermission, projects.WritePermission)
	projectID := rowID(t, h.ok(t, owner, "project.create", map[string]any{"code": "RACE-PLAN", "name": "Ownership"}))
	in := map[string]any{"projectId": projectID, "accountId": member.id}
	h.ok(t, owner, "project.member.add", in)
	plan := h.ok(t, owner, "project.plan.create", map[string]any{"projectId": projectID, "planType": "milestone", "title": "Ownership", "content": "Example", "ownerId": member.id})
	id := rowID(t, plan)
	h.ok(t, member, "project.plan.get", map[string]any{"id": id})
	r, err := h.call(t, owner, "project.member.remove", in)
	rejected(t, r, err, "invalid")
	if r == nil || r.Issue == nil || r.Issue.Field != "accountId" || r.Issue.Reason != "projectPlanOwner" {
		t.Fatalf("missing transfer instruction: %+v", r)
	}
	data := h.ok(t, member, "project.plan.get", map[string]any{"id": id})
	if got := decodePayload[struct{ OwnerID int64 }](t, data.Data).OwnerID; got != member.id {
		t.Fatalf("blocked removal changed owner to %d", got)
	}
	h.ok(t, owner, "project.plan.update", map[string]any{"id": id, "title": "Transferred", "ownerId": owner.id})
	h.ok(t, owner, "project.member.remove", in)
	r, err = h.call(t, member, "project.plan.get", map[string]any{"id": id})
	rejected(t, r, err, "not_found")
}

func TestConcurrentPlanOwnershipAndMemberRemoval(t *testing.T) {
	h := newProjectHarness(t)
	member := h.account(t, "plan-race-member", projects.ReadPermission)
	for _, action := range []string{"project.plan.create", "project.plan.update"} {
		t.Run(action, func(t *testing.T) {
			projectID := rowID(t, h.ok(t, h.root, "project.create", map[string]any{"code": "RACE-" + action[len("project.plan."):], "name": "Plan membership"}))
			in := contracts.Input{"projectId": projectID, "accountId": member.id}
			h.ok(t, h.root, "project.member.add", in)
			plan := contracts.Input{"projectId": projectID, "title": "Plan", "ownerId": member.id}
			if action == "project.plan.update" {
				plan["ownerId"] = h.root.id
				id := rowID(t, h.ok(t, h.root, "project.plan.create", plan))
				plan = contracts.Input{"id": id, "title": "Updated", "ownerId": member.id}
			}
			release := projectRaceHold(t, h, `SELECT id FROM projects WHERE tenant_id='tenant-a' AND id=$1 FOR UPDATE`, projectID)
			change := projectRaceInvoke(t, h, h.root, action, action+"-change", plan)
			remove := projectRaceInvoke(t, h, h.root, "project.member.remove", action+"-remove", in)
			projectRaceAwaitWrites(t, h, "projects", 2)
			release()
			a, b := <-change, <-remove
			if a.r == nil || a.r.Status != contracts.StatusSucceeded {
				a, b = b, a
			}
			succeeded(t, a.r, a.err)
			rejected(t, b.r, b.err, "invalid")
			var invalid int
			if err := h.pool.QueryRow(t.Context(), `SELECT count(*) FROM project_plans p
				WHERE p.tenant_id='tenant-a' AND p.project_id=$1 AND NOT EXISTS (
					SELECT 1 FROM project_members m WHERE m.tenant_id=p.tenant_id AND m.project_id=p.project_id AND m.account_id=p.owner_id)`, projectID).Scan(&invalid); err != nil || invalid != 0 {
				t.Fatalf("plans without a member owner: %d err=%v", invalid, err)
			}
		})
	}
}

func TestDirectReceiptFailureRollsBackBusinessAndOutbox(t *testing.T) {
	h := newProjectHarness(t)
	actor := h.account(t, "direct-receipt", projects.ReadPermission, projects.WritePermission, projects.AdminPermission)
	ctx := t.Context()
	// Reject only the final success receipt in the disposable test schema.
	_, err := h.pool.Exec(ctx, "ALTER TABLE cap_invocations ADD CONSTRAINT receipt_fault CHECK (idempotency_key <> 'receipt-test' OR status <> 'succeeded')")
	if err != nil {
		t.Fatal(err)
	}
	req := gateway.Request{Name: "project.create", Version: "1.0.0", Origin: contracts.OriginHumanUI, Input: contracts.Input{"code": "RECEIPT", "name": "Receipt test"}, IdempotencyKey: "receipt-test"}
	_, err = h.gw.Invoke(actor.ctx, req)
	if err == nil {
		t.Fatal("expected injected fault")
	}
	var rows, events, invocations int
	if err := h.pool.QueryRow(ctx, `SELECT (SELECT count(*) FROM projects WHERE code='RECEIPT'),
		(SELECT count(*) FROM cap_outbox WHERE event_type='project.created'),
		(SELECT count(*) FROM cap_invocations WHERE idempotency_key='receipt-test')`).Scan(&rows, &events, &invocations); err != nil {
		t.Fatal(err)
	}
	if rows != 0 || events != 0 || invocations != 0 {
		t.Fatalf("partial commit: projects=%d events=%d invocations=%d", rows, events, invocations)
	}
	if _, err = h.pool.Exec(ctx, "ALTER TABLE cap_invocations DROP CONSTRAINT receipt_fault"); err != nil {
		t.Fatal(err)
	}
	first, err := h.gw.Invoke(actor.ctx, req)
	succeeded(t, first, err)
	replay, err := h.gw.Invoke(actor.ctx, req)
	succeeded(t, replay, err)
	if !replay.Replayed || replay.InvocationID != first.InvocationID || len(first.EventIDs) != 1 || len(replay.EventIDs) != 1 || first.EventIDs[0] != replay.EventIDs[0] {
		t.Fatalf("unstable replay: first=%+v replay=%+v", first, replay)
	}
}
