//go:build integration

package tests

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"horizon/applications/digitalemployees"
	genai "horizon/foundation/gen/ai"
	gencapability "horizon/foundation/gen/capability"
	"horizon/foundation/runtime/app"
	"horizon/foundation/system/governance"
	"horizon/foundation/system/identity"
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

// Only the model transport is local. The workbench discovers the registered
// action, requests confirmation, resumes it under the human's identity and
// saves a real, versioned employee through the same Gateway as the UI.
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
			if msg.Role == "tool" && strings.Contains(msg.Content, "awaiting_approval") {
				taskTestReply(t, w, req, "", nil, "Waiting for confirmation")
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
	if run.Status != "awaiting_approval" || len(run.Invocations) != 1 {
		t.Fatalf("missing confirmation %s", response.Body.String())
	}
	var count int
	if err := pool.QueryRow(t.Context(), "SELECT count(*) FROM digital_employee_posts").Scan(&count); err != nil || count != 0 {
		t.Fatalf("premature write %v", err)
	}
	cards := decodeBody[[]gencapability.CapabilityApproval](t, owner.request(t, "GET", "/api/capabilities/approvals", nil, false))
	if len(cards) != 1 {
		t.Fatalf("unexpected approval count %d", len(cards))
	}
	result := decodeData[data](t, owner.request(t, "POST", "/api/capabilities/approvals/"+itoa(cards[0].ID)+"/decisions", data{"approve": true}, true))
	if result["enabled"] != true || result["revision"] != float64(2) || result["source"] != source {
		t.Fatalf("invalid receipt %v", result)
	}
	var delegated bool
	if err := pool.QueryRow(t.Context(), `SELECT enabled AND actor_id=$2 AND next_poll_at IS NOT NULL FROM digital_employee_posts WHERE id=$1`, result["id"], admin.ID).Scan(&delegated); err != nil || !delegated {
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
