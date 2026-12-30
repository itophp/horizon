//go:build integration

package tests

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"horizon/applications/digitalemployees"
	genidentity "horizon/foundation/gen/identity"
	"horizon/foundation/kernel/approval"
	"horizon/foundation/runtime/app"
	"horizon/foundation/system/governance"
	"horizon/foundation/system/identity"
)

func TestDigitalEmployeeAgentTools(t *testing.T) {
	type data = map[string]any
	const preview, send = "notification.preview.read", "notification.send"
	const noAccess, pending = "无权调用通知工具", "通知待审批，尚未发送"
	const title, body = "项目核对", "密码：tool-redaction-probe"
	dir := t.TempDir()
	handler, pool, admin := iamFixtureWithTraceDir(t, dir)
	if err := (digitalemployees.Plugin{Module: digitalemployees.New(pool)}).Start(t.Context()); err != nil {
		t.Fatal(err)
	}
	assignNotificationDepartment(t, pool, admin.ID)
	owner := loginTenantIAM(t, handler, admin.Username, "tenant-a")
	installDigitalEmployees(t, owner)
	userID := createIAMGovernanceUser(t, owner, "employee-tool-observer")
	seedTenantRole(t, pool, "tenant-a", "employee-tool-observer", admin.ID, userID, []*genidentity.PermissionGrant{
		{Permission: "project.list", Effect: "allow", Scope: "ALL"},
		{Permission: "digitalEmployee.run.get", Effect: "allow", Scope: "ALL"},
		{Permission: "digitalEmployee.run.start", Effect: "allow", Scope: "ALL"},
		{Permission: "ai.usage.get", Effect: "allow", Scope: "ALL"},
		{Permission: "assistant:use", Effect: "allow", Scope: "ALL"},
	})
	observer := loginTenantIAM(t, handler, "employee-tool-observer", "tenant-a")
	shared, private := employeeProjects(t, owner, userID)
	targets := []data{{"kind": "account", "id": admin.ID}}
	type receipt struct {
		Status, InvocationID, ErrorCode string
		ApprovalID                      int64
		Data                            struct{ RecipientCount int }
	}
	model := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req taskTestChat
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil || len(req.Messages) == 0 {
			t.Errorf("bad model request: %v", err)
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		last := req.Messages[len(req.Messages)-1]
		if last.Role == "user" {
			var payload struct{ Facts string }
			if err := json.Unmarshal([]byte(last.Content), &payload); err != nil || !strings.Contains(payload.Facts, shared) {
				t.Error("missing project query results")
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			if !strings.Contains(payload.Facts, private) {
				if len(req.Tools) != 1 || req.Tools[0].Function.Name != "project_list" {
					t.Error("trial submitter inherited the enabler's notification permissions")
				}
				taskTestReply(t, w, req, "", nil, noAccess)
				return
			}
		}
		offered := map[string]bool{}
		for _, tool := range req.Tools {
			offered[tool.Function.Name] = true
		}
		if len(req.Tools) != 3 || !offered["project_list"] || !offered["notification_preview_read"] || !offered["notification_send"] {
			t.Error("manual run did not use the pinned Agent's exact tool set")
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		if last.Role == "user" {
			taskTestReply(t, w, req, preview, data{"targets": targets}, "")
			return
		}
		var result receipt
		if last.Role != "tool" || json.Unmarshal([]byte(last.Content), &result) != nil || result.InvocationID == "" {
			t.Error("expected a Gateway receipt")
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		switch {
		case result.Status == "succeeded" && result.Data.RecipientCount == 1:
			taskTestReply(t, w, req, send, data{"targets": targets, "title": title, "markdown": body, "email": false}, "")
		case result.Status == "awaiting_approval" && result.ApprovalID > 0 && result.ErrorCode == "approval_required":
			taskTestReply(t, w, req, "", nil, pending)
		default:
			t.Errorf("unexpected tool result: status=%s error=%s", result.Status, result.ErrorCode)
			w.WriteHeader(http.StatusBadRequest)
		}
	}))
	defer model.Close()
	saveAIConfig(t, owner, 0, data{"agent.enabled": true, "aiModels.deepseek.baseUrl": model.URL + "/v1", "aiModels.deepseek.token": "fixture-only"})
	tools := []string{employeeSource, preview + "@1.0.0", send + "@1.0.0"}
	publishTeamTestAgent(t, owner, 1, "notifier", data{"tools": tools, "maxIterations": 5})
	post := trialWrite(t, owner, "post.save", data{
		"name": "项目提醒", "role": "项目专员", "scope": "参与的项目", "criteria": "项目状态", "limits": "通知需审批",
		"source": employeeSource, "goal": "预览接收人和申请发送通知", "mode": "main", "agents": []string{"notifier@1"}, "triggers": []string{"manual"},
		"allow": tools, "deny": []string{}, "events": []string{},
	})
	trialWrite(t, owner, "post.enable", data{"id": post, "revision": 1})
	trial := trialWrite(t, observer, "run.start", data{"id": post, "revision": 2, "trigger": "test"})
	manual := trialWrite(t, observer, "run.start", data{"id": post, "revision": 2, "trigger": "manual"})
	// A newer Agent drops all tools. The two queued runs still use notifier@1.
	publishTeamTestAgent(t, owner, 2, "notifier", data{"tools": []string{}})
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
		var busy bool
		if err := pool.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM digital_employee_runs
			WHERE tenant_id='tenant-a' AND id IN ($1,$2) AND state IN ('queued','running'))`, trial, manual).Scan(&busy); err != nil {
			t.Fatal(err)
		}
		if !busy {
			break
		}
		select {
		case <-ctx.Done():
			t.Fatal("worker did not finish the trial and manual run")
		case <-tick.C:
		}
	}
	cancel()
	for id, expected := range map[int64]string{trial: noAccess, manual: pending} {
		executor, denied := owner, observer
		if id == trial {
			executor, denied = observer, owner
		}
		trialReject(t, denied.invoke(t, "digitalEmployee.run.get", data{"id": id}, true), "forbidden")
		record := executor.invoke(t, "digitalEmployee.run.get", data{"id": id}, true)
		run := decodeData[struct {
			State, Error string
			Steps        []digitalemployees.AgentStep
		}](t, record)
		if run.State != "succeeded" || len(run.Steps) != 1 || run.Steps[0].Ref != "notifier@1" || run.Steps[0].Output != expected {
			t.Fatalf("wrong tool outcome for run %d: state=%s error=%s", id, run.State, run.Error)
		}
		if strings.Contains(record.Body.String(), shared) || strings.Contains(record.Body.String(), private) || strings.Contains(record.Body.String(), "capabilityCalls") || strings.Contains(record.Body.String(), "tool-redaction-probe") {
			t.Fatal("run summary exposed the private exchange")
		}
	}

	now := time.Now().UTC()
	filter := data{"scope": "own", "runRef": fmt.Sprintf("digitalEmployee:%d", manual), "origin": "component", "sort": "sequence",
		"scene": "digitalEmployee.run.solo", "agent": "notifier", "agentVersion": "1",
		"from": now.Add(-time.Hour).Format(time.RFC3339Nano), "to": now.Add(time.Hour).Format(time.RFC3339Nano), "zone": "UTC"}
	items := decodeData[struct{ Items []data }](t, owner.invoke(t, "ai.usage.list", filter, true)).Items
	if len(items) != 3 {
		t.Fatalf("expected preview, send and answer requests, got %d", len(items))
	}
	delete(filter, "sort")
	for i, row := range items {
		filter["id"], filter["scope"] = row["id"], "own"
		res := owner.invoke(t, "ai.usage.get", filter, true)
		detail := decodeData[struct {
			TraceStatus string
			Trace       struct {
				Response        []struct{ ToolCalls []struct{ ID, Name string } }
				CapabilityCalls []struct {
					Capability, Version, Status, InvocationID, ToolCallID, Input, Output string
					ApprovalID                                                           int64
					DurationMs                                                           *float64
				}
			}
		}](t, res)
		calls := detail.Trace.CapabilityCalls
		if detail.TraceStatus != "available" || strings.Contains(res.Body.String(), "tool-redaction-probe") {
			t.Fatalf("exchange %d is missing or unredacted", i)
		}
		if i == 2 {
			if len(calls) != 0 {
				t.Fatal("final answer attributed a previous tool result to a new call")
			}
			continue
		}
		if len(calls) != 1 || len(detail.Trace.Response) != 1 || len(detail.Trace.Response[0].ToolCalls) != 1 {
			t.Fatalf("exchange %d must link one model tool request to one capability invocation", i)
		}
		call, tool := calls[0], detail.Trace.Response[0].ToolCalls[0]
		if call.Capability != []string{preview, send}[i] || call.Version != "1.0.0" || call.InvocationID == "" ||
			call.DurationMs == nil || *call.DurationMs < 0 || tool.ID == "" || call.ToolCallID != tool.ID || tool.Name != strings.ReplaceAll(call.Capability, ".", "_") {
			t.Fatalf("exchange %d attributed the wrong tool or version", i)
		}
		var input data
		var out receipt
		if json.Unmarshal([]byte(call.Input), &input) != nil || input["targets"] == nil || input["markdown"] != nil ||
			json.Unmarshal([]byte(call.Output), &out) != nil || out.InvocationID != call.InvocationID || out.Status != call.Status {
			t.Fatalf("exchange %d did not project a safe input and matching Gateway receipt", i)
		}
		var audited bool
		if err := pool.QueryRow(t.Context(), `SELECT EXISTS (SELECT 1 FROM cap_invocations WHERE tenant_id='tenant-a'
			AND account_id=$1 AND origin='agent' AND invocation_id=$2 AND capability=$3 AND capability_version=$4 AND status=$5)`,
			admin.ID, call.InvocationID, call.Capability, call.Version, call.Status).Scan(&audited); err != nil || !audited {
			t.Fatalf("exchange %d has no matching invocation under the enabler: %v", i, err)
		}
		if i == 0 {
			if call.Status != "succeeded" || out.Data.RecipientCount != 1 {
				t.Fatal("preview did not return the approved recipient scope")
			}
		} else {
			if call.Status != "awaiting_approval" || call.ApprovalID == 0 || call.ApprovalID != out.ApprovalID || out.ErrorCode != "approval_required" || input["title"] != title {
				t.Fatal("write was not reported as awaiting confirmation")
			}
			card, err := approval.NewStore(pool).Get(t.Context(), "tenant-a", call.ApprovalID)
			if err != nil || card.Status != approval.Pending || card.Kind != "confirm" || card.AccountID != admin.ID ||
				card.InvocationID != call.InvocationID || card.Capability != send || card.Version != call.Version {
				t.Fatalf("missing or incorrect pending approval: %v", err)
			}
		}
		trialReject(t, observer.invoke(t, "ai.usage.get", filter, true), "not_found")
		filter["scope"] = "workspace"
		meta := decodeData[data](t, observer.invoke(t, "ai.usage.get", filter, true))
		if meta["id"] != row["id"] || meta["trace"] != nil || meta["traceStatus"] != nil {
			t.Fatal("workspace usage reader saw the enabler's private tool exchange")
		}
	}
	var sent int
	if err := pool.QueryRow(t.Context(), `SELECT count(*) FROM gov_announcements WHERE tenant_id='tenant-a'`).Scan(&sent); err != nil || sent != 0 {
		t.Fatalf("notification was sent before approval: count=%d err=%v", sent, err)
	}
}
