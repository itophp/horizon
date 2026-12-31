//go:build integration

package tests

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"horizon/applications/digitalemployees"
	genai "horizon/foundation/gen/ai"
	gencapability "horizon/foundation/gen/capability"
	"horizon/foundation/kernel/outbox"
	"horizon/foundation/runtime/app"
	"horizon/foundation/system/governance"
	"horizon/foundation/system/identity"
	db "horizon/internal/repository/dbgen/digitalemployeedb"
)

func TestDigitalEmployeeAgentPosts(t *testing.T) {
	type data = map[string]any
	ctx := t.Context()
	handler, pool, admin := iamFixture(t)
	if err := (digitalemployees.Plugin{Module: digitalemployees.New(pool)}).Start(ctx); err != nil {
		t.Fatal(err)
	}
	owner := loginTenantIAM(t, handler, admin.Username, "tenant-a")
	installDigitalEmployees(t, owner)
	project := createProjectFixture(t, owner, data{"name": t.Name(), "code": "EMP-PROJECT"}, t.Name())
	source := "project.task.get@1.0.0"
	checkSucceeded(t, owner.invoke(t, "ai.config.agent.publish", data{"baseRevision": 0, "id": "task-reader", "instruction": "Read a project task", "modelProfile": "", "tools": []string{source}, "maxIterations": 2}, true))
	agents := []string{"task-reader@1"}
	catalog := decodeData[data](t, owner.invoke(t, "digitalEmployee.source.list", data{"agents": agents}, true))
	raw, _ := json.Marshal(catalog)
	if !strings.Contains(string(raw), "project.task.created") || strings.Contains(string(raw), "mail.message.received") {
		t.Fatalf("wrong event catalog %s", raw)
	}
	cfg := data{"name": t.Name(), "role": "Project reviewer", "scope": "Project tasks", "criteria": "Current status", "limits": "Read only", "goal": "Summarize task progress", "source": source, "mode": "multi", "agents": agents, "allow": []string{source}, "deny": []string{}, "triggers": []string{"event", "review"}, "events": []string{"project.task.created", "project.task.status.changed"}, "reviewMinutes": 3}
	trialReject(t, owner.invoke(t, "digitalEmployee.post.save", cfg, true), "invalid")
	cfg["agents"] = []string{agents[0], agents[0]}
	trialReject(t, owner.invoke(t, "digitalEmployee.post.save", cfg, true), "invalid")
	cfg["mode"], cfg["agents"] = "main", agents
	cfg["deny"] = []string{source}
	trialReject(t, owner.invoke(t, "digitalEmployee.post.save", cfg, true), "invalid")
	cfg["deny"], cfg["events"] = []string{}, []string{"mail.message.received"}
	trialReject(t, owner.invoke(t, "digitalEmployee.post.save", cfg, true), "invalid")
	cfg["events"] = []string{"project.task.created", "project.task.status.changed"}
	post := trialWrite(t, owner, "post.save", cfg)
	initial := data{"id": post, "revision": 1}
	rejectedTrigger := owner.invoke(t, "digitalEmployee.run.start", data{"id": post, "revision": 1, "trigger": "event"}, true)
	if rejectedTrigger.Code != http.StatusBadRequest || !strings.Contains(rejectedTrigger.Body.String(), `"field":"input.trigger"`) {
		t.Fatalf("forged event was not rejected at the input boundary: %d %s", rejectedTrigger.Code, rejectedTrigger.Body.String())
	}
	// The relay is not running yet. Delayed publication must never bring a
	// pre-delegation task into the new subscription.
	checkSucceeded(t, owner.invoke(t, "project.task.create", data{"projectId": project.Data.(data)["id"], "title": t.Name() + "-old"}, true))
	trialWrite(t, owner, "post.enable", initial)
	trialReject(t, owner.invoke(t, "digitalEmployee.post.remove", initial, true), "conflict")
	trialReject(t, owner.invoke(t, "digitalEmployee.post.pause", initial, true), "conflict")
	create := func(title string) any {
		return decodeData[data](t, owner.invoke(t, "project.task.create", data{"projectId": project.Data.(data)["id"], "title": title}, true))["id"]
	}
	first := create(t.Name())
	create(t.Name() + "-second")
	checkSucceeded(t, owner.invoke(t, "project.task.status.change", data{"id": first, "from": "todo", "status": "in_progress"}, true))
	iam := identity.New(pool, false)
	core := governance.New(pool, iam, governance.Options{EncryptionKey: []byte("01234567890123456789012345678901"), AITraceDir: t.TempDir(), StorageRoot: t.TempDir(), PublicWorkspace: "tenant-a"})
	_, start := deploymentHandlerWithRuntime(app.System{}, core, iam)
	running, cancel := context.WithTimeout(ctx, 35*time.Second)
	defer cancel()
	start(running)
	ticker := time.NewTicker(75 * time.Millisecond)
	defer ticker.Stop()
	for {
		var n, distinctEvents, due, objects, actors int
		if err := pool.QueryRow(running, `SELECT count(*),count(distinct event_key),count(review_at),count(distinct object_ref),count(*) FILTER(WHERE actor_id=$2)
   FROM digital_employee_runs WHERE tenant_id='tenant-a' AND post_id=$1 AND trigger_kind='event'`, post, admin.ID).Scan(&n, &distinctEvents, &due, &objects, &actors); err != nil {
			t.Fatal(err)
		}
		if n >= 3 {
			if n != 3 || distinctEvents != 3 || due != 2 || objects != 2 || actors != 3 {
				t.Fatalf("event delivery count=%d distinct=%d due=%d objects=%d delegated=%d", n, distinctEvents, due, objects, actors)
			}
			break
		}
		select {
		case <-running.Done():
			t.Fatalf("received %d real events", n)
		case <-ticker.C:
		}
	}
	trialWrite(t, owner, "post.pause", data{"id": post, "revision": 2})
	var pending int
	if err := pool.QueryRow(ctx, "SELECT count(*) FROM digital_employee_runs WHERE post_id=$1 AND review_at IS NOT NULL", post).Scan(&pending); err != nil || pending != 0 {
		t.Fatalf("pause left work: %d %v", pending, err)
	}
	trialWrite(t, owner, "post.remove", data{"id": post, "revision": 3})
	var removed bool
	if err := pool.QueryRow(ctx, `SELECT NOT EXISTS (SELECT 1 FROM digital_employee_posts WHERE id=$1) AND NOT EXISTS(SELECT 1 FROM digital_employee_runs WHERE post_id=$1)`, post).Scan(&removed); err != nil || !removed {
		t.Fatalf("remove left history %v", err)
	}
	checkSucceeded(t, owner.invoke(t, "project.task.get", data{"id": first}, true))
}

// A chosen workbench agent can execute an explicit create-and-enable request.
func TestDigitalEmployeeCreateByAssistant(t *testing.T) {
	type data = map[string]any
	owner, pool, admin := digitalEmployeeFixture(t)
	const source = "project.list@1.0.0"
	cfg := data{"name": t.Name(), "role": "Project reviewer", "goal": "Check current projects", "scope": "Assigned projects", "criteria": "Status", "limits": "No writes", "mode": "main", "agents": []string{"reader@1"}, "source": source, "events": []string{}, "allow": []string{source}, "deny": []string{}, "triggers": []string{"manual", "interval"}, "intervalMinutes": 3, "enable": true}
	model := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req taskTestChat
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Error(err)
			return
		}
		for _, msg := range req.Messages {
			if msg.Role == "tool" {
				var call struct {
					Status string
					Data   struct {
						ID, Revision int64
						Enabled      bool
						Source       string
					}
				}
				if json.Unmarshal([]byte(msg.Content), &call) != nil || call.Status != "succeeded" || call.Data.ID <= 0 || call.Data.Revision != 2 || !call.Data.Enabled || call.Data.Source != source {
					t.Errorf("invalid receipt %s", msg.Content)
				}
				taskTestReply(t, w, req, "", nil, itoa(call.Data.ID))
				return
			}
		}
		taskTestReply(t, w, req, "digitalEmployee.post.create", cfg, "")
	}))
	defer model.Close()
	saveAIConfig(t, owner, 0, data{"agent.enabled": true, "aiModels.deepseek.baseUrl": model.URL + "/v1", "aiModels.deepseek.token": "local-test"})
	publishTeamTestAgent(t, owner, 1, "reader", data{"tools": []string{source}})
	publishTeamTestAgent(t, owner, 2, "manager", data{"tools": []string{"digitalEmployee.post.create@1.0.0"}})
	response := owner.request(t, "POST", "/api/ai/runs", data{"agentRef": "manager@1", "question": "创建并启用项目跟进员", "sessionId": t.Name()}, true)
	checkStatus(t, response, http.StatusCreated)
	run := decodeBody[genai.AIRun](t, response)
	if run.Status != "completed" || len(run.Invocations) != 1 || run.Invocations[0].Status != "succeeded" || run.Invocations[0].Capability != "digitalEmployee.post.create" {
		t.Fatalf("missing successful creation %s", response.Body.String())
	}
	cards := decodeBody[[]gencapability.CapabilityApproval](t, owner.request(t, "GET", "/api/capabilities/approvals", nil, false))
	if len(cards) != 0 {
		t.Fatalf("unexpected approval count %d", len(cards))
	}
	var delegated bool
	if err := pool.QueryRow(t.Context(), `SELECT enabled AND revision=2 AND actor_id=$2 AND next_poll_at IS NOT NULL FROM digital_employee_posts WHERE id::text=$1`, run.Answer, admin.ID).Scan(&delegated); err != nil || !delegated {
		t.Fatalf("missing delegation %v", err)
	}
}

func TestDigitalEmployeeLivePollAndReview(t *testing.T) {
	type data = map[string]any
	owner, pool, _ := digitalEmployeeFixture(t)
	ctx, cancel := context.WithTimeout(t.Context(), 90*time.Second)
	defer cancel()
	first := t.Name() + "-first"
	second := t.Name() + "-second"
	createProjectFixture(t, owner, data{"name": first, "code": "POLL-ONE"}, first)
	model := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req taskTestChat
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil || len(req.Messages) == 0 {
			t.Errorf("invalid query payload: %v", err)
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		content := req.Messages[len(req.Messages)-1].Content
		if !strings.Contains(content, first) {
			t.Error("missing first project")
		}
		reply := first
		if strings.Contains(content, second) {
			reply = second
		}
		taskTestReply(t, w, req, "", nil, reply)
	}))
	defer model.Close()
	saveAIConfig(t, owner, 0, data{"agent.enabled": true, "aiModels.deepseek.baseUrl": model.URL + "/v1", "aiModels.deepseek.token": "local-test"})
	publishTeamTestAgent(t, owner, 1, "poller", data{"tools": []string{employeeSource}})
	post := trialWrite(t, owner, "post.save", data{
		"name": t.Name(), "role": "Project reviewer", "scope": "Assigned projects", "criteria": "Current status", "goal": "Check changes", "limits": "Read only",
		"source": employeeSource, "allow": []string{employeeSource}, "deny": []string{}, "events": []string{}, "mode": "main", "agents": []string{"poller@1"},
		"triggers": []string{"interval", "review"}, "intervalMinutes": 60, "reviewMinutes": 30,
	})
	trialWrite(t, owner, "post.enable", data{"id": post, "revision": 1})
	// Only accelerate the clock. Both polls and the review must go through
	// the real scheduler, the registered project capability and the worker.
	due := func(sql string) {
		t.Helper()
		if tag, err := pool.Exec(ctx, sql, post); err != nil || tag.RowsAffected() != 1 {
			t.Fatalf("wrong number of scheduled jobs: %v %v", tag, err)
		}
	}
	const poll = "UPDATE digital_employee_posts SET next_poll_at=now() WHERE id=$1 AND next_poll_at IS NOT NULL"
	due(poll)
	iam := identity.New(pool, false)
	core := governance.New(pool, iam, governance.Options{EncryptionKey: []byte("01234567890123456789012345678901"), AITraceDir: t.TempDir(), StorageRoot: t.TempDir(), PublicWorkspace: "tenant-a"})
	_, start := deploymentHandlerWithRuntime(app.System{}, core, iam)
	start(ctx)
	tick := time.NewTicker(100 * time.Millisecond)
	defer tick.Stop()
	wait := func(n int, kind, state, content string, reviews int) {
		t.Helper()
		for {
			var count, pending int
			var trigger, status, draft string
			err := pool.QueryRow(ctx, `SELECT count(*) OVER(),count(r.review_at) OVER(),r.trigger_kind,r.state,coalesce(d.content,'')
			 FROM digital_employee_runs r LEFT JOIN digital_employee_drafts d ON r.id=d.run_id AND r.tenant_id=d.tenant_id
			 WHERE r.post_id=$1 ORDER BY r.id DESC LIMIT 1`, post).Scan(&count, &pending, &trigger, &status, &draft)
			if err != nil && !errors.Is(err, pgx.ErrNoRows) {
				t.Fatal(err)
			}
			if count >= n && status != "running" && status != "queued" {
				if count != n || trigger != kind || status != state || draft != content || pending != reviews {
					t.Fatalf("poll %d: %s %s draft=%q reviews=%d", count, trigger, status, draft, pending)
				}
				return
			}
			select {
			case <-ctx.Done():
				t.Fatal("timed out waiting for poll", n)
			case <-tick.C:
			}
		}
	}
	wait(1, "interval", "succeeded", first, 1)
	due(poll)
	wait(2, "interval", "unchanged", "", 1)
	createProjectFixture(t, owner, data{"name": second, "code": "POLL-TWO"}, second)
	due("UPDATE digital_employee_runs SET review_at=now() WHERE post_id=$1 AND review_at IS NOT NULL")
	wait(3, "review", "succeeded", second, 0)
	trialWrite(t, owner, "post.remove", data{"id": post, "revision": 2})
	var count int
	if err := pool.QueryRow(ctx, "SELECT count(*) FROM digital_employee_drafts").Scan(&count); err != nil || count != 0 {
		t.Fatalf("drafts still present after removal: %d %v", count, err)
	}
}

func TestDigitalEmployeeRemovedObject(t *testing.T) {
	type data = map[string]any
	ctx := t.Context()
	owner, pool, admin := digitalEmployeeFixture(t)
	const read, removed, saved = "digitalEmployee.post.get@1.0.0", "digitalEmployee.post.removed", "digitalEmployee.post.saved"
	const task = "automation.task.get@1.0.0"
	saveAIConfig(t, owner, 0, data{"agent.enabled": true, "aiModels.deepseek.baseUrl": "http://127.0.0.1:1/v1", "aiModels.deepseek.token": "local-only"})
	publishTeamTestAgent(t, owner, 1, "lifecycle-reader", data{"tools": []string{read, task}})
	agents := []string{"lifecycle-reader@1"}
	cfg := data{"name": t.Name(), "role": "Reviewer", "scope": "Post changes", "goal": "Summarize", "criteria": "State", "limits": "Read only", "mode": "main", "agents": agents, "triggers": []string{"event"}, "deny": []string{}}
	for _, pair := range []struct{ ref, live, gone string }{{task, "automation.task.created", "automation.task.deleted"}, {read, saved, removed}} {
		result := decodeData[struct {
			Items []struct {
				Ref    string
				Events []string
			}
		}](t, owner.invoke(t, "digitalEmployee.source.list", data{"agents": agents, "keyword": pair.ref}, true))
		if len(result.Items) != 1 || result.Items[0].Ref != pair.ref || !slices.Contains(result.Items[0].Events, pair.live) || slices.Contains(result.Items[0].Events, pair.gone) {
			t.Fatalf("unexpected lifecycle bindings for %s: %v", pair.ref, result.Items)
		}
		cfg["source"], cfg["allow"], cfg["events"] = pair.ref, []string{pair.ref}, []string{pair.gone}
		trialReject(t, owner.invoke(t, "digitalEmployee.post.save", cfg, true), "invalid")
	}
	cfg["events"] = []string{saved}
	target := trialWrite(t, owner, "post.save", cfg)
	cfg["name"] = "Subscription"
	post := trialWrite(t, owner, "post.save", cfg)
	trialWrite(t, owner, "post.enable", data{"id": post, "revision": 1})
	trialWrite(t, owner, "post.remove", data{"id": target, "revision": 1})
	trialReject(t, owner.invoke(t, "digitalEmployee.post.get", data{"id": target}, true), "not_found")
	cfg["name"] = "Visible post"
	live := trialWrite(t, owner, "post.save", cfg)
	relay := outbox.NewRelay(pool, nil)
	for {
		n, err := relay.Once(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if n == 0 {
			break
		}
	}
	var emitted bool
	if err := pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM cap_events WHERE tenant_id='tenant-a' AND event_type=$1 AND aggregate_id=$2)`, removed, fmt.Sprint(target)).Scan(&emitted); err != nil || !emitted {
		t.Fatalf("business deletion must still be published: %v", err)
	}
	routes, err := json.Marshal(projectHarnessForPool(t, pool, admin).gw.ObjectEventBindings())
	if err != nil {
		t.Fatal(err)
	}
	// Reproduce a legacy mixed subscription on the actual saved post. Only
	// the obsolete configuration is simulated, and it never commits.
	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx)
	tag, err := tx.Exec(ctx, `UPDATE digital_employee_posts SET config=jsonb_set(config,'{events}',(config->'events')||to_jsonb($2::text)) WHERE tenant_id='tenant-a' AND id=$1`, post, removed)
	if err != nil || tag.RowsAffected() != 1 {
		t.Fatalf("legacy binding: %v", err)
	}
	rows, err := db.New(tx).ListIncoming(ctx, routes)
	if err != nil || len(rows) != 1 || rows[0].ID != post || rows[0].EventType != saved || rows[0].AggregateID != fmt.Sprint(live) {
		t.Fatalf("expected only the live object, got %v, %v", rows, err)
	}
}
