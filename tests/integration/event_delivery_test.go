//go:build integration

package tests

import (
	"context"
	"errors"
	"fmt"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"horizon/foundation/ai/harness"
	"horizon/foundation/ai/knowledge"
	"horizon/foundation/ai/triggers"
	"horizon/foundation/kernel/capability/contracts"
	"horizon/foundation/kernel/capability/gateway"
	"horizon/foundation/kernel/eventhub"
	"horizon/foundation/kernel/outbox"
	"horizon/internal/repository/dbgen"
)

type testLaunch func(context.Context, harness.TriggerInput) (*harness.Run, error)

func (f testLaunch) RunTrigger(ctx context.Context, in harness.TriggerInput) (*harness.Run, error) {
	return f(ctx, in)
}

type testCleanup func(context.Context, eventhub.Event) error

func (f testCleanup) CleanupPreviousVersion(ctx context.Context, e eventhub.Event) error {
	return f(ctx, e)
}

func deliveryFixture(t *testing.T, h *projectHarness, l triggers.Launcher, c triggers.Cleaner) *triggers.Queue {
	t.Helper()
	if l == nil {
		l = testLaunch(func(context.Context, harness.TriggerInput) (*harness.Run, error) {
			t.Error("unexpected trigger")
			return nil, errors.New("unexpected")
		})
	}
	if c == nil {
		c = testCleanup(func(context.Context, eventhub.Event) error {
			t.Error("unexpected cleanup")
			return errors.New("unexpected")
		})
	}
	w, err := triggers.NewQueue(triggers.DeliverySettings{
		Poll: time.Second, Lease: time.Minute, InitialBackoff: time.Minute, MaxBackoff: 2 * time.Minute,
		Timeout: time.Minute, ReviewAfter: 2 * time.Minute, MaxAttempts: 2, PerTenant: 2, Workers: 2,
	}, h.pool, h.iam, l, c)
	if err != nil {
		t.Fatal(err)
	}
	return w
}

func deliverySQL(t *testing.T, h *projectHarness, query string, args ...any) {
	t.Helper()
	if _, err := h.pool.Exec(t.Context(), query, args...); err != nil {
		t.Fatal(err)
	}
}
func deliveryCheck(t *testing.T, h *projectHarness, query string, args ...any) {
	t.Helper()
	var success bool
	if err := h.pool.QueryRow(t.Context(), query, args...).Scan(&success); err != nil || !success {
		t.Fatalf("assertion failed: %s: %v", query, err)
	}
}

func publishWithoutHub(t *testing.T, h *projectHarness, event outbox.Event) {
	t.Helper()
	ctx := t.Context()
	if err := outbox.AppendTx(ctx, dbgen.New(h.pool), event); err != nil {
		t.Fatal(err)
	}
	relay := outbox.NewDurableRelay(h.pool, nil, triggers.Registrar{})
	if _, err := relay.Once(ctx); err != nil {
		t.Fatal(err)
	}
	deliveryCheck(t, h, `SELECT e.delivery_protocol=2 AND o.status='published' FROM cap_outbox o JOIN cap_events e USING (tenant_id,event_id) WHERE o.tenant_id=$1 AND o.event_id=$2`, event.TenantID, event.EventID)
}

func testStart(ctx context.Context, h *projectHarness, in harness.TriggerInput) (*harness.Run, error) {
	e := in.Event
	return harness.NewStore(h.pool).StartLeasedTrigger(ctx, in.ExecutionID, harness.Run{
		TenantID: e.TenantID, AccountID: e.AccountID, DepartmentID: h.rootAccount.DepartmentID, IdentityBindingID: e.IdentityBindingID,
		Agent: "local-test", Model: "local-test", Question: in.Instruction, TraceID: e.EventID, CorrelationID: e.EventID, CausationID: e.EventID,
		Origin: string(contracts.OriginEvent), TriggerPolicy: in.PolicyID, EventID: e.EventID,
	}, *in.Lease)
}

func assignedEvent(h *projectHarness) outbox.Event {
	return outbox.NewEvent("tenant-a", "project.task.assigned", "project_task", "41", map[string]any{"taskId": 41}, outbox.Meta{AccountID: h.root.id})
}

func TestDurableDeliveryFencingAndLostResponse(t *testing.T) {
	h := newProjectHarness(t)
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	e := assignedEvent(h)
	publishWithoutHub(t, h, e)
	// A replacement process sees the work even with no subscriber in the publisher.
	deliveryCheck(t, h, `SELECT status='queued' AND lease_epoch=0 AND agent_mode='unclaimed' AND length(policy_digest)=64 FROM ai_trigger_executions WHERE event_id=$1`, e.EventID)
	first := make(chan harness.TriggerInput, 1)
	release := make(chan struct{})
	old := deliveryFixture(t, h, testLaunch(func(ctx context.Context, in harness.TriggerInput) (*harness.Run, error) {
		first <- in
		select {
		case <-release:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
		return testStart(ctx, h, in)
	}), nil)
	done := make(chan error, 1)
	go func() { _, err := old.Once(ctx); done <- err }()
	var attempt harness.TriggerInput
	select {
	case attempt = <-first:
	case err := <-done:
		t.Fatalf("no initial lease: %v", err)
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	if attempt.Lease.Epoch != 1 || attempt.Lease.Agent.Mode != "native" {
		t.Fatal("native agent not pinned on first claim")
	}
	var launches int
	var started *harness.Run
	replacement := deliveryFixture(t, h, testLaunch(func(ctx context.Context, in harness.TriggerInput) (*harness.Run, error) {
		launches++
		if in.Lease.Epoch != 2 || in.ExecutionID != attempt.ExecutionID {
			t.Fatal("new epoch must retain the claim")
		}
		var err error
		started, err = testStart(ctx, h, in)
		if err != nil {
			return nil, err
		}
		// A response can be lost after the run and its side effects have committed.
		return nil, context.DeadlineExceeded
	}), nil)
	if n, err := replacement.Once(ctx); err != nil || n != 0 {
		t.Fatalf("active lease duplicated: %d %v", n, err)
	}
	deliverySQL(t, h, `UPDATE ai_trigger_executions SET lease_until=now()-interval '1 second' WHERE event_id=$1`, e.EventID)
	if _, err := replacement.Once(ctx); contracts.Code(err) != "conflict" || started == nil {
		t.Fatalf("ambiguous completion did not fence pre-start failure: %v", err)
	}
	close(release)
	if err := <-done; contracts.Code(err) != "conflict" {
		t.Fatalf("old worker not fenced: %v", err)
	}
	if err := triggers.NewStore(h.pool).Finish(ctx, e.TenantID, attempt.ExecutionID, triggers.Failed, "timeout", 0); contracts.Code(err) != "conflict" {
		t.Fatalf("empty id settled bound task: %v", err)
	}
	deliverySQL(t, h, `UPDATE ai_trigger_executions SET started_at=now()-interval '10 minutes' WHERE event_id=$1`, e.EventID)
	if n, err := replacement.Once(ctx); n != 0 || err != nil {
		t.Fatalf("unconfirmed run: %d %v", n, err)
	}
	deliveryCheck(t, h, `SELECT status='running' AND review_reason='run_unconfirmed' AND run_id=$2 AND (SELECT count(*) FROM ai_runs WHERE event_id=$1)=1 FROM ai_trigger_executions WHERE event_id=$1`, e.EventID, started.ID)
	if err := harness.NewStore(h.pool).Finish(ctx, e.TenantID, started.ID, harness.Result{Status: harness.StatusAwaitingApproval}); err != nil {
		t.Fatal(err)
	}
	if n, err := replacement.Once(ctx); n != 0 || err != nil || launches != 1 {
		t.Fatalf("terminal run was relaunched: %d %v", n, err)
	}
	deliveryCheck(t, h, `SELECT status='completed' AND review_reason='' AND disposition_revision=2 AND run_id=$2 FROM ai_trigger_executions WHERE event_id=$1`, e.EventID, started.ID)
	rows, err := eventhub.NewStore(h.pool).List(ctx, e.TenantID, e.Meta.AccountID, "", false, 100)
	if err != nil {
		t.Fatal(err)
	}
	for _, row := range rows {
		if row.EventID == e.EventID && row.AIStatus == "awaiting_approval" {
			return
		}
	}
	t.Fatal("missing awaiting approval evidence")
}

// E3. A committed agent action can be awaiting its own human decision
// even after the triggering worker is gone. Replay observes the same card.
func TestDurableApprovalAndBusinessReceipt(t *testing.T) {
	h := newProjectHarness(t)
	ctx := t.Context()
	e := assignedEvent(h)
	publishWithoutHub(t, h, e)
	// Archive is a direct action for both human and Agent callers (covered
	// by TestCapabilityChannelParity). Use an actual four-eyes business
	// action here so approval is required independently of the entry point.
	reviewer := h.account(t, "event-reviewer", "capability:approve")
	var id string
	if err := h.pool.QueryRow(ctx, "SELECT gen_random_uuid()::text").Scan(&id); err != nil {
		t.Fatal(err)
	}
	input := contracts.Input{
		"requestId": id, "reason": "Review event delivery and business receipts",
		"filter": map[string]any{"beforeId": 1000, "afterId": 0, "limit": 10, "workspace": true},
	}
	var run *harness.Run
	var pending *contracts.Result
	var launched int
	worker := deliveryFixture(t, h, testLaunch(func(ctx context.Context, in harness.TriggerInput) (*harness.Run, error) {
		launched++
		var err error
		run, err = testStart(ctx, h, in)
		if err != nil {
			return nil, err
		}
		bound := gateway.WithTaskReference(ctx, gateway.TaskReference{RunID: run.ID, TenantID: e.TenantID, AccountID: h.root.id})
		pending, err = h.gw.Invoke(bound, gateway.Request{Name: "identity.audit.requestExport", Version: "1.0.0", Origin: contracts.OriginAgent,
			CausationID: fmt.Sprintf("run:%d", run.ID), CorrelationID: run.CorrelationID, TriggerDepth: 1,
			Input: input, IdempotencyKey: id})
		if err != nil {
			return run, err
		}
		if pending.Status != contracts.StatusAwaitingApproval || pending.ApprovalID == 0 {
			t.Fatal("approval not booked", pending)
		}
		if err = harness.NewStore(h.pool).Finish(ctx, e.TenantID, run.ID, harness.Result{Status: harness.StatusAwaitingApproval}); err != nil {
			t.Fatal(err)
		}
		// Simulate loss of the response after both the approval and the run committed.
		return nil, context.DeadlineExceeded
	}), nil)
	if _, err := worker.Once(ctx); contracts.Code(err) != "conflict" || pending == nil {
		t.Fatalf("uncertain execution was not fenced: %v", err)
	}
	replacement := deliveryFixture(t, h, nil, nil)
	check := func(approval, status string, events int) {
		t.Helper()
		if n, err := replacement.Once(ctx); err != nil || n != 0 || launched != 1 {
			t.Fatal("unexpected relaunch", n, err)
		}
		list, err := h.gw.Events(h.root.ctx, 100)
		if err != nil {
			t.Fatal(err)
		}
		for _, event := range list {
			if event.EventID != e.EventID {
				continue
			}
			if len(event.Executions) != 1 {
				t.Fatal(event.Executions)
			}
			x := event.Executions[0]
			if x.RunID != run.ID || x.RunStatus != "awaiting_approval" || x.Status != "completed" || len(x.Invocations) != 1 {
				t.Fatal(x)
			}
			i := x.Invocations[0]
			if i.ApprovalID != pending.ApprovalID || i.ApprovalExpiresAt == nil || i.InvocationID != pending.InvocationID || i.ApprovalStatus != approval || i.Status != status || len(i.Receipts) != events || events == 1 && i.Receipts[0] != "identity.audit.export.authorized" {
				t.Fatalf("incorrect evidence %+v", i)
			}
			return
		}
		t.Fatal("event not visible to owner")
	}
	check("pending", "awaiting_approval", 0)
	noPermit := func() {
		t.Helper()
		deliveryCheck(t, h, `SELECT NOT EXISTS(SELECT 1 FROM iam_audit_export_permits WHERE tenant_id='tenant-a' AND request_id=$1)
			AND NOT EXISTS(SELECT 1 FROM cap_outbox WHERE tenant_id='tenant-a' AND invocation_id=$2)`, id, pending.InvocationID)
	}
	noPermit()
	if _, err := h.gw.Decide(h.root.ctx, pending.ApprovalID, true, "self"); contracts.Code(err) != "forbidden" {
		t.Fatal("requester approved their own export", err)
	}
	foreign := h.account(t, "event-other", "projects:read")
	if _, err := h.gw.Decide(foreign.ctx, pending.ApprovalID, true, ""); contracts.Code(err) != "forbidden" {
		t.Fatal("another actor decided a card", err)
	}
	other, err := h.gw.Events(foreign.ctx, 100)
	if err != nil {
		t.Fatal(err)
	}
	for _, row := range other {
		if row.EventID == e.EventID {
			t.Fatal("approval exposed to unrelated account")
		}
	}
	check("pending", "awaiting_approval", 0)
	noPermit()
	decision, err := h.gw.Decide(reviewer.ctx, pending.ApprovalID, true, "Reviewed export")
	if err != nil || decision.InvocationID != pending.InvocationID || decision.Status != contracts.StatusSucceeded {
		t.Fatal(err, decision)
	}
	check("executed", "succeeded", 1)
	deliveryCheck(t, h, `SELECT (SELECT count(*) FROM ai_runs WHERE event_id=$2)=1 AND
		(SELECT count(*) FROM cap_approvals WHERE invocation_id=$3)=1 AND
		(SELECT count(*) FROM iam_audit_export_permits WHERE tenant_id='tenant-a' AND request_id=$1 AND account_id=$4)=1 AND
		(SELECT count(*) FROM cap_outbox WHERE tenant_id='tenant-a' AND invocation_id=$3 AND account_id=$4
			AND event_type='identity.audit.export.authorized' AND aggregate_id=$1::text)=1`, id, e.EventID, pending.InvocationID, h.root.id)
}

func TestDurableRegistrationAndFrozenPolicies(t *testing.T) {
	h := newProjectHarness(t)
	ctx := t.Context()
	if _, err := outbox.NewRelay(h.pool, nil).Once(ctx); err != nil {
		t.Fatal(err)
	}
	q := dbgen.New(h.pool)
	lost := assignedEvent(h)
	stop := errors.New("rollback")
	if err := pgx.BeginFunc(ctx, h.pool, func(tx pgx.Tx) error {
		if err := outbox.AppendTx(ctx, dbgen.New(tx), lost); err != nil {
			return err
		}
		return stop
	}); !errors.Is(err, stop) {
		t.Fatal(err)
	}
	deliveryCheck(t, h, `SELECT NOT EXISTS(SELECT 1 FROM cap_outbox WHERE event_id=$1)`, lost.EventID)
	deliverySQL(t, h, `INSERT INTO ai_trigger_policies(tenant_id,policy_id,version,event_type,agent,instruction) VALUES
 ('tenant-a','project-task-brief',2,'project.task.assigned','agent','tenant policy'),
 ('*','second-policy',1,'project.task.assigned','agent','global'),
 ('tenant-a','second-policy',2,'project.task.assigned','agent','tenant second');
 ALTER TABLE ai_trigger_executions ADD CONSTRAINT inject_failure CHECK (event_id<>'reject-registration' OR policy_id<>'second-policy')`)
	reject, ok := assignedEvent(h), assignedEvent(h)
	reject.EventID = "reject-registration"
	for _, e := range []outbox.Event{reject, ok} {
		if err := outbox.AppendTx(ctx, q, e); err != nil {
			t.Fatal(err)
		}
	}
	relay := outbox.NewDurableRelay(h.pool, nil, triggers.Registrar{})
	if n, err := relay.Once(ctx); n != 1 || err == nil {
		t.Fatalf("not isolated: n=%d err=%v", n, err)
	}
	deliveryCheck(t, h, `SELECT o.status='pending' AND o.attempts=1 AND NOT EXISTS(SELECT 1 FROM cap_events WHERE event_id=o.event_id) AND NOT EXISTS(SELECT 1 FROM ai_trigger_executions WHERE event_id=o.event_id) FROM cap_outbox o WHERE event_id=$1`, reject.EventID)
	deliveryCheck(t, h, `SELECT count(*)=2 AND bool_and(policy_version=2 AND policy_tenant='tenant-a') FROM ai_trigger_executions WHERE event_id=$1`, ok.EventID)
	deliverySQL(t, h, `UPDATE ai_trigger_policies SET enabled=false WHERE policy_id='second-policy' AND tenant_id='tenant-a';
 INSERT INTO ai_trigger_policies(tenant_id,policy_id,version,event_type,agent,instruction) VALUES ('tenant-a','project-task-brief',3,'project.task.assigned','agent','new version');
 ALTER TABLE ai_trigger_executions DROP CONSTRAINT inject_failure;
 UPDATE cap_outbox SET available_at=now() WHERE event_id='reject-registration'`)
	if n, err := relay.Once(ctx); n != 1 || err != nil {
		t.Fatalf("retry: %d %v", n, err)
	}
	deliveryCheck(t, h, `SELECT count(*)=2 AND bool_and((policy_id='second-policy' AND policy_tenant='*') OR (policy_id='project-task-brief' AND policy_version=3)) FROM ai_trigger_executions WHERE event_id=$1`, reject.EventID)
	// Mutating the contents without bumping a version must not change queued work.
	deliverySQL(t, h, `UPDATE ai_trigger_policies SET instruction='mutated' WHERE policy_id='project-task-brief' AND version=3`)
	var calls int
	w := deliveryFixture(t, h, testLaunch(func(ctx context.Context, in harness.TriggerInput) (*harness.Run, error) {
		calls++
		if in.Instruction != "tenant policy" && in.Instruction != "global" {
			t.Errorf("policy changed: %s", in.Instruction)
		}
		run, err := testStart(ctx, h, in)
		if err != nil {
			return nil, err
		}
		return run, harness.NewStore(h.pool).Finish(ctx, "tenant-a", run.ID, harness.Result{Status: harness.StatusCompleted})
	}), nil)
	for i := 0; i < 4; i++ {
		if n, err := w.Once(ctx); err != nil || n != 1 {
			t.Fatalf("drain %d: %d %v", i, n, err)
		}
	}
	if calls != 2 {
		t.Fatalf("expected two permitted runs, got %d", calls)
	}
	deliveryCheck(t, h, `SELECT count(*) FILTER (WHERE status='completed')=2 AND count(*) FILTER (WHERE review_reason='policy_disabled')=1 AND count(*) FILTER (WHERE review_reason='policy_changed')=1 FROM ai_trigger_executions WHERE delivery_protocol=2`)
	// No policy when published means no future match, even on hub redelivery.
	empty := outbox.NewEvent("tenant-a", "none.created", "example", "1", map[string]any{}, outbox.Meta{AccountID: h.root.id})
	publishWithoutHub(t, h, empty)
	deliverySQL(t, h, `INSERT INTO ai_trigger_policies(policy_id,event_type,agent) VALUES ('late','none.created','agent')`)
	triggers.NewEngine(triggers.NewStore(h.pool), nil, nil, h.iam).Handle(ctx, eventhub.Event{DeliveryProtocol: eventhub.DurableProtocol, TenantID: "tenant-a", EventID: empty.EventID, AccountID: h.root.id, Type: empty.Type})
	deliveryCheck(t, h, `SELECT NOT EXISTS(SELECT 1 FROM ai_trigger_executions WHERE event_id=$1)`, empty.EventID)
	for i := 0; i < 2; i++ {
		e := assignedEvent(h)
		if i == 0 {
			e.Meta.Depth = 10
		} else {
			e.Meta.AccountID = 0
		}
		publishWithoutHub(t, h, e)
		deliveryCheck(t, h, `SELECT count(*)=$2 AND count(*) FILTER (WHERE status<>'skipped' OR error_code<>'depth_exceeded')=0 FROM ai_trigger_executions WHERE event_id=$1`, e.EventID, 2-2*i)
	}
}

func TestDurableTenantAdmissionAndCleanupFencing(t *testing.T) {
	h := newProjectHarness(t)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	event := func(id string) outbox.Event {
		return outbox.NewEvent("tenant-a", knowledge.DocumentUpdated, "knowledge_document", id, map[string]any{"previousVersion": "old"}, outbox.Meta{})
	}
	first, second, waiting := event("1"), event("2"), event("3")
	// Hold two real handlers outside their transactions. Polling must allow a
	// different tenant, even with the same event ID, but no third local job.
	release := make(chan struct{})
	hold := func(e outbox.Event, result error) <-chan error {
		t.Helper()
		publishWithoutHub(t, h, e)
		entered := make(chan string, 1)
		done := make(chan error, 1)
		q := deliveryFixture(t, h, nil, testCleanup(func(ctx context.Context, got eventhub.Event) error {
			entered <- got.EventID
			select {
			case <-release:
				return result
			case <-ctx.Done():
				return ctx.Err()
			}
		}))
		go func() {
			_, err := q.Once(ctx)
			done <- err
		}()
		select {
		case got := <-entered:
			if got != e.EventID {
				t.Fatal("unexpected initial claim")
			}
		case err := <-done:
			t.Fatal("missing initial claim", err)
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		}
		return done
	}
	stale := hold(first, contracts.Problem("invalid"))
	live := hold(second, nil)
	publishWithoutHub(t, h, waiting)
	other := first
	other.TenantID = "tenant-b"
	publishWithoutHub(t, h, other)
	poll := func(want outbox.Event) {
		t.Helper()
		var got eventhub.Event
		q := deliveryFixture(t, h, nil, testCleanup(func(_ context.Context, e eventhub.Event) error {
			got = e
			return nil
		}))
		n, err := q.Once(ctx)
		if n != 1 || err != nil || got.TenantID != want.TenantID || got.EventID != want.EventID {
			t.Fatalf("unexpected tenant admission n=%d tenant=%s err=%v", n, got.TenantID, err)
		}
	}
	poll(other)
	deliveryCheck(t, h, `SELECT status='pending' AND attempts=0 FROM cap_event_deliveries WHERE tenant_id='tenant-a' AND event_id=$1`, waiting.EventID)
	deliverySQL(t, h, `UPDATE cap_event_deliveries SET lease_until=now()-interval '1 second',available_at=now()-interval '1 hour' WHERE tenant_id='tenant-a' AND event_id=$1`, first.EventID)
	poll(first)
	close(release)
	if err := <-stale; contracts.Code(err) != "conflict" {
		t.Fatal("expired generation changed a completed cleanup", err)
	}
	if err := <-live; err != nil {
		t.Fatal(err)
	}
	poll(waiting)
	deliveryCheck(t, h, `SELECT count(*)=4 AND bool_and(status='completed' AND last_error_code='' AND
		lease_epoch=attempts AND attempts=CASE WHEN tenant_id='tenant-a' AND event_id=$1 THEN 2 ELSE 1 END) FROM cap_event_deliveries`, first.EventID)
}

func TestDurableCleanupRetryAndInventory(t *testing.T) {
	h := newProjectHarness(t)
	ctx := t.Context()
	q := dbgen.New(h.pool)
	var invoked atomic.Int32
	w := deliveryFixture(t, h, nil, testCleanup(func(ctx context.Context, e eventhub.Event) error {
		if e.Payload["previousVersion"] != "v1" || e.TenantID != "tenant-a" {
			return contracts.Problem("invalid")
		}
		switch e.AggregateID {
		case "7":
			if invoked.Add(1) == 1 {
				return errors.New("sensitive upstream detail")
			}
			return nil
		case "8":
			return contracts.Problem("unavailable")
		default:
			return fmt.Errorf("unexpected event")
		}
	}))
	for _, id := range []string{"7", "8", "9"} {
		previous := "v1"
		if id == "9" {
			previous = "invalid"
		}
		publishWithoutHub(t, h, outbox.NewEvent("tenant-a", knowledge.DocumentUpdated, "knowledge_document", id, map[string]any{"previousVersion": previous}, outbox.Meta{}))
	}
	for i := 0; i < 3; i++ {
		if n, err := w.Once(ctx); n != 1 || err != nil {
			t.Fatalf("first attempt %d %v", n, err)
		}
	}
	if n, err := w.Once(ctx); n != 0 || err != nil {
		t.Fatalf("backoff ignored %d %v", n, err)
	}
	deliveryCheck(t, h, `SELECT count(*)=3 AND count(*) FILTER (WHERE status='retry' AND available_at>now())=2 AND count(*) FILTER (WHERE status='quarantined')=1 AND bool_and(last_error_code NOT LIKE '%sensitive%') FROM cap_event_deliveries`)
	deliverySQL(t, h, `UPDATE cap_event_deliveries SET available_at=now() WHERE status='retry'`)
	for i := 0; i < 2; i++ {
		if n, err := w.Once(ctx); n != 1 || err != nil {
			t.Fatalf("second attempt %d %v", n, err)
		}
	}
	stats, err := q.CapDeliveryStats(ctx, "tenant-a")
	if err != nil || len(stats) != 1 || stats[0].ReviewCount != 2 || stats[0].WaitingCount != 0 || stats[0].Retries != 2 || invoked.Load() != 2 {
		t.Fatalf("delivery stats: %+v %v", stats, err)
	}
	if stats, err := q.CapDeliveryStats(ctx, "tenant-b"); err != nil || len(stats) != 0 {
		t.Fatal("tenant leak")
	}
	if _, err := q.CapLegacyInventory(ctx, "tenant-a"); err != nil {
		t.Fatal(err)
	}
}

// The two queues must be able to advance past a malformed stored event without
// sending its contents to a handler or attempting it again at the next poll.
func TestDurableMalformedDeliveryDoesNotStarveTenant(t *testing.T) {
	h := newProjectHarness(t)
	ctx := t.Context()
	old := assignedEvent(h)
	bad := outbox.NewEvent("tenant-a", knowledge.DocumentUpdated, "knowledge_document", "1", map[string]any{"previousVersion": "v1"}, outbox.Meta{})
	for _, event := range []outbox.Event{old, bad} {
		publishWithoutHub(t, h, event)
		deliverySQL(t, h, `UPDATE cap_events SET payload='["poison"]'::jsonb WHERE tenant_id='tenant-a' AND event_id=$1`, event.EventID)
	}
	good := outbox.NewEvent("tenant-a", knowledge.DocumentUpdated, "knowledge_document", "2", map[string]any{"previousVersion": "v1"}, outbox.Meta{})
	publishWithoutHub(t, h, good)
	recent := assignedEvent(h)
	publishWithoutHub(t, h, recent)
	calls := 0
	w := deliveryFixture(t, h, testLaunch(func(_ context.Context, in harness.TriggerInput) (*harness.Run, error) {
		if in.Event.EventID != recent.EventID {
			t.Fatal("malformed event reached launcher")
		}
		return nil, contracts.Problem("forbidden")
	}), testCleanup(func(_ context.Context, e eventhub.Event) error {
		if e.EventID != good.EventID {
			t.Fatal("malformed event reached cleanup")
		}
		calls++
		if calls == 1 {
			return context.Canceled
		}
		return nil
	}))
	for i := 0; i < 2; i++ {
		if n, err := w.Once(ctx); err != nil || n != 2 {
			t.Fatalf("poll %d processed=%d err=%v", i, n, err)
		}
	}
	deliveryCheck(t, h, `SELECT status='quarantined' AND attempts=1 AND last_error_code='invalid' FROM cap_event_deliveries WHERE event_id=$1`, bad.EventID)
	deliveryCheck(t, h, `SELECT status='failed' AND review_reason='invalid' AND attempts=1 AND run_id IS NULL FROM ai_trigger_executions WHERE event_id=$1`, old.EventID)
	deliveryCheck(t, h, `SELECT status='skipped' AND error_code='forbidden' AND run_id IS NULL FROM ai_trigger_executions WHERE event_id=$1`, recent.EventID)
	deliveryCheck(t, h, `SELECT status='retry' AND last_error_code='cancelled' AND attempts=1 FROM cap_event_deliveries WHERE event_id=$1`, good.EventID)
	deliverySQL(t, h, `UPDATE cap_event_deliveries SET available_at=now() WHERE event_id=$1`, good.EventID)
	if n, err := w.Once(ctx); n != 1 || err != nil || calls != 2 {
		t.Fatalf("retry processed=%d calls=%d err=%v", n, calls, err)
	}
	deliveryCheck(t, h, `SELECT status='completed' AND attempts=2 FROM cap_event_deliveries WHERE event_id=$1`, good.EventID)
}
