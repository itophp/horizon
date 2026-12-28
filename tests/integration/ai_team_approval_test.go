//go:build integration

package tests

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	genai "horizon/foundation/gen/ai"
	gencapability "horizon/foundation/gen/capability"
)

func TestTeamWorkflowWaitsForGatewayApproval(t *testing.T) {
	t.Run("approved", func(t *testing.T) { testTeamApproval(t, true) })
	t.Run("rejected", func(t *testing.T) { testTeamApproval(t, false) })
}

func testTeamApproval(t *testing.T, approve bool) {
	handler, pool, admin := iamFixture(t)
	owner := loginTenantIAM(t, handler, admin.Username, "tenant-a")
	const username = "approved-specialist-account"
	const password = "PrivateWorkflowInput!2026"
	const writerRef = "writer@1"
	const reviewerRef = "reviewer@1"
	var requests, reviews atomic.Int32
	var expectedReceipt atomic.Value
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req taskTestChat
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Error(err)
			w.WriteHeader(400)
			return
		}
		var system, content string
		for _, m := range req.Messages {
			if m.Role == "system" {
				system += m.Content
			}
			content += m.Content
		}
		if strings.Contains(content, password) || strings.Contains(content, "secureSession") {
			t.Error("protected form data reached a model")
		}
		last := req.Messages[len(req.Messages)-1]
		switch {
		case strings.Contains(system, "writer-instruction"):
			if last.Role == "tool" {
				if !strings.Contains(last.Content, "secure_input_pending") {
					t.Error("missing secure form receipt")
				}
				taskTestReply(t, w, req, "", nil, "Awaiting a secure form.")
				return
			}
			requests.Add(1)
			taskTestReply(t, w, req, "identity.account.create", map[string]any{
				"username": username, "fullName": "Specialist Test", "initialStatus": "active",
			}, "")
		case strings.Contains(system, "reviewer-instruction"):
			reviews.Add(1)
			for _, tool := range req.Tools {
				if tool.Function.Name == "identity_account_create" {
					t.Error("reviewer received writer authority")
				}
			}
			receipt, ok := expectedReceipt.Load().(string)
			if !approve || !ok || receipt == "" || !strings.Contains(content, receipt) || !strings.Contains(content, writerRef) || strings.Contains(content, "writer-instruction") {
				t.Error("reviewer received an unauthorized or unrelated dependency")
			}
			taskTestReply(t, w, req, "", nil, `{"summary":"review complete","evidenceRefs":[],"limitations":[]}`)
		case strings.Contains(system, "manager-instruction"):
			message := "Waiting for the owner."
			if strings.Contains(content, "review complete") {
				message = "Reviewed the completed action."
			}
			if strings.Contains(content, `"status":"cancelled"`) {
				message = "The owner rejected the action."
			}
			taskTestReply(t, w, req, "", nil, message)
		default:
			t.Error("unexpected model or unpinned instructions")
			w.WriteHeader(http.StatusBadRequest)
		}
	}))
	defer upstream.Close()
	saveAIConfig(t, owner, 0, map[string]any{"agent.enabled": true, "aiModels.deepseek.baseUrl": upstream.URL + "/v1", "aiModels.deepseek.token": "test-only-token"})
	writeTools := []string{"identity.account.create@1.0.0", "example.record.list@1.0.0"}
	for i, id := range []string{"writer", "reviewer", "manager"} {
		input := map[string]any{"baseRevision": i + 1, "id": id, "instruction": id + "-instruction", "modelProfile": "", "tools": writeTools, "maxIterations": 3}
		if id == "manager" {
			input["collaboration"] = "workflow"
			input["subAgents"] = []map[string]any{
				{"ref": writerRef, "description": "Submit the requested account creation.", "allowWrites": true},
				{"ref": reviewerRef, "description": "Review the previous outcome.", "dependsOn": []string{writerRef}},
			}
		}
		checkSucceeded(t, owner.invoke(t, "ai.config.agent.publish", input, true))
	}
	checkAccount := func(want bool) {
		t.Helper()
		var exists bool
		if err := pool.QueryRow(t.Context(), `SELECT EXISTS(SELECT 1 FROM iam_accounts WHERE tenant_id='tenant-a' AND username=$1)`, username).Scan(&exists); err != nil || exists != want {
			t.Fatalf("account exists=%t want=%t err=%v", exists, want, err)
		}
	}
	result := owner.request(t, "POST", "/api/ai/runs", map[string]any{"sessionId": "team-approval", "question": "Create the account, then review the result.", "agentRef": "manager@1"}, true)
	checkStatus(t, result, http.StatusCreated)
	run := decodeBody[genai.AIRun](t, result)
	if run.Status != "awaiting_approval" || len(run.Invocations) != 1 || run.Invocations[0].Capability != "identity.account.create" ||
		run.Invocations[0].Origin != "agent" || run.Invocations[0].CausationID != "run:"+itoa(run.ID) || requests.Load() != 1 || reviews.Load() != 0 {
		t.Fatalf("unexpected pending run status=%s calls=%d requests=%d reviews=%d", run.Status, len(run.Invocations), requests.Load(), reviews.Load())
	}
	checkAccount(false)
	tree := inspectTeam(t, owner, run.ID)
	if tree.Status != "awaiting_approval" || len(tree.Items) != 2 || tree.Items[0].AgentRef != writerRef || tree.Items[1].AgentRef != reviewerRef ||
		tree.Items[0].Status != "awaiting_approval" || tree.Items[1].Status != "awaiting_approval" ||
		tree.Items[0].ToolCalls != 1 || tree.Items[1].ToolCalls != 0 || !slices.Equal(tree.Items[1].DependsOn, []string{writerRef}) {
		t.Fatalf("missing waiting dependency: %+v", tree)
	}
	resume := func() *genai.AIRun {
		t.Helper()
		reply := owner.request(t, "POST", "/api/ai/runs/"+itoa(run.ID)+"/continue-after-approvals", nil, true)
		checkStatus(t, reply, http.StatusOK)
		if strings.Contains(reply.Body.String(), password) {
			t.Fatal("password visible in continuation")
		}
		return decodeBody[genai.AIApprovalContinuation](t, reply).Run
	}
	if resume() != nil {
		t.Fatal("continuation started before a decision")
	}
	cards := decodeBody[[]gencapability.CapabilityApproval](t, owner.request(t, "GET", "/api/capabilities/approvals", nil, false))
	if len(cards) != 1 || cards[0].InvocationID != run.Invocations[0].InvocationID || !slices.Equal(cards[0].SecureFields, []string{"password"}) {
		t.Fatal("missing original session-bound form")
	}
	expectedReceipt.Store(cards[0].InvocationID)
	// Changing the latest reviewer while a secure form is open must not
	// change which revision handles the downstream review.
	checkSucceeded(t, owner.invoke(t, "ai.config.agent.publish", map[string]any{
		"baseRevision": 4, "id": "reviewer", "instruction": "Use new, unrelated instructions.",
		"modelProfile": "", "tools": []string{"example.record.list@1.0.0"}, "maxIterations": 3,
	}, true))
	path := "/api/capabilities/approvals/" + itoa(cards[0].ID) + "/decisions"
	input := map[string]any{"approve": approve}
	if approve {
		input["secureInput"] = map[string]string{"password": password}
		other := loginTenantIAM(t, handler, admin.Username, "tenant-a")
		checkStatus(t, other.request(t, "POST", path, input, true), http.StatusForbidden)
		checkAccount(false)
	}
	decision := owner.request(t, "POST", path, input, true)
	checkStatus(t, decision, http.StatusOK)
	wantWriter := "completed"
	if approve {
		checkSucceeded(t, decision)
	} else {
		wantWriter = "failed"
		if r := decodeBody[gencapability.CapabilityResult](t, decision); r.Status != "cancelled" || r.ErrorCode != "rejected" {
			t.Fatal("rejection did not cancel the invocation")
		}
	}
	checkAccount(approve)
	child := resume()
	if child == nil || child.Status != "completed" || child.Agent != "manager" || child.InstructionVersion != "1" {
		t.Fatal("expected one settled continuation of the pinned manager")
	}
	if again := resume(); again == nil || again.ID != child.ID {
		t.Fatal("refresh created another continuation")
	}
	settled := inspectTeam(t, owner, run.ID)
	if settled.Status != "completed" || len(settled.Items) != 2 || settled.Items[0].ID != tree.Items[0].ID || settled.Items[0].Status != wantWriter {
		t.Fatalf("writer projection: %+v", settled)
	}
	if approve {
		next := inspectTeam(t, owner, child.ID)
		found := false
		for _, b := range next.Items {
			if b.AgentRef == reviewerRef && b.Status == "completed" && b.Summary == "review complete" {
				found = true
			}
		}
		if reviews.Load() != 1 || child.Answer != "Reviewed the completed action." || !found {
			t.Fatalf("missing resumed downstream result: %+v (review calls %d)", next, reviews.Load())
		}
	} else if reviews.Load() != 0 || settled.Items[1].Status != "failed" || settled.Items[1].ErrorCode != "dependency_failed" {
		t.Fatalf("rejected action did not block dependent reviewer: %+v", settled.Items[1])
	}
	if requests.Load() != 1 {
		t.Fatal("continuation invoked writer twice")
	}
	checkAccount(approve)
	var calls int
	var leaked bool
	if err := pool.QueryRow(t.Context(), `SELECT
		(SELECT count(*) FROM cap_invocations WHERE tenant_id='tenant-a' AND capability='identity.account.create' AND origin='agent'),
		EXISTS (SELECT 1 FROM ai_agent_branches WHERE tenant_id='tenant-a' AND summary LIKE '%'||$1||'%')
		OR EXISTS (SELECT 1 FROM cap_approvals WHERE tenant_id='tenant-a' AND arguments::text LIKE '%'||$1||'%')
		OR EXISTS (SELECT 1 FROM ai_runs WHERE tenant_id='tenant-a' AND (context::text||question||answer) LIKE '%'||$1||'%')
		OR EXISTS (SELECT 1 FROM cap_invocations WHERE tenant_id='tenant-a' AND (input::text||COALESCE(result::text,'')) LIKE '%'||$1||'%')`, password).Scan(&calls, &leaked); err != nil || leaked || calls != 1 {
		t.Fatalf("write calls=%d protected input leaked=%t err=%v", calls, leaked, err)
	}
}
