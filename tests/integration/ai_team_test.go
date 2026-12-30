//go:build integration

package tests

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"horizon/deployment"
	genai "horizon/foundation/gen/ai"
	genidentity "horizon/foundation/gen/identity"
	"horizon/foundation/system/identity"
)

type teamTree struct {
	PromptTokens, CompletionTokens int
	Status                         string
	Items                          []struct {
		ID                                   int64
		AgentRef, Status, Summary, ErrorCode string
		CanCancel                            bool
		ToolCalls, EvidenceCount             int
		DependsOn, Limitations               []string
		PromptTokens, CompletionTokens       int
	}
}

func inspectTeam(t *testing.T, owner iamClient, run int64) teamTree {
	t.Helper()
	r := owner.invoke(t, "ai.team.get", map[string]any{"runId": run}, true)
	checkSucceeded(t, r)
	return decodeData[teamTree](t, r)
}

type teamExchange struct {
	Agent, Version, RunRef, SessionRef, TraceStatus string
	Trace                                           struct {
		Request  json.RawMessage
		Response []struct {
			Content   string
			ToolCalls []struct{ ID, Name string }
		}
		CapabilityCalls []struct{ Capability, Version, Status, InvocationID, ToolCallID, Output string }
	}
}

func teamExchanges(t *testing.T, owner, observer iamClient, ref, agent string) [2]teamExchange {
	t.Helper()
	now := time.Now().UTC()
	filter := map[string]any{"scope": "own", "runRef": ref, "zone": "UTC", "sort": "sequence",
		"from": now.Add(-time.Hour).Format(time.RFC3339Nano), "to": now.Add(time.Hour).Format(time.RFC3339Nano)}
	type list struct{ Items []struct{ ID string } }
	items := decodeData[list](t, owner.invoke(t, "ai.usage.list", filter, true)).Items
	if len(items) != 2 || len(decodeData[list](t, observer.invoke(t, "ai.usage.list", filter, true)).Items) != 0 {
		t.Fatalf("wrong owner scope for %s: got %d owner requests", ref, len(items))
	}
	delete(filter, "sort")
	var turns [2]teamExchange
	for i, item := range items {
		filter["id"] = item.ID
		failedTaskAction(t, observer.invoke(t, "ai.usage.get", filter, true), "not_found")
		detail := decodeData[teamExchange](t, owner.invoke(t, "ai.usage.get", filter, true))
		if detail.Agent != agent || detail.Version != "1" || detail.RunRef != ref || detail.SessionRef != "test-team" ||
			detail.TraceStatus != "available" || len(detail.Trace.Response) != 1 || detail.Trace.CapabilityCalls == nil {
			t.Fatalf("missing or misattributed exchange %d for %s", i, ref)
		}
		turns[i] = detail
	}
	return turns
}

func TestTeamDelegatesInParallelAndIsolatesHistory(t *testing.T) {
	handler, pool, admin := iamFixtureWithTraceDir(t, t.TempDir())
	owner := loginTenantIAM(t, handler, admin.Username, "tenant-a")
	both := make(chan struct{})
	arrived := make(chan string, 2)
	go func() {
		select {
		case <-arrived:
		case <-t.Context().Done():
			return
		}
		select {
		case <-arrived:
			close(both)
		case <-t.Context().Done():
		}
	}()
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req taskTestChat
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Error(err)
			return
		}
		all := ""
		for _, m := range req.Messages {
			all += m.Content
		}
		if strings.Contains(all, "manager-instructions") {
			if strings.Contains(all, "left-summary") && strings.Contains(all, "right-summary") {
				taskTestReply(t, w, req, "", nil, "Combined evidence.")
				return
			}
			w.Header().Set("Content-Type", "application/json")
			fmt.Fprint(w, `{"id":"call","choices":[{"index":0,"finish_reason":"tool_calls","message":{"role":"assistant","tool_calls":[{"id":"l","type":"function","function":{"name":"delegate_1","arguments":"{\"request\":\"scope-left\"}"}},{"id":"r","type":"function","function":{"name":"delegate_2","arguments":"{\"request\":\"scope-right\"}"}}]}}]}`)
			return
		}
		side, other := "left", "right"
		if strings.Contains(all, "child-right") {
			side, other = other, side
		}
		if strings.Contains(all, "root-only") || strings.Contains(all, "scope-"+other) || !strings.Contains(all, "scope-"+side) {
			t.Errorf("wrong private context for %s", side)
		}
		if len(req.Tools) != 1 || req.Tools[0].Function.Name != "example_record_list" {
			t.Errorf("incorrect scope: %v", req.Tools)
		}
		last := req.Messages[len(req.Messages)-1]
		if last.Role != "tool" {
			arrived <- side
			select {
			case <-both:
			case <-time.After(5 * time.Second):
				t.Error("the two experts did not overlap")
				return
			}
			taskTestReply(t, w, req, "example.record.list", map[string]any{}, "")
			return
		}
		var receipt struct {
			OK           bool
			InvocationID string
		}
		if json.Unmarshal([]byte(last.Content), &receipt) != nil || !receipt.OK || receipt.InvocationID == "" {
			t.Error("missing authorized evidence", last.Content)
		}
		taskTestReply(t, w, req, "", nil, fmt.Sprintf(`{"summary":"%s-summary","evidenceRefs":[%q],"limitations":[]}`, side, receipt.InvocationID))
	}))
	defer upstream.Close()
	saveAIConfig(t, owner, 0, map[string]any{"agent.enabled": true, "aiModels.deepseek.baseUrl": upstream.URL + "/v1", "aiModels.deepseek.token": "test-only-token"})
	for i, side := range []string{"left", "right"} {
		checkSucceeded(t, owner.invoke(t, "ai.config.agent.publish", map[string]any{"baseRevision": i + 1, "id": side, "instruction": "child-" + side,
			"modelProfile": "", "tools": []string{"example.record.list@1.0.0", "identity.account.create@1.0.0"}, "maxIterations": 3}, true))
	}
	checkSucceeded(t, owner.invoke(t, "ai.config.agent.publish", map[string]any{"baseRevision": 3, "id": "manager", "instruction": "manager-instructions",
		"modelProfile": "", "tools": []string{"example.record.list@1.0.0", "identity.account.create@1.0.0"}, "maxIterations": 3, "collaboration": "dynamic",
		"subAgents": []map[string]string{{"ref": "left@1", "description": "Check left"}, {"ref": "right@1", "description": "Check right"}}}, true))
	result := owner.request(t, "POST", "/api/ai/runs", map[string]any{"agentRef": "manager@1", "question": "root-only", "sessionId": "test-team"}, true)
	checkStatus(t, result, http.StatusCreated)
	run := decodeBody[genai.AIRun](t, result)
	if run.Collaboration == nil || *run.Collaboration != "dynamic" || run.Answer != "Combined evidence." {
		t.Fatal(result.Body)
	}
	tree := inspectTeam(t, owner, run.ID)
	if len(tree.Items) != 2 || tree.Items[0].ID == tree.Items[1].ID {
		t.Fatalf("wrong tree %+v", tree)
	}
	observerID := createIAMGovernanceUser(t, owner, "team-usage-reader")
	seedTenantRole(t, pool, "tenant-a", "team-usage-reader", admin.ID, observerID, []*genidentity.PermissionGrant{
		{Permission: "ai.usage.list", Effect: "allow", Scope: "ALL"},
		{Permission: "ai.usage.get", Effect: "allow", Scope: "ALL"},
		{Permission: "assistant:use", Effect: "allow", Scope: "ALL"},
	})
	observer := loginTenantIAM(t, handler, "team-usage-reader", "tenant-a")
	lead := teamExchanges(t, owner, observer, fmt.Sprintf("ai:%d", run.ID), "manager")
	proposals := lead[0].Trace.Response[0].ToolCalls
	if len(proposals) != 2 || proposals[0].Name != "delegate_1" || proposals[1].Name != "delegate_2" ||
		len(lead[0].Trace.CapabilityCalls) != 0 || len(lead[1].Trace.CapabilityCalls) != 0 {
		t.Fatal("delegate proposals must not count as Gateway invocations")
	}
	// Both specialists use the same model tool call ID. Only the actual Gateway
	// invocation ID from that branch may appear in its final evidence.
	seen := map[string]bool{}
	for _, b := range tree.Items {
		if b.Status != "completed" || b.ToolCalls != 1 || b.EvidenceCount != 1 || b.Summary != strings.TrimSuffix(b.AgentRef, "@1")+"-summary" || b.CanCancel {
			t.Fatalf("unexpected specialist result %+v", b)
		}
		side := strings.TrimSuffix(b.AgentRef, "@1")
		turns := teamExchanges(t, owner, observer, fmt.Sprintf("branch:%d", b.ID), side)
		for _, turn := range turns {
			request := string(turn.Trace.Request)
			if !strings.Contains(request, "scope-"+side) || strings.Contains(request, "root-only") ||
				strings.Contains(request, "scope-left") && strings.Contains(request, "scope-right") {
				t.Fatalf("private assignment crossed into the %s exchange", side)
			}
		}
		tools, calls := turns[0].Trace.Response[0].ToolCalls, turns[0].Trace.CapabilityCalls
		if len(tools) != 1 || len(calls) != 1 || len(turns[1].Trace.CapabilityCalls) != 0 {
			t.Fatalf("wrong turn for the %s invocation", side)
		}
		call := calls[0]
		var stored struct {
			OK           bool
			InvocationID string
		}
		var report struct{ EvidenceRefs []string }
		if call.Capability != "example.record.list" || call.Version != "1.0.0" || call.Status != "succeeded" ||
			tools[0].Name != "example_record_list" || call.ToolCallID == "" || call.ToolCallID != tools[0].ID ||
			call.InvocationID == "" || seen[call.InvocationID] || json.Unmarshal([]byte(call.Output), &stored) != nil ||
			!stored.OK || stored.InvocationID != call.InvocationID || json.Unmarshal([]byte(turns[1].Trace.Response[0].Content), &report) != nil ||
			len(report.EvidenceRefs) != 1 || report.EvidenceRefs[0] != call.InvocationID {
			t.Fatalf("wrong Gateway receipt in the %s exchange", side)
		}
		seen[call.InvocationID] = true
		var executed bool
		if err := pool.QueryRow(t.Context(), `SELECT EXISTS (SELECT 1 FROM cap_invocations
			WHERE tenant_id='tenant-a' AND account_id=$1 AND origin='agent' AND invocation_id=$2
			AND capability='example.record.list' AND capability_version='1.0.0' AND status='succeeded')`,
			admin.ID, call.InvocationID).Scan(&executed); err != nil || !executed {
			t.Fatalf("missing audited %s tool execution: %v", side, err)
		}
	}
	if _, err := identity.BootstrapWithTenantProvisioning(t.Context(), pool, "tenant-b", "team-other", "TestOnly!2026Secure", deployment.ProvisionIdentityTenant); err != nil {
		t.Fatal(err)
	}
	foreign := loginTenantIAM(t, handler, "team-other", "tenant-b")
	failedTaskAction(t, foreign.invoke(t, "ai.team.get", map[string]any{"runId": run.ID}, true), "not_found")
	failedTaskAction(t, foreign.invoke(t, "ai.team.cancel", map[string]any{"runId": run.ID, "id": tree.Items[0].ID}, true), "not_found")
	checkStatus(t, owner.request(t, "PATCH", "/api/ai/conversations/test-team", map[string]any{"archived": true}, true), 200)
	checkSucceeded(t, owner.invoke(t, "ai.conversation.delete", map[string]any{"sessionId": "test-team"}, true))
	failedTaskAction(t, owner.invoke(t, "ai.team.get", map[string]any{"runId": run.ID}, true), "not_found")
}

// Published agent identifiers are user supplied. A name collision must never
// let the workflow API read a team's question or bypass job cancellation.
func TestTeamAgentNamedOrchestrationIsNotAWorkflow(t *testing.T) {
	owner, _, _, _ := jobTestFixture(t, func(http.ResponseWriter, *http.Request, taskTestChat) { t.Error("unexpected model call") })
	checkSucceeded(t, owner.invoke(t, "ai.config.agent.publish", map[string]any{
		"baseRevision": 3, "id": "orchestration", "instruction": "Compare sources.", "modelProfile": "",
		"tools": []string{"example.record.list@1.0.0"}, "maxIterations": 3, "collaboration": "workflow",
		"subAgents": []map[string]string{{"ref": "job-specialist@1", "description": "Check sources."}},
	}, true))
	queued := owner.invoke(t, "ai.job.start", map[string]any{"question": "private question", "sessionId": "collision", "agentRef": "orchestration@1"}, true)
	checkSucceeded(t, queued)
	job := getTestJob(t, owner, decodeData[jobReceipt](t, queued).JobID)
	ref := map[string]any{"runId": job.RunID}
	failedTaskAction(t, owner.invoke(t, "orchestration.workflow.get", ref, true), "not_found")
	failedTaskAction(t, owner.invoke(t, "orchestration.workflow.cancel", ref, true), "conflict")
	checkSucceeded(t, owner.invoke(t, "ai.job.cancel", job.change(), true))
}

func TestTeamStreamProjectsOnlyLeaderAnswer(t *testing.T) {
	owner := teamModelFixture(t, func(w http.ResponseWriter, req taskTestChat, system string) {
		if strings.Contains(system, "worker-instruction") {
			w.Header().Set("Content-Type", "application/json")
			fmt.Fprint(w, `{"id":"worker","choices":[{"index":0,"message":{"role":"assistant","content":"{\"summary\":\"internal-findings\",\"evidenceRefs\":[],\"limitations\":[]}"},"finish_reason":"stop"}],"usage":{"prompt_tokens":5,"completion_tokens":2,"total_tokens":7}}`)
			return
		}
		if !strings.Contains(req.Messages[len(req.Messages)-1].Content, "internal-findings") {
			t.Error("leader did not receive the report")
		}
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, `data: {"id":"lead","object":"chat.completion.chunk","choices":[{"index":0,"delta":{"role":"assistant","content":"Summary ready."},"finish_reason":"stop"}]}

data: {"id":"lead","object":"chat.completion.chunk","choices":[],"usage":{"prompt_tokens":8,"completion_tokens":3,"total_tokens":11}}

data: [DONE]

`)
	})
	publishTeamTestAgent(t, owner, 1, "worker", nil)
	publishTeamTestAgent(t, owner, 2, "lead", map[string]any{"tokenBudget": 18, "collaboration": "workflow", "subAgents": []map[string]string{{"ref": "worker@1", "description": "private-scope"}}})
	stream := owner.request(t, "POST", "/api/ai/runs/stream", map[string]any{"agentRef": "lead@1", "question": "Review these items.", "sessionId": "team-stream"}, true)
	checkStatus(t, stream, http.StatusOK)
	body := stream.Body.String()
	for _, expected := range []string{`"kind":"started"`, `"collaboration":"workflow"`, `"kind":"completed"`, "Summary ready."} {
		if !strings.Contains(body, expected) {
			t.Fatalf("missing %q: %s", expected, body)
		}
	}
	for _, private := range []string{"worker-instruction", "private-scope", "internal-findings", "teamModels", "teamAuthority"} {
		if strings.Contains(body, private) {
			t.Errorf("private specialist field %q was streamed", private)
		}
	}
}
