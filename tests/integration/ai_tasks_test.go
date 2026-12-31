//go:build integration

package tests

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"horizon/deployment/database"
	genai "horizon/foundation/gen/ai"
	genidentity "horizon/foundation/gen/identity"
	"horizon/foundation/kernel/capability/contracts"
	"horizon/foundation/runtime/app"
	"horizon/foundation/system/governance"
	"horizon/foundation/system/identity"
)

type taskTestCard struct {
	RunID, RootRunID, ChildRunID, Revision int64
	Status, SessionID                      string
	CanCancel                              bool
	Items                                  []struct {
		Kind, Ref, Status, ResourceRef, ProofID, ExpiresAt string
		Revision, ApprovalID                               int64
		CanAct                                             bool
		Choices                                            []struct {
			ID    int64
			Label string
		}
	}
}

type taskTestChat struct {
	Messages []struct{ Role, Content string }
	Tools    []struct{ Function struct{ Name string } }
}

func taskTestReply(t *testing.T, w http.ResponseWriter, r taskTestChat, name string, in map[string]any, message string) {
	t.Helper()
	w.Header().Set("Content-Type", "application/json")
	finish := "stop"
	out := map[string]any{"role": "assistant", "content": message}
	if name != "" {
		tool := strings.ReplaceAll(name, ".", "_")
		available := false
		for _, entry := range r.Tools {
			if entry.Function.Name == tool {
				available = true
			}
		}
		if !available {
			modelSearch(t, w, fmt.Sprintf("lookup-%d", len(r.Messages)), name+"@1.0.0")
			return
		}
		input, err := json.Marshal(in)
		if err != nil {
			t.Error(err)
			return
		}
		finish = "tool_calls"
		out["tool_calls"] = []any{map[string]any{"id": fmt.Sprintf("use-%d", len(r.Messages)), "type": "function", "function": map[string]string{"name": tool, "arguments": string(input)}}}
	}
	if err := json.NewEncoder(w).Encode(map[string]any{"id": "chat", "choices": []any{map[string]any{"index": 0, "message": out, "finish_reason": finish}}}); err != nil {
		t.Error(err)
	}
}

// The model can only refer to a result it actually received. It never sees
// the selected option or a reauthentication proof before the human decision.
func taskTestModel(t *testing.T, owner iamClient, projectID int64, device string, review int64, continued *atomic.Int32) {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req taskTestChat
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Error(err)
			return
		}
		var source, question string
		var cancellation map[string]any
		for _, msg := range req.Messages {
			if strings.Contains(msg.Content, "TestOnly!2026Secure") {
				t.Error("password reached model")
			}
			if msg.Role == "user" {
				question = msg.Content
			}
			if strings.Contains(msg.Content, `"outcomes":`) {
				continued.Add(1)
				var verified struct {
					Decisions []struct {
						Target     string
						Parameters map[string]any
					}
				}
				if err := json.Unmarshal([]byte(msg.Content[strings.LastIndex(msg.Content, "\n")+1:]), &verified); err != nil {
					t.Error("missing verified decision payload")
					w.WriteHeader(400)
					return
				}
				if len(verified.Decisions) == 1 && verified.Decisions[0].Target == "project.member.add@1.0.0" {
					taskTestReply(t, w, req, "project.member.add", verified.Decisions[0].Parameters, "")
					return
				}
				taskTestReply(t, w, req, "", nil, "已收到办理回执。")
				return
			}
			if msg.Role != "tool" {
				continue
			}
			var result struct {
				InvocationID, Status, ErrorCode string
				Data                            struct {
					Status          string
					Items           []map[string]any
					RunID, Revision int64
					CanCancel       bool
				}
			}
			if json.Unmarshal([]byte(msg.Content), &result) != nil || result.InvocationID == "" {
				continue
			}
			if result.Status != "succeeded" {
				t.Errorf("unexpected task tool response %q %q", result.Status, result.ErrorCode)
				taskTestReply(t, w, req, "", nil, "失败")
				return
			}
			if result.Data.Status == "waiting" {
				if strings.HasPrefix(question, "Cancel task ") {
					if !result.Data.CanCancel || len(result.Data.Items) != 1 || result.Data.Items[0]["canAct"] != false || result.Data.Items[0]["ref"] != nil {
						t.Error("task cancellation must not grant a human handoff or decision")
					}
					cancellation = map[string]any{"runId": result.Data.RunID, "revision": result.Data.Revision}
					continue
				}
				taskTestReply(t, w, req, "", nil, "请在登录后的工作台处理。")
				return
			}
			if result.Data.Status == "cancelled" {
				taskTestReply(t, w, req, "", nil, "已取消。")
				return
			}
			if len(result.Data.Items) > 0 {
				source = result.InvocationID
			}
		}
		switch {
		case cancellation != nil:
			taskTestReply(t, w, req, "ai.task.cancel", cancellation, "")
		case strings.HasPrefix(question, "Cancel task "):
			var runID int64
			if _, err := fmt.Sscanf(question, "Cancel task %d", &runID); err != nil {
				t.Error(err)
			}
			taskTestReply(t, w, req, "ai.task.get", map[string]any{"runId": runID}, "")
		case strings.Contains(question, "设备"):
			taskTestReply(t, w, req, "ai.task.request", map[string]any{"kind": "device_sign_out", "deviceId": device}, "")
		case strings.Contains(question, "复核"):
			taskTestReply(t, w, req, "ai.task.request", map[string]any{"kind": "access_review", "reviewId": review}, "")
		case source != "":
			taskTestReply(t, w, req, "ai.task.request", map[string]any{"kind": "clarification", "sourceInvocationId": source}, "")
		default:
			taskTestReply(t, w, req, "project.member.search", map[string]any{"projectId": projectID, "keyword": "handpick"}, "")
		}
	}))
	t.Cleanup(server.Close)
	saveAIConfig(t, owner, 0, map[string]any{"assistant.enabled": true, "agent.enabled": true, "aiModels.deepseek.baseUrl": server.URL + "/v1", "aiModels.deepseek.token": "test-only-token"})
}

func taskTestGet(t *testing.T, owner iamClient, id int64) taskTestCard {
	t.Helper()
	r := owner.invoke(t, "ai.task.get", map[string]any{"runId": id}, true)
	checkStatus(t, r, 200)
	return decodeData[taskTestCard](t, r)
}

func startTestTask(t *testing.T, owner iamClient, session, question string) taskTestCard {
	t.Helper()
	r := owner.request(t, "POST", "/api/ai/runs", map[string]any{"sessionId": session, "question": question}, true)
	checkStatus(t, r, http.StatusCreated)
	run := decodeBody[genai.AIRun](t, r)
	if run.Status != "completed" {
		t.Fatalf("initial model run %s %s", run.Status, run.ErrorCode)
	}
	card := taskTestGet(t, owner, run.ID)
	if card.RunID != run.ID || card.RootRunID != run.ID || card.Status != "waiting" || !card.CanCancel || len(card.Items) != 1 || !card.Items[0].CanAct || card.Items[0].Ref == "" {
		t.Fatalf("waiting card not ready: %+v", card)
	}
	expiry, err := time.Parse(time.RFC3339, card.Items[0].ExpiresAt)
	if err != nil || time.Until(expiry) < 23*time.Hour+59*time.Minute || time.Until(expiry) > 24*time.Hour {
		t.Fatal("unexpected human deadline", expiry, err)
	}
	return card
}

func taskAccount(t *testing.T, owner iamClient, name string) int64 {
	t.Helper()
	return int64(checkIAMInvocation(t, owner.invoke(t, "identity.account.create", map[string]any{
		"username": name, "fullName": name, "initialStatus": "active", "password": "TestOnly!2026Secure",
	}, true))["id"].(float64))
}

func chooseTestTask(t *testing.T, owner iamClient, card taskTestCard, id int64) *httptest.ResponseRecorder {
	t.Helper()
	w := card.Items[0]
	return owner.invoke(t, "ai.task.choose", map[string]any{"runId": card.RunID, "revision": w.Revision, "ref": w.Ref, "choiceId": id}, true)
}

func taskTestWorker(t *testing.T, pool *pgxpool.Pool) context.CancelFunc {
	t.Helper()
	iam := identity.New(pool, false)
	core := governance.New(pool, iam, governance.Options{
		EncryptionKey: []byte("01234567890123456789012345678901"), StorageRoot: t.TempDir(),
		PublicWorkspace: "tenant-a", TaskResumeTenants: []string{"tenant-a"},
	})
	_, start := deploymentHandlerWithRuntime(app.System{}, core, iam)
	ctx, stop := context.WithCancel(t.Context())
	start(ctx)
	t.Cleanup(stop)
	return stop
}

func TestAITaskUpgradeAndRetention(t *testing.T) {
	ctx := t.Context()
	handler, pool, root := iamFixture(t)
	// Recreate the previous schema in this fixture's private search path.
	// An old turn has no verified task principal and cannot be backfilled.
	if _, err := pool.Exec(ctx, `DROP VIEW ai_workbench_scopes,ai_team_scopes,ai_task_inbox,ai_task_owners,ai_task_approvals,ai_task_workflows;
		DROP TABLE ai_task_waits,ai_task_turns`); err != nil {
		t.Fatal(err)
	}
	var legacy int64
	if err := pool.QueryRow(ctx, `INSERT INTO ai_runs (tenant_id,account_id,session_id,agent,model,instruction_version,question,trace_id,status)
		VALUES ('tenant-a',$1,'legacy-session','workspace','fixture','v1','old question','legacy-trace','completed') RETURNING id`,
		root.ID).Scan(&legacy); err != nil {
		t.Fatal(err)
	}
	upgrade := func() {
		t.Helper()
		if created, err := database.Initialize(ctx, pool.Config().ConnString(), database.Options{SkipAdministrator: true}); err != nil || created {
			t.Fatalf("upgrade created=%v err=%v", created, err)
		}
	}
	upgrade()
	owner := loginTenantIAM(t, handler, root.Username, "tenant-a")
	failedTaskAction(t, owner.invoke(t, "ai.task.get", map[string]any{"runId": legacy}, true), "not_found")
	_ = loginTenantIAM(t, handler, root.Username, "tenant-a")
	devices := decodeData[struct{ Items []map[string]any }](t, owner.invoke(t, "identity.session.list", map[string]any{}, true)).Items
	if len(devices) != 2 {
		t.Fatal("expected two devices")
	}
	taskTestModel(t, owner, 0, devices[1]["id"].(string), 0, &atomic.Int32{})
	card := startTestTask(t, owner, "upgrade", "让我本人退出另一台设备")
	upgrade()
	restored := taskTestGet(t, owner, card.RunID)
	if restored.Status != "waiting" || restored.Revision != card.Revision || len(restored.Items) != 1 ||
		restored.Items[0].Ref != card.Items[0].Ref || restored.Items[0].ExpiresAt != card.Items[0].ExpiresAt || !restored.Items[0].CanAct {
		t.Fatal("repeat upgrade altered the outstanding handoff")
	}
	var source string
	if err := pool.QueryRow(ctx, `SELECT source_invocation FROM ai_task_waits WHERE tenant_id='tenant-a' AND run_id=$1`, card.RunID).Scan(&source); err != nil {
		t.Fatal(err)
	}
	// Simulate deletion of the source run and its own events. Neither task
	// table is explicitly cleared, and the Gateway keeps its audit receipt.
	if _, err := pool.Exec(ctx, `DELETE FROM ai_run_events WHERE tenant_id='tenant-a' AND run_id=$1`, card.RunID); err != nil {
		t.Fatal(err)
	}
	if tag, err := pool.Exec(ctx, `DELETE FROM ai_runs WHERE tenant_id='tenant-a' AND id=$1`, card.RunID); err != nil || tag.RowsAffected() != 1 {
		t.Fatal("source cleanup", tag, err)
	}
	var valid bool
	if err := pool.QueryRow(ctx, `SELECT
		NOT EXISTS (SELECT 1 FROM ai_task_turns WHERE tenant_id='tenant-a' AND run_id IN ($1,$2))
		AND NOT EXISTS (SELECT 1 FROM ai_task_waits WHERE tenant_id='tenant-a' AND run_id=$2)
		AND EXISTS (SELECT 1 FROM ai_runs WHERE tenant_id='tenant-a' AND id=$1 AND status='completed' AND question='old question')
		AND EXISTS (SELECT 1 FROM cap_invocations WHERE tenant_id='tenant-a' AND invocation_id=$3 AND status='succeeded')`,
		legacy, card.RunID, source).Scan(&valid); err != nil || !valid {
		t.Fatal("unexpected task or audit retention", err)
	}
}

func TestAITaskSelectionAndBackgroundResume(t *testing.T) {
	handler, pool, _ := iamFixture(t)
	owner := loginTenantIAM(t, handler, "root-admin", "tenant-a")
	one, two := taskAccount(t, owner, "handpick-one"), taskAccount(t, owner, "handpick-two")
	project := createProjectFixture(t, owner, map[string]any{"name": "Handoff", "code": "PICK"}, "project-pick")
	projectID := int64(project.Data.(map[string]any)["id"].(float64))
	var continued atomic.Int32
	taskTestModel(t, owner, projectID, "", 0, &continued)
	card := startTestTask(t, owner, "selection", "把同名 handpick 同事加入项目，先让我选择。")
	if len(card.Items[0].Choices) != 2 {
		t.Fatalf("expected current choices: %+v", card)
	}
	if _, err := identity.Bootstrap(t.Context(), pool, "tenant-b", "other-admin", "TestOnly!2026Secure"); err != nil {
		t.Fatal(err)
	}
	other := loginTenantIAM(t, handler, "other-admin", "tenant-b")
	failedTaskAction(t, other.invoke(t, "ai.task.get", map[string]any{"runId": card.RunID}, true), "not_found")
	failedTaskAction(t, chooseTestTask(t, other, card, two), "not_found")
	failedTaskAction(t, chooseTestTask(t, owner, card, 999999), "invalid")
	checkStatus(t, owner.invoke(t, "ai.task.request", map[string]any{"kind": "clarification", "sourceInvocationId": "invented"}, true), 403)
	mcp := connectMCP(t, handler, owner)
	dir := mcpDirectory(t, t.Context(), mcp)
	if dir["ai_task_get"] == nil || dir["ai_task_list"] == nil || dir["ai_task_request"] != nil || dir["ai_task_choose"] != nil || dir["ai_task_cancel"] != nil {
		t.Fatal("MCP handoff boundary")
	}
	result := remoteCall(t, t.Context(), mcp, "ai_task_get", contracts.Input{"runId": card.RunID}, "")
	raw, _ := json.Marshal(result.Data)
	if result.Status != "succeeded" || !strings.Contains(string(raw), `"status":"waiting"`) {
		t.Fatalf("MCP progress unavailable %s", result.Status)
	}
	for _, key := range []string{card.Items[0].Ref, "handpick", "sessionId", "choiceId", "resourceRef", `"canAct":true`, `"canCancel":true`} {
		if strings.Contains(string(raw), key) {
			t.Fatal("MCP leaked a handoff reference or action", key)
		}
	}
	checkIAMInvocation(t, chooseTestTask(t, owner, card, two))
	failedTaskAction(t, chooseTestTask(t, owner, card, one), "conflict")
	var selected int64
	if err := pool.QueryRow(t.Context(), "SELECT choice_id FROM ai_task_waits WHERE run_id=$1", card.RunID).Scan(&selected); err != nil || selected != two {
		t.Fatal("wrong selected reference", err)
	}
	// Simulate a crash after claiming but before reserving a child.
	if _, err := pool.Exec(t.Context(), "UPDATE ai_task_turns SET attempts=1,lease_until=now()-interval '5 seconds' WHERE run_id=$1", card.RunID); err != nil {
		t.Fatal(err)
	}
	stop := taskTestWorker(t, pool)
	defer stop()
	deadline := time.Now().Add(18 * time.Second)
	for time.Now().Before(deadline) && continued.Load() == 0 {
		time.Sleep(100 * time.Millisecond)
	}
	if continued.Load() != 1 {
		t.Fatalf("closed page was not resumed: %+v", taskTestGet(t, owner, card.RunID))
	}
	next := owner.request(t, "POST", "/api/ai/runs/"+itoa(card.RunID)+"/continue-after-approvals", nil, true)
	checkStatus(t, next, 200)
	child := decodeBody[genai.AIApprovalContinuation](t, next).Run
	if child == nil || child.ID != taskTestGet(t, owner, card.RunID).ChildRunID || continued.Load() != 1 {
		t.Fatal("foreground duplicated background continuation")
	}
	for child.Status == "running" && time.Now().Before(deadline) {
		time.Sleep(100 * time.Millisecond)
		r := owner.request(t, "POST", "/api/ai/runs/"+itoa(card.RunID)+"/continue-after-approvals", nil, true)
		checkStatus(t, r, 200)
		child = decodeBody[genai.AIApprovalContinuation](t, r).Run
		if child == nil {
			t.Fatal("lost the reserved child")
		}
	}
	if child.Status != "completed" || child.Answer != "project.member.add@1.0.0 · succeeded" || continued.Load() != 1 {
		t.Fatal("missing terminal selection receipt", child.Status, child.ErrorCode)
	}
	var chosen, unchosen, actions int
	if err := pool.QueryRow(t.Context(), `SELECT count(*) FILTER (WHERE account_id=$2),count(*) FILTER(WHERE account_id=$3),
     (SELECT count(*) FROM cap_invocations WHERE capability='project.member.add' AND causation_id=$4 AND status='succeeded')
     FROM project_members WHERE project_id=$1`, projectID, two, one, "run:"+itoa(child.ID)).Scan(&chosen, &unchosen, &actions); err != nil || chosen != 1 || unchosen != 0 || actions != 1 {
		t.Fatal("unexpected selection side effects", err)
	}
}

func TestAITaskDeviceProofCancellationAndExpiry(t *testing.T) {
	handler, pool, _ := iamFixture(t)
	owner := loginTenantIAM(t, handler, "root-admin", "tenant-a")
	_ = loginTenantIAM(t, handler, "root-admin", "tenant-a")
	list := func() []map[string]any {
		return decodeData[struct{ Items []map[string]any }](t, owner.invoke(t, "identity.session.list", map[string]any{}, true)).Items
	}
	devices := list()
	if len(devices) != 2 {
		t.Fatal("expected two devices")
	}
	target := devices[1]["id"].(string)
	var continued atomic.Int32
	taskTestModel(t, owner, 0, target, 0, &continued)
	card := startTestTask(t, owner, "device", "让我本人退出另一台设备")
	if card.Items[0].ResourceRef != target {
		t.Fatal("device mismatch")
	}
	signOut := func(card taskTestCard, device string, revision int64) *httptest.ResponseRecorder {
		proof := checkIAMInvocation(t, owner.invoke(t, "identity.session.reauthenticate", map[string]any{"id": device, "password": "TestOnly!2026Secure"}, true))["proof"]
		return owner.invoke(t, "identity.session.revoke", map[string]any{"id": device, "proof": proof,
			"handoffRef": card.Items[0].Ref, "handoffRevision": revision}, true)
	}
	failedTaskAction(t, signOut(card, devices[0]["id"].(string), 1), "conflict")
	failedTaskAction(t, signOut(card, target, 2), "conflict")
	if len(list()) != 2 {
		t.Fatal("wrong resource or stale revision did not roll back")
	}
	cancelled := startTestTask(t, owner, "cancel", "取消退出设备")
	cancel := func(card taskTestCard) *httptest.ResponseRecorder {
		return owner.invoke(t, "ai.task.cancel", map[string]any{"runId": card.RunID, "revision": card.Revision}, true)
	}
	checkIAMInvocation(t, cancel(cancelled))
	failedTaskAction(t, signOut(cancelled, target, 1), "conflict")
	agentCancelled := startTestTask(t, owner, "agent-cancel", "取消退出设备")
	request := owner.request(t, "POST", "/api/ai/runs", map[string]any{
		"sessionId": "cancel-from-agent", "question": fmt.Sprintf("Cancel task %d", agentCancelled.RunID),
	}, true)
	checkStatus(t, request, http.StatusCreated)
	if decodeBody[genai.AIRun](t, request).Answer != "已取消。" || taskTestGet(t, owner, agentCancelled.RunID).Status != "cancelled" {
		t.Fatal("the assistant did not cancel the owner's waiting task")
	}
	failedTaskAction(t, cancel(agentCancelled), "conflict")
	failedTaskAction(t, signOut(agentCancelled, target, 1), "conflict")
	expired := startTestTask(t, owner, "expire", "退出设备但超时")
	if _, err := pool.Exec(t.Context(), "UPDATE ai_task_waits SET expires_at=now()-interval '1 minute' WHERE run_id=$1", expired.RunID); err != nil {
		t.Fatal(err)
	}
	if projected := taskTestGet(t, owner, expired.RunID); projected.Status != "expired" || projected.CanCancel || projected.Items[0].CanAct {
		t.Fatal("expired task still offered actions")
	}
	failedTaskAction(t, cancel(expired), "conflict")
	failedTaskAction(t, signOut(expired, target, 1), "conflict")
	for _, row := range []taskTestCard{expired, cancelled, agentCancelled} {
		reply := owner.request(t, "POST", "/api/ai/runs/"+itoa(row.RunID)+"/continue-after-approvals", nil, true)
		checkStatus(t, reply, 200)
		if decodeBody[genai.AIApprovalContinuation](t, reply).Run != nil || continued.Load() != 0 {
			t.Fatal("stopped task resumed")
		}
	}
	if len(list()) != 2 {
		t.Fatal("stopped task committed a side effect")
	}
	checkIAMInvocation(t, signOut(card, target, 1))
	settled := taskTestGet(t, owner, card.RunID)
	if settled.Items[0].Status != "resolved" || settled.Items[0].ProofID == "" || slices.ContainsFunc(list(), func(r map[string]any) bool { return r["id"] == target }) {
		t.Fatal("missing server proof")
	}
	reply := owner.request(t, "POST", "/api/ai/runs/"+itoa(card.RunID)+"/continue-after-approvals", nil, true)
	checkStatus(t, reply, 200)
	if decodeBody[genai.AIApprovalContinuation](t, reply).Run == nil || continued.Load() != 1 {
		t.Fatal("valid IAM decision did not resume")
	}
}

func failedTaskAction(t *testing.T, r *httptest.ResponseRecorder, code string) {
	t.Helper()
	checkStatus(t, r, 200)
	result := decodeBody[contracts.Result](t, r)
	if result.Status != contracts.StatusFailed || result.ErrorCode != code || len(result.EventIDs) != 0 {
		t.Fatalf("expected failed/%s, got %s/%s", code, result.Status, result.ErrorCode)
	}
}

func TestAITaskAccessReviewChecksOwnerAndResource(t *testing.T) {
	handler, pool, root := iamFixture(t)
	owner := loginTenantIAM(t, handler, "root-admin", "tenant-a")
	taskAccount(t, owner, "review-handpick")
	taskAccount(t, owner, "review-neighbor")
	auditorID := taskAccount(t, owner, "review-other")
	grants := []*genidentity.PermissionGrant{}
	for _, perm := range []string{"assistant:use", "access:manage", "identity.review.list", "identity.review.decide"} {
		grants = append(grants, &genidentity.PermissionGrant{Permission: perm, Effect: "allow", Scope: "ALL"})
	}
	seedTenantRole(t, pool, "tenant-a", "second-reviewer", root.ID, auditorID, grants)
	auditor := loginTenantIAM(t, handler, "review-other", "tenant-a")
	checkIAMInvocation(t, owner.invoke(t, "identity.review.start", map[string]any{}, true))
	queue := checkIAMInvocation(t, owner.invoke(t, "identity.review.list", map[string]any{"status": "pending"}, true))
	ids := map[string]int64{}
	for _, raw := range queue["items"].([]any) {
		row := raw.(map[string]any)
		if row["kind"] == "membership" {
			ids[row["username"].(string)] = int64(row["id"].(float64))
		}
	}
	target, other := ids["review-handpick"], ids["review-neighbor"]
	if target == 0 || other == 0 {
		t.Fatal("missing access review targets")
	}
	var continued atomic.Int32
	taskTestModel(t, owner, 0, "", target, &continued)
	card := startTestTask(t, owner, "review", "请本人复核这个访问申请")
	decide := func(user iamClient, id int64) *httptest.ResponseRecorder {
		return user.invoke(t, "identity.review.decide", map[string]any{"id": id, "decision": "retain", "reason": "required for assigned work",
			"handoffRef": card.Items[0].Ref, "handoffRevision": 1}, true)
	}
	failedTaskAction(t, decide(owner, other), "conflict")
	failedTaskAction(t, decide(auditor, target), "not_found")
	var pending int
	if err := pool.QueryRow(t.Context(), "SELECT count(*) FROM iam_access_reviews WHERE id IN ($1,$2) AND status='pending'", target, other).Scan(&pending); err != nil || pending != 2 {
		t.Fatal("unrelated review committed", err)
	}
	if data := checkIAMInvocation(t, decide(owner, target)); data["status"] != "retained" {
		t.Fatal("access review failed")
	}
	after := taskTestGet(t, owner, card.RunID)
	if after.Items[0].ProofID == "" || after.Items[0].Status != "resolved" {
		t.Fatal("decision not linked")
	}
	if _, err := pool.Exec(t.Context(), "UPDATE ai_task_turns SET portal='unrelated-context' WHERE run_id=$1", card.RunID); err != nil {
		t.Fatal(err)
	}
	failedTaskAction(t, owner.invoke(t, "ai.task.get", map[string]any{"runId": card.RunID}, true), "not_found")
	checkStatus(t, owner.request(t, "GET", "/api/ai/runs/"+itoa(card.RunID), nil, false), 404)
	history := owner.request(t, "GET", "/api/ai/runs?sessionId=review", nil, false)
	checkStatus(t, history, 200)
	if rows := decodeBody[[]genai.AIRun](t, history); len(rows) != 0 {
		t.Fatal("handoff exposed in the wrong context through run history")
	}
	index := owner.request(t, "GET", "/api/ai/conversations", nil, false)
	checkStatus(t, index, 200)
	for _, c := range decodeBody[[]genai.AIConversation](t, index) {
		if c.SessionID == "review" {
			t.Fatal("handoff title exposed in the wrong context")
		}
	}
	checkStatus(t, owner.request(t, "PATCH", "/api/ai/conversations/review", map[string]any{"archived": true}, true), 404)
	checkStatus(t, owner.request(t, "POST", "/api/ai/runs/"+itoa(card.RunID)+"/continue-after-approvals", nil, true), 404)
	stop := taskTestWorker(t, pool)
	defer stop()
	deadline := time.Now().Add(12 * time.Second)
	var status string
	for time.Now().Before(deadline) {
		if err := pool.QueryRow(t.Context(), "SELECT status FROM ai_task_turns WHERE run_id=$1", card.RunID).Scan(&status); err != nil {
			t.Fatal(err)
		}
		if status == "blocked" {
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	if status != "blocked" || continued.Load() != 0 {
		t.Fatal("changed organization context authorized a continuation", status)
	}
}

func TestAITaskWorkerRechecksAuthorityAfterChoice(t *testing.T) {
	handler, pool, admin := iamFixture(t)
	root := loginTenantIAM(t, handler, "root-admin", "tenant-a")
	actor := taskAccount(t, root, "handoff-owner")
	target := taskAccount(t, root, "handpick-first")
	taskAccount(t, root, "handpick-second")
	var grants []*genidentity.PermissionGrant
	for _, permission := range []string{"assistant:use", "project.create", "project.get", "project.member.search", "project.member.add"} {
		grants = append(grants, &genidentity.PermissionGrant{Permission: permission, Effect: "allow", Scope: "ALL"})
	}
	seedTenantRole(t, pool, "tenant-a", "handoff-can-use", admin.ID, actor, grants)
	owner := loginTenantIAM(t, handler, "handoff-owner", "tenant-a")
	project := createProjectFixture(t, owner, map[string]any{"name": "Test revoked", "code": "RECHECK"}, "handoff-recheck")
	id := int64(project.Data.(map[string]any)["id"].(float64))
	var continued atomic.Int32
	taskTestModel(t, root, id, "", 0, &continued)
	card := startTestTask(t, owner, "role-change", "把同名 handpick 同事加入项目。")
	failedTaskAction(t, chooseTestTask(t, root, card, target), "not_found")
	checkIAMInvocation(t, chooseTestTask(t, owner, card, target))
	tag, err := pool.Exec(t.Context(), `UPDATE iam_context_role_grants g SET revoked_at=now() FROM iam_roles r
      WHERE g.tenant_id=r.tenant_id AND g.role_id=r.id AND r.tenant_id='tenant-a' AND r.code='handoff-can-use' AND g.revoked_at IS NULL`)
	if err != nil || tag.RowsAffected() != 1 {
		t.Fatal(err)
	}
	stop := taskTestWorker(t, pool)
	defer stop()
	var status, code string
	var children, members int
	until := time.Now().Add(15 * time.Second)
	for {
		err = pool.QueryRow(t.Context(), `SELECT status,error_code,(SELECT count(*) FROM ai_task_turns WHERE parent_run_id=$1),
          (SELECT count(*) FROM project_members WHERE project_id=$2 AND account_id=$3) FROM ai_task_turns WHERE run_id=$1`, card.RunID, id, target).Scan(&status, &code, &children, &members)
		if err != nil {
			t.Fatal(err)
		}
		if status != "waiting" || time.Now().After(until) {
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	if status != "blocked" || code != "forbidden" || continued.Load() != 0 || children != 0 || members != 0 {
		t.Fatalf("revoked task %s/%s, children=%d members=%d", status, code, children, members)
	}
}
