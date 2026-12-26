//go:build integration

package tests

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
	"horizon/applications/projects"
	"horizon/deployment"
	"horizon/deployment/database"
	"horizon/foundation/ai/harness"
	"horizon/foundation/ai/triggers"
	gencapability "horizon/foundation/gen/capability"
	"horizon/foundation/kernel/audit"
	"horizon/foundation/kernel/capability/contracts"
	"horizon/foundation/kernel/capability/gateway"
	"horizon/foundation/kernel/capability/registry"
	"horizon/foundation/kernel/eventhub"
	"horizon/foundation/kernel/outbox"
	"horizon/foundation/runtime/app"
	"horizon/foundation/system/governance"
	"horizon/foundation/system/identity"
)

func TestProjectAssignmentSchemaUpgrade(t *testing.T) {
	ctx := t.Context()
	dsn := isolatedIAMDatabase(t)
	if _, err := database.Initialize(ctx, dsn, database.Options{SkipAdministrator: true}); err != nil {
		t.Fatal(err)
	}
	config, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		t.Fatal(err)
	}
	// The negative fixture must never be able to resolve another installation.
	schema, _, _ := strings.Cut(config.ConnConfig.RuntimeParams["search_path"], ",")
	shadowConfig, err := pgxpool.ParseConfig(isolatedIAMDatabase(t))
	if err != nil {
		t.Fatal(err)
	}
	shadow, _, _ := strings.Cut(shadowConfig.ConnConfig.RuntimeParams["search_path"], ",")
	shadowConfig.ConnConfig.RuntimeParams["search_path"] = shadow
	other, err := pgxpool.NewWithConfig(ctx, shadowConfig)
	if err != nil {
		t.Fatal(err)
	}
	defer other.Close()
	neighbor := &projectHarness{pool: other}
	deliverySQL(t, neighbor, "CREATE TABLE project_task_briefs (id bigint)")
	config.ConnConfig.RuntimeParams["search_path"] = schema + "," + shadow
	pool, err := pgxpool.NewWithConfig(ctx, config)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	p := projects.Plugin{Module: projects.New(pool)}
	h := &projectHarness{pool: pool}
	deliverySQL(t, h, `ALTER TABLE project_task_briefs RENAME TO previous_briefs`)
	if err = p.Start(ctx); err == nil {
		t.Fatal("partial schema accepted")
	}
	deliveryCheck(t, h, `SELECT NOT EXISTS(SELECT 1 FROM pg_attribute WHERE attrelid='project_tasks'::regclass AND attname='assignment_revision')`)
	deliveryCheck(t, neighbor, `SELECT NOT EXISTS (SELECT 1 FROM pg_attribute WHERE attrelid='project_task_briefs'::regclass AND attname='assignment_revision')`)
	deliverySQL(t, h, `ALTER TABLE previous_briefs RENAME TO project_task_briefs`)
	if err = p.Start(ctx); err != nil {
		t.Fatal(err)
	}
	if err = p.Start(ctx); err != nil {
		t.Fatal(err)
	}
	if initialized, err := database.Initialize(ctx, dsn, database.Options{SkipAdministrator: true}); err != nil || initialized {
		t.Fatalf("reinitialize: %v %v", initialized, err)
	}
	deliveryCheck(t, h, `SELECT count(*)=2 FROM pg_attribute WHERE attrelid IN ('project_tasks'::regclass,'project_task_briefs'::regclass) AND attname='assignment_revision' AND attnotnull`)
}

func TestProjectLateAssignmentBrief(t *testing.T) {
	h := newProjectHarness(t)
	ctx := t.Context()
	owner := h.root
	member := h.account(t, "brief-rotation", projects.ReadPermission, projects.WritePermission)
	project := rowID(t, h.ok(t, owner, "project.create", map[string]any{"name": "Rotations", "code": "BRIEF-ROT"}))
	h.ok(t, owner, "project.member.add", map[string]any{"projectId": project, "accountId": member.id})
	task := rowID(t, h.ok(t, owner, "project.task.create", map[string]any{"title": "Rotation", "projectId": project}))
	runs := harness.NewStore(h.pool)
	var first, last *harness.Run
	worker := deliveryFixture(t, h, testLaunch(func(ctx context.Context, in harness.TriggerInput) (*harness.Run, error) {
		run, err := testStart(ctx, h, in)
		if err != nil {
			return nil, err
		}
		switch in.Event.Payload["assignmentRevision"] {
		case float64(1):
			first = run
		case float64(2):
			err = runs.Finish(ctx, "tenant-a", run.ID, harness.Result{Status: harness.StatusCompleted})
		case float64(3):
			last = run
		default:
			t.Fatal("assignment event missing source revision")
		}
		return run, err
	}), nil)
	relay := outbox.NewDurableRelay(h.pool, nil, triggers.Registrar{})
	for i, id := range []int64{member.id, owner.id, member.id} {
		if i == 1 {
			h.ok(t, owner, "project.task.assign.batch", map[string]any{"ids": []any{task, task}, "assigneeId": id, "operationId": "round-two"})
		} else {
			h.ok(t, owner, "project.task.assign", map[string]any{"id": task, "assigneeId": id})
		}
		if _, err := relay.Once(ctx); err != nil {
			t.Fatal(err)
		}
		if n, err := worker.Once(ctx); err != nil || n != 1 {
			t.Fatalf("start assignment %d: n=%d %v", i, n, err)
		}
	}
	if first == nil || last == nil {
		t.Fatal("missing held runs")
	}
	record := func(run *harness.Run, key, summary string) *contracts.Result {
		t.Helper()
		source := gateway.WithTaskReference(owner.ctx, gateway.TaskReference{RunID: run.ID, TenantID: "tenant-a", AccountID: owner.id})
		result, err := h.gw.Invoke(source, gateway.Request{Name: "project.task.brief.record", Version: "1.0.0", Origin: contracts.OriginAgent, IdempotencyKey: key,
			CausationID: fmt.Sprintf("run:%d", run.ID), CorrelationID: run.CorrelationID, TriggerDepth: 1,
			Input: contracts.Input{"taskId": task, "runId": first.ID, "summary": summary}})
		if err != nil {
			t.Fatal(err)
		}
		return result
	}
	written := record(last, "third-brief", "Current handover")
	if written.Status != contracts.StatusSucceeded || len(written.EventIDs) != 1 {
		t.Fatalf("write: %+v", written)
	}
	if replay := record(last, "third-brief", "Current handover"); !replay.Replayed || replay.InvocationID != written.InvocationID {
		t.Fatal("committed receipt was repeated")
	}
	stale := record(first, "first-brief", "Obsolete handover")
	if stale.Status != contracts.StatusFailed || stale.ErrorCode != "conflict" || stale.Issue == nil || stale.Issue.Reason != "assignmentSuperseded" || len(stale.EventIDs) != 0 {
		t.Fatalf("stale handover: %+v", stale)
	}
	for _, run := range []*harness.Run{first, last} {
		if err := runs.Finish(ctx, "tenant-a", run.ID, harness.Result{Status: harness.StatusCompleted, Answer: "Success"}); err != nil {
			t.Fatal(err)
		}
	}
	if err := worker.Reconcile(ctx); err != nil {
		t.Fatal(err)
	}
	deliveryCheck(t, h, `SELECT b.assignment_revision=3 AND t.assignment_revision=3 AND b.run_id=$2 AND b.summary='Current handover' AND
 (SELECT count(*) FROM cap_outbox WHERE event_type='project.task.brief.recorded')=1
 FROM project_tasks t JOIN project_task_briefs b ON t.tenant_id=b.tenant_id AND t.id=b.task_id WHERE t.id=$1`, task, last.ID)
	events, err := h.gw.Events(owner.ctx, 100)
	if err != nil {
		t.Fatal(err)
	}
	statuses := map[int64]eventhub.Invocation{}
	for _, event := range events {
		for _, x := range event.Executions {
			if len(x.Invocations) == 1 {
				statuses[x.RunID] = x.Invocations[0]
			}
		}
	}
	receipt := statuses[last.ID]
	if len(statuses) != 2 || receipt.Status != "succeeded" || len(receipt.Receipts) != 1 || receipt.Receipts[0] != projects.TaskBriefRecordEvent ||
		statuses[first.ID].IssueReason != "assignmentSuperseded" || len(statuses[first.ID].Receipts) != 0 {
		t.Fatalf("write evidence: %+v", statuses)
	}
	// Changing assignee in the edit action also invalidates a previous source.
	for _, id := range []int64{member.id, owner.id, owner.id} {
		h.ok(t, owner, "project.task.update", map[string]any{"id": task, "title": "Edited", "assigneeId": id})
	}
	deliveryCheck(t, h, `SELECT t.assignment_revision=4 AND b.assignment_revision=3 AND b.summary='Current handover' FROM project_tasks t JOIN project_task_briefs b ON t.id=b.task_id AND t.tenant_id=b.tenant_id WHERE t.id=$1`, task)
	// Clearing via the edit action advances the assignment exactly once.
	for range 2 {
		h.ok(t, owner, "project.task.update", map[string]any{"id": task, "title": "Cleared"})
	}
	deliveryCheck(t, h, `SELECT t.assignee_id IS NULL AND t.assignment_revision=5 AND b.assignment_revision=3
		AND b.summary='Current handover' FROM project_tasks t JOIN project_task_briefs b
		ON t.id=b.task_id AND t.tenant_id=b.tenant_id WHERE t.id=$1`, task)
	deliveryCheck(t, h, `SELECT count(*)=3 FROM cap_outbox WHERE event_type='project.task.assigned' AND aggregate_id=$1`, fmt.Sprint(task))
	created := rowID(t, h.ok(t, owner, "project.task.create", map[string]any{"projectId": project, "title": "Assigned on create", "assigneeId": member.id}))
	deliveryCheck(t, h, `SELECT assignment_revision=1 FROM project_tasks WHERE id=$1`, created)
}

// A read-only managed Agent can claim success in its answer. Only a committed
// invocation and its business receipt count. This fixture never leaves loopback.
func TestDurableManagedAgentCannotInventBrief(t *testing.T) {
	handler, pool, root := iamFixture(t)
	client := loginTenantIAM(t, handler, "root-admin", "tenant-a")
	var calls atomic.Int32
	model := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		body, err := io.ReadAll(io.LimitReader(r.Body, 1<<20))
		if err != nil || strings.Contains(string(body), "project_task_brief_record\"") || !strings.Contains(string(body), "read only proof") {
			t.Error("unexpected tool catalog or unpinned prompt")
		}
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, `{"id":"fixture","object":"chat.completion","choices":[{"index":0,"finish_reason":"stop","message":{"role":"assistant","content":"简报已完成"}}]}`)
	}))
	defer model.Close()
	saveAIConfig(t, client, 0, map[string]any{
		"agent.enabled": true, "aiModels.default": "custom-managed", "aiModels.custom-managed.type": "text", "aiModels.custom-managed.displayName": "Event fixture",
		"aiModels.custom-managed.baseUrl": model.URL, "aiModels.custom-managed.providerId": "fixture", "aiModels.custom-managed.model": "fixture", "aiModels.custom-managed.token": "fixture-only-key"})
	call := func(name string, input map[string]any) map[string]any {
		reply := client.invoke(t, name, input, true)
		checkSucceeded(t, reply)
		return decodeData[map[string]any](t, reply)
	}
	call("ai.config.agent.publish", map[string]any{"baseRevision": 1, "name": "Event reader", "instruction": "read only proof", "modelProfile": "", "maxIterations": 3, "tools": []string{"project.task.list@1.0.0"}, "allTools": false})
	agent := call("ai.config.read", map[string]any{})["agents"].([]any)[0].(map[string]any)["id"].(string)
	call("ai.config.agent.bind", map[string]any{"baseRevision": 2, "slot": "event:project-task-brief", "ref": agent + "@1"})
	h := projectHarnessForPool(t, pool, root)
	ctx := t.Context()
	project := rowID(t, h.ok(t, h.root, "project.create", map[string]any{"name": "Evidence", "code": "HANDOVER"}))
	task := rowID(t, h.ok(t, h.root, "project.task.create", map[string]any{"title": "A", "projectId": project}))
	event := h.ok(t, h.root, "project.task.assign", map[string]any{"id": task, "assigneeId": root.ID}).EventIDs[0]
	if _, err := outbox.NewDurableRelay(pool, nil, triggers.Registrar{}).Once(ctx); err != nil {
		t.Fatal(err)
	}
	core := governance.New(pool, h.iam, governance.Options{EncryptionKey: []byte("01234567890123456789012345678901"), PublicWorkspace: "tenant-a"})
	catalog := registry.New((app.CapabilityModules{Core: core, Registration: deployment.Register(core), Orchestration: h.engine}).Entries())
	if err := catalog.Err(); err != nil {
		t.Fatal(err)
	}
	service := harness.New(core, catalog, h.gw, harness.NewStore(pool), audit.NewStore(pool), nil)
	if n, err := deliveryFixture(t, h, service, nil).Once(ctx); err != nil || n != 1 {
		t.Fatalf("managed delivery: %d %v", n, err)
	}
	deliveryCheck(t, h, `SELECT x.status='completed' AND agent_mode='managed' AND agent_ref=$2 AND length(agent_digest)=64 AND r.answer='简报已完成' AND NOT EXISTS(SELECT 1 FROM project_task_briefs WHERE task_id=$3)
 FROM ai_trigger_executions x JOIN ai_runs r ON x.run_id=r.id AND x.tenant_id=r.tenant_id WHERE x.event_id=$1`, event, agent+"@1", task)
	if calls.Load() != 1 {
		t.Fatal("unapproved second run")
	}
	reply := client.request(t, "GET", "/api/capabilities/events?limit=100", nil, false)
	checkStatus(t, reply, http.StatusOK)
	events := decodeBody[[]gencapability.CapabilityEvent](t, reply)
	serialized, err := json.Marshal(events)
	if err != nil || strings.Contains(string(serialized), "简报已完成") || strings.Contains(string(serialized), "fixture-only-key") {
		t.Fatal("answer or configuration exposed")
	}
	for _, row := range events {
		if row.EventID == event && row.DeliveryProtocol == 2 && len(row.Executions) == 1 && row.Executions[0].RunStatus == "completed" && len(row.Executions[0].Invocations) == 0 {
			return
		}
	}
	t.Fatal("missing post-run evidence")
}

func TestDurableAgentDriftAndRevocation(t *testing.T) {
	h := newProjectHarness(t)
	ctx := t.Context()
	e := assignedEvent(h)
	publishWithoutHub(t, h, e)
	var launches int
	w := deliveryFixture(t, h, testLaunch(func(context.Context, harness.TriggerInput) (*harness.Run, error) {
		launches++
		return nil, contracts.Problem("unavailable")
	}), nil)
	if _, err := w.Once(ctx); err != nil {
		t.Fatal(err)
	}
	deliveryCheck(t, h, `SELECT status='queued' AND agent_mode='native' AND available_at>now() AND disposition_revision=1 FROM ai_trigger_executions WHERE event_id=$1`, e.EventID)
	deliverySQL(t, h, `INSERT INTO ai_configuration(tenant_id,revision,values_json) VALUES ('tenant-a',1,'{"agent.catalog":{"bindings":{"event:project-task-brief":"reader@1"},"agents":[{"id":"reader","version":1}]}}');
 UPDATE ai_trigger_executions SET available_at=now() WHERE status='queued'`)
	if _, err := w.Once(ctx); err != nil {
		t.Fatal(err)
	}
	deliveryCheck(t, h, `SELECT status='failed' AND review_reason='agent_changed' AND agent_mode='native' AND run_id IS NULL FROM ai_trigger_executions WHERE event_id=$1`, e.EventID)
	changed := assignedEvent(h)
	publishWithoutHub(t, h, changed)
	if _, err := w.Once(ctx); err != nil {
		t.Fatal(err)
	}
	deliverySQL(t, h, `UPDATE ai_configuration SET values_json=jsonb_set(values_json,'{agent.catalog,agents,0,instruction}','"different"') WHERE tenant_id='tenant-a';
 UPDATE ai_trigger_executions SET available_at=now() WHERE status='queued'`)
	if _, err := w.Once(ctx); err != nil {
		t.Fatal(err)
	}
	deliveryCheck(t, h, `SELECT status='failed' AND review_reason='agent_changed' AND agent_mode='managed' AND run_id IS NULL FROM ai_trigger_executions WHERE event_id=$1`, changed.EventID)
	revoked := assignedEvent(h)
	if err := h.pool.QueryRow(ctx, `INSERT INTO iam_identity_bindings(tenant_id,principal_id,identity_type,identity_version,revocation_event,entity_id,status,revoked_at)
	 SELECT tenant_id,principal_id,'fixture','1.0.0','fixture.revoked',1,'revoked',now() FROM iam_active_account_subjects WHERE tenant_id='tenant-a' AND account_id=$1 RETURNING id::text`, h.root.id).Scan(&revoked.Meta.IdentityBindingID); err != nil {
		t.Fatal(err)
	}
	publishWithoutHub(t, h, revoked)
	if _, err := w.Once(ctx); err != nil {
		t.Fatal(err)
	}
	deliveryCheck(t, h, `SELECT status='skipped' AND review_reason='forbidden' AND run_id IS NULL FROM ai_trigger_executions WHERE event_id=$1`, revoked.EventID)
	if launches != 2 {
		t.Fatal("unexpected re-launch after configuration or identity change")
	}
	p, err := identity.Current(h.root.ctx)
	if err != nil {
		t.Fatal(err)
	}
	rows, err := eventhub.NewStore(h.pool).List(ctx, p.TenantID, p.Account.ID, p.IdentityBindingID, false, 100)
	if err != nil {
		t.Fatal(err)
	}
	for _, row := range rows {
		if row.EventID == revoked.EventID {
			t.Fatal("leaked evidence across identity bindings")
		}
	}
}
