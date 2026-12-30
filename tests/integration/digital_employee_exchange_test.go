//go:build integration

package tests

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"horizon/applications/digitalemployees"
	genidentity "horizon/foundation/gen/identity"
	"horizon/foundation/runtime/app"
	"horizon/foundation/system/governance"
	"horizon/foundation/system/identity"
)

const employeeSource = "project.list@1.0.0"

// Feed the worker through an actual project query. The submitter may read
// the shared project only, whereas the enabler belongs to both projects.
func employeeProjects(t *testing.T, owner iamClient, member int64) (string, string) {
	t.Helper()
	shared, private := t.Name()+"-shared", t.Name()+"-private"
	project := createProjectFixture(t, owner, map[string]any{"name": shared, "code": "EMP-SHARED"}, "emp-shared")
	createProjectFixture(t, owner, map[string]any{"name": private, "code": "EMP-PRIVATE"}, "emp-private")
	checkSucceeded(t, owner.invoke(t, "project.member.add", map[string]any{"projectId": project.Data.(map[string]any)["id"], "accountId": member}, true))
	return shared, private
}

func TestDigitalEmployeeAgentExchanges(t *testing.T) {
	type data = map[string]any
	dir := t.TempDir()
	handler, pool, admin := iamFixtureWithTraceDir(t, dir)
	if err := (digitalemployees.Plugin{Module: digitalemployees.New(pool)}).Start(t.Context()); err != nil {
		t.Fatal(err)
	}
	owner := loginTenantIAM(t, handler, admin.Username, "tenant-a")
	installDigitalEmployees(t, owner)
	otherID := createIAMGovernanceUser(t, owner, "employee-observer")
	seedTenantRole(t, pool, "tenant-a", "employee-observer", admin.ID, otherID, []*genidentity.PermissionGrant{
		{Permission: "project.list", Effect: "allow", Scope: "ALL"},
		{Permission: "digitalEmployee.run.get", Effect: "allow", Scope: "ALL"},
		{Permission: "digitalEmployee.run.start", Effect: "allow", Scope: "ALL"},
		{Permission: "ai.usage.list", Effect: "allow", Scope: "ALL"},
		{Permission: "ai.usage.get", Effect: "allow", Scope: "ALL"},
		{Permission: "assistant:use", Effect: "allow", Scope: "ALL"},
	})
	other := loginTenantIAM(t, handler, "employee-observer", "tenant-a")

	shared, private := employeeProjects(t, owner, otherID)
	const invalidPost = "复核分工越界"
	const plan = `{"assignments":[{"member":1,"task":"核查项目"}]}`
	const finding = "项目核查结果待复核"
	const summary = "汇总后提交人工审核"
	replies := map[string]string{"plan": plan, "member": finding, "summary": summary}
	model := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req taskTestChat
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil || len(req.Messages) == 0 {
			t.Errorf("bad model request: %v", err)
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		last := req.Messages[len(req.Messages)-1]
		var input struct {
			Facts      string
			Post       struct{ Name string }
			Current    struct{ Stage string }
			Assignment struct {
				Member int
				Task   string
			}
			Previous []struct{ Output string }
		}
		if err := json.Unmarshal([]byte(last.Content), &input); err != nil || last.Role != "user" || replies[input.Current.Stage] == "" {
			t.Errorf("invalid stage input: %v", err)
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		if !strings.Contains(input.Facts, shared) {
			t.Error("a real project result must reach each stage")
		}
		if input.Post.Name == invalidPost {
			if input.Current.Stage != "plan" {
				t.Error("continued after assigning work outside the member roster")
			}
			// The lead is not counted. A two-agent post has only member 1.
			taskTestReply(t, w, req, "", nil, `{"assignments":[{"member":2,"task":"核查项目"}]}`)
			return
		}
		switch input.Current.Stage {
		case "member":
			if input.Assignment.Member != 1 || input.Assignment.Task != "核查项目" || len(input.Previous) != 0 {
				t.Error("member did not receive its own assignment in isolation")
			}
		case "summary":
			if len(input.Previous) != 2 || input.Previous[1].Output != finding {
				t.Error("lead did not receive the member's answer")
			}
		}
		taskTestReply(t, w, req, "", nil, replies[input.Current.Stage])
	}))
	defer model.Close()
	saveAIConfig(t, owner, 0, data{"agent.enabled": true, "aiModels.deepseek.baseUrl": model.URL + "/v1", "aiModels.deepseek.token": "fixture-only"})
	for i, id := range []string{"lead", "inspect"} {
		publishTeamTestAgent(t, owner, i+1, id, data{"tools": []string{employeeSource}})
	}
	cfg := data{
		"name": "项目核查", "role": "项目专员", "scope": "参与的项目", "criteria": "项目状态", "limits": "仅建议，密码：exchange-redaction-probe",
		"source": employeeSource, "goal": "复查项目进展", "mode": "main", "agents": []string{"lead@1", "inspect@1"}, "triggers": []string{"manual"},
		"allow": []string{employeeSource}, "deny": []string{}, "events": []string{},
	}
	post := trialWrite(t, owner, "post.save", cfg)
	trialWrite(t, owner, "post.enable", data{"id": post, "revision": 1})
	// The same submitter owns a trial, but the enabler owns a manual run.
	trial := trialWrite(t, other, "run.start", data{"id": post, "revision": 2, "trigger": "test"})
	manual := trialWrite(t, other, "run.start", data{"id": post, "revision": 2, "trigger": "manual"})
	cfg["name"] = invalidPost
	invalid := trialWrite(t, owner, "post.save", cfg)
	rejected := trialWrite(t, owner, "run.start", data{"id": invalid, "revision": 1, "trigger": "test"})
	// Member 1 must still resolve to the version pinned when the runs were queued.
	publishTeamTestAgent(t, owner, 3, "inspect", data{"tools": []string{}, "instruction": "replacement-instruction"})

	// Use the registered worker and Gateway together so both use the same plugin instance.
	iam := identity.New(pool, false)
	core := governance.New(pool, iam, governance.Options{
		EncryptionKey: []byte("01234567890123456789012345678901"), AITraceDir: dir, StorageRoot: t.TempDir(), PublicWorkspace: "tenant-a",
	})
	_, start := deploymentHandlerWithRuntime(app.System{}, core, iam)
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	start(ctx)
	tick := time.NewTicker(20 * time.Millisecond)
	defer tick.Stop()
	for {
		var pending bool
		if err := pool.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM digital_employee_runs
			WHERE tenant_id='tenant-a' AND id IN ($1,$2,$3) AND state IN ('queued','running'))`, trial, manual, rejected).Scan(&pending); err != nil {
			t.Fatal(err)
		}
		if !pending {
			break
		}
		select {
		case <-ctx.Done():
			t.Fatal("worker did not finish the three runs")
		case <-tick.C:
		}
	}
	cancel()
	failed := decodeData[struct {
		State, Error string
		Steps        []digitalemployees.AgentStep
		HasDraft     bool
	}](t, owner.invoke(t, "digitalEmployee.run.get", data{"id": rejected}, true))
	if failed.State != "failed" || failed.Error != "assignment_unknown" || failed.HasDraft || len(failed.Steps) != 1 ||
		failed.Steps[0].Stage != "plan" || failed.Steps[0].Error != failed.Error || failed.Steps[0].Output != "" {
		t.Fatal("invalid assignment did not stop at the planning step with a public reason and no draft")
	}
	now := time.Now().UTC()
	for _, id := range []int64{trial, manual} {
		executor, observer := owner, other
		if id == trial {
			executor, observer = other, owner
		}
		trialReject(t, observer.invoke(t, "digitalEmployee.run.get", data{"id": id}, true), "forbidden")
		record := executor.invoke(t, "digitalEmployee.run.get", data{"id": id}, true)
		run := decodeData[struct {
			State, Error string
			Steps        []digitalemployees.AgentStep
		}](t, record)
		if run.State != "succeeded" || len(run.Steps) != 3 || run.Steps[1].Ref != "inspect@1" ||
			!strings.Contains(run.Steps[1].Input, employeeSource) || run.Steps[2].Output != summary {
			t.Fatalf("invalid run %d: state=%s failure=%s steps=%d", id, run.State, run.Error, len(run.Steps))
		}
		for _, private := range []string{shared, private, "assignments", "lead-instruction", "inspect-instruction", `"trace"`, `"request"`, `"response"`} {
			if strings.Contains(record.Body.String(), private) {
				t.Fatalf("run.get exposed %s outside the public step summary", private)
			}
		}
		ref := fmt.Sprintf("digitalEmployee:%d", id)
		filter := data{"scope": "own", "runRef": ref, "origin": "component", "sort": "sequence", "zone": "UTC",
			"from": now.Add(-time.Hour).Format(time.RFC3339Nano), "to": now.Add(time.Hour).Format(time.RFC3339Nano)}
		items := decodeData[struct{ Items []data }](t, executor.invoke(t, "ai.usage.list", filter, true)).Items
		if len(items) != 3 {
			t.Fatalf("%s has %d requests", ref, len(items))
		}
		delete(filter, "sort")
		for i, stage := range []string{"plan", "member", "summary"} {
			row := items[i]
			scene := "digitalEmployee.run." + stage
			if row["scene"] != scene || row["agent"] != []string{"lead", "inspect", "lead"}[i] || row["version"] != "1" ||
				row["purpose"] != "generation" || row["runRef"] != ref || row["trace"] != nil {
				t.Fatalf("%s stage %s has incorrect metadata", ref, stage)
			}
			filter["id"], filter["scene"], filter["agent"], filter["agentVersion"] = row["id"], scene, row["agent"], row["version"]
			detail := decodeData[struct {
				TraceStatus string
				Trace       struct {
					Request  json.RawMessage
					Response []struct{ Role, Content string }
				}
			}](t, executor.invoke(t, "ai.usage.get", filter, true))
			request, response := string(detail.Trace.Request), detail.Trace.Response
			if detail.TraceStatus != "available" || !strings.Contains(request, shared) || strings.Contains(request, private) != (id == manual) || strings.Contains(request, "-instruction") ||
				strings.Contains(request, "exchange-redaction-probe") || !strings.Contains(request, "[redacted]") ||
				len(response) != 1 || response[0].Role != "assistant" || response[0].Content != replies[stage] {
				t.Fatalf("%s stage %s exchange missing, mixed or unredacted", ref, stage)
			}
		}
		trialReject(t, observer.invoke(t, "ai.usage.get", filter, true), "not_found")
		filter["scope"] = "workspace"
		metadata := decodeData[data](t, observer.invoke(t, "ai.usage.get", filter, true))
		if metadata["id"] != filter["id"] || metadata["trace"] != nil || metadata["traceStatus"] != nil {
			t.Fatal("workspace reporting exposed another account's messages")
		}
	}
	files, err := os.ReadDir(dir)
	if err != nil || len(files) != 7 {
		t.Fatalf("expected seven encrypted exchanges, got %d: %v", len(files), err)
	}
	for _, file := range files {
		raw, err := os.ReadFile(filepath.Join(dir, file.Name()))
		if err != nil || !strings.HasPrefix(string(raw), "enc:v1:") || strings.Contains(string(raw), "核查项目") || strings.Contains(string(raw), summary) {
			t.Fatal("exchange was not encrypted on disk")
		}
	}
}
