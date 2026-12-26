//go:build integration

package tests

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	genai "horizon/foundation/gen/ai"
)

func teamModelFixture(t *testing.T, reply func(http.ResponseWriter, taskTestChat, string)) iamClient {
	t.Helper()
	handler, _, admin := iamFixture(t)
	owner := loginTenantIAM(t, handler, admin.Username, "tenant-a")
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req taskTestChat
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil || len(req.Messages) == 0 {
			t.Errorf("invalid chat request: %v", err)
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		var system string
		for _, msg := range req.Messages {
			if msg.Role == "system" {
				system += msg.Content
			}
		}
		reply(w, req, system)
	}))
	t.Cleanup(upstream.Close)
	saveAIConfig(t, owner, 0, map[string]any{"agent.enabled": true, "aiModels.deepseek.baseUrl": upstream.URL + "/v1", "aiModels.deepseek.token": "test-only-token"})
	return owner
}

func publishTeamTestAgent(t *testing.T, owner iamClient, revision int, id string, settings map[string]any) {
	t.Helper()
	in := map[string]any{"baseRevision": revision, "id": id, "instruction": id + "-instruction",
		"modelProfile": "", "tools": []string{"example.record.list@1.0.0"}, "maxIterations": 3}
	for key, value := range settings {
		in[key] = value
	}
	checkSucceeded(t, owner.invoke(t, "ai.config.agent.publish", in, true))
}

func TestTeamDynamicSimpleQuestion(t *testing.T) {
	var calls atomic.Int32
	owner := teamModelFixture(t, func(w http.ResponseWriter, req taskTestChat, system string) {
		calls.Add(1)
		var offered bool
		for _, tool := range req.Tools {
			offered = offered || tool.Function.Name == "delegate_1"
		}
		if !strings.Contains(system, "manager-instruction") || !offered {
			t.Error("expected the manager to have the choice to delegate")
		}
		taskTestReply(t, w, req, "", nil, "42")
	})
	publishTeamTestAgent(t, owner, 1, "researcher", nil)
	publishTeamTestAgent(t, owner, 2, "manager", map[string]any{"collaboration": "dynamic",
		"subAgents": []map[string]string{{"ref": "researcher@1", "description": "Research workspace records."}}})
	result := owner.request(t, http.MethodPost, "/api/ai/runs", map[string]any{
		"sessionId": "team-simple", "question": "What is 6 times 7?", "agentRef": "manager@1"}, true)
	checkStatus(t, result, http.StatusCreated)
	run := decodeBody[genai.AIRun](t, result)
	tree := inspectTeam(t, owner, run.ID)
	if run.Answer != "42" || tree.Status != "completed" || len(tree.Items) != 0 || len(run.Invocations) != 0 || calls.Load() != 1 {
		t.Fatalf("unexpected delegation: calls=%d run=%+v tree=%+v", calls.Load(), run, tree)
	}
}

func TestTeamWorkflowPartialEvidence(t *testing.T) {
	const summary = "Verified the record list"
	const invalid = "Unvalidated claim"
	var evidence atomic.Value
	owner := teamModelFixture(t, func(w http.ResponseWriter, req taskTestChat, system string) {
		last := req.Messages[len(req.Messages)-1]
		switch {
		case strings.Contains(system, "reader-instruction"):
			if last.Role != "tool" {
				taskTestReply(t, w, req, "example.record.list", map[string]any{}, "")
				return
			}
			var receipt struct {
				OK           bool
				InvocationID string
			}
			if json.Unmarshal([]byte(last.Content), &receipt) != nil || !receipt.OK || receipt.InvocationID == "" {
				t.Error("missing successful read receipt")
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			evidence.Store(receipt.InvocationID)
			taskTestReply(t, w, req, "", nil, fmt.Sprintf(`{"summary":%q,"evidenceRefs":[%q],"limitations":["sample only"]}`, summary, receipt.InvocationID))
		case strings.Contains(system, "malformed-instruction"):
			// Missing the required limitations array.
			taskTestReply(t, w, req, "", nil, fmt.Sprintf(`{"summary":%q,"evidenceRefs":[]}`, invalid))
		case strings.Contains(system, "manager-instruction"):
			id, ok := evidence.Load().(string)
			if !ok || !strings.Contains(last.Content, id) || !strings.Contains(last.Content, summary) ||
				!strings.Contains(last.Content, "sample only") || strings.Contains(last.Content, invalid) ||
				!strings.Contains(last.Content, "dependency_failed") || !strings.Contains(last.Content, "invalid") {
				t.Errorf("wrong evidence supplied for synthesis: %s", last.Content)
			}
			taskTestReply(t, w, req, "", nil, "Partial result: "+summary)
		default:
			t.Error("a blocked successor or unexpected model ran")
			w.WriteHeader(http.StatusBadRequest)
		}
	})
	for i, id := range []string{"reader", "malformed", "dependent"} {
		publishTeamTestAgent(t, owner, i+1, id, nil)
	}
	publishTeamTestAgent(t, owner, 4, "manager", map[string]any{"collaboration": "workflow",
		"subAgents": []map[string]any{
			{"ref": "reader@1", "description": "Check the record list."},
			{"ref": "malformed@1", "description": "Review the question independently."},
			{"ref": "dependent@1", "description": "Check the review.", "dependsOn": []string{"malformed@1"}},
		}})
	result := owner.request(t, http.MethodPost, "/api/ai/runs", map[string]any{
		"sessionId": "team-partial", "question": "Review the records.", "agentRef": "manager@1"}, true)
	checkStatus(t, result, http.StatusCreated)
	run := decodeBody[genai.AIRun](t, result)
	tree := inspectTeam(t, owner, run.ID)
	if tree.Status != "completed" || len(tree.Items) != 3 || run.Answer != "Partial result: "+summary ||
		len(run.Invocations) != 1 || run.Invocations[0].InvocationID != evidence.Load() || run.Invocations[0].Capability != "example.record.list" {
		t.Fatalf("partial results were not preserved: run=%+v tree=%+v", run, tree)
	}
	want := map[string]string{"reader@1": "", "malformed@1": "invalid", "dependent@1": "dependency_failed"}
	for _, b := range tree.Items {
		if code, exists := want[b.AgentRef]; !exists || code != b.ErrorCode || b.CanCancel {
			t.Fatalf("unexpected branch: %+v", b)
		}
		delete(want, b.AgentRef)
		if b.AgentRef == "reader@1" {
			if b.Status != "completed" || b.ToolCalls != 1 || b.Summary != summary || b.EvidenceCount != 1 || !slices.Equal(b.Limitations, []string{"sample only"}) {
				t.Fatalf("lost successful evidence: %+v", b)
			}
		} else if b.Status != "failed" || b.ToolCalls != 0 || b.Summary != "" {
			t.Fatalf("invalid or skipped report surfaced: %+v", b)
		}
		if b.AgentRef == "dependent@1" && !slices.Equal(b.DependsOn, []string{"malformed@1"}) {
			t.Fatalf("missing dependency: %+v", b)
		}
	}
}

func TestTeamTokenBudget(t *testing.T) {
	var managers, specialists atomic.Int32
	owner := teamModelFixture(t, func(w http.ResponseWriter, req taskTestChat, system string) {
		var message string
		var prompt, completion int
		switch {
		case strings.Contains(system, "analyst-instruction"):
			specialists.Add(1)
			message = `{"summary":"checked","evidenceRefs":[],"limitations":[]}`
			prompt, completion = 5, 2
		case strings.Contains(system, "manager-instruction"):
			managers.Add(1)
			message = "Final answer"
			prompt, completion = 8, 3
		default:
			t.Error("unknown budgeted model")
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprintf(w, `{"id":"metered","object":"chat.completion","choices":[{"index":0,"finish_reason":"stop","message":{"role":"assistant","content":%q}}],"usage":{"prompt_tokens":%d,"completion_tokens":%d,"total_tokens":%d}}`, message, prompt, completion, prompt+completion)
	})
	publishTeamTestAgent(t, owner, 1, "analyst", nil)
	managerVersion := 0
	for _, tc := range []struct {
		name         string
		budget       int
		wantManagers int32
	}{
		{"exact-total", 18, 1},
		{"over-combined", 17, 1},
		{"exhausted-before-synthesis", 7, 0},
		{"over-specialist", 6, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			managers.Store(0)
			specialists.Store(0)
			managerVersion++
			publishTeamTestAgent(t, owner, managerVersion+1, "manager", map[string]any{"collaboration": "workflow", "tokenBudget": tc.budget,
				"subAgents": []map[string]string{{"ref": "analyst@1", "description": "Analyze this question."}}})
			result := owner.request(t, http.MethodPost, "/api/ai/runs", map[string]any{
				"sessionId": tc.name, "question": "Summarize the evidence.", "agentRef": fmt.Sprintf("manager@%d", managerVersion)}, true)
			if specialists.Load() != 1 || managers.Load() != tc.wantManagers {
				t.Fatalf("unexpected requests: specialist=%d manager=%d response=%s", specialists.Load(), managers.Load(), result.Body)
			}
			if tc.budget == 18 {
				checkStatus(t, result, http.StatusCreated)
				run := decodeBody[genai.AIRun](t, result)
				if run.Status != "completed" || run.Answer != "Final answer" || run.PromptTokens != 8 || run.CompletionTokens != 3 {
					t.Fatalf("manager usage or answer mismatch: %+v", run)
				}
				response := owner.invoke(t, "ai.team.get", map[string]any{"runId": run.ID}, true)
				checkSucceeded(t, response)
				tree := decodeData[struct {
					Items []struct{ PromptTokens, CompletionTokens int }
				}](t, response)
				if len(tree.Items) != 1 || tree.Items[0].PromptTokens != 5 || tree.Items[0].CompletionTokens != 2 {
					t.Fatalf("specialist usage mismatch: %+v", tree)
				}
				return
			}
			const exhausted = "ai_quota_exhausted"
			if result.Code < 400 || decodeBody[genai.IAMProblem](t, result).Code != exhausted {
				t.Fatalf("wrong quota response: HTTP %d %s", result.Code, result.Body)
			}
			reply := owner.request(t, http.MethodGet, "/api/ai/runs?sessionId="+tc.name, nil, false)
			checkStatus(t, reply, http.StatusOK)
			runs := decodeBody[[]genai.AIRun](t, reply)
			if len(runs) != 1 || runs[0].Status != "failed" || runs[0].ErrorCode != exhausted || runs[0].Answer != "" {
				t.Fatalf("over-budget answer published or failure lost: %+v", runs)
			}
			tree := inspectTeam(t, owner, runs[0].ID)
			if tree.Status != "failed" || len(tree.Items) != 1 {
				t.Fatalf("failed run missing from team history: %+v", tree)
			}
			branch := tree.Items[0]
			if branch.PromptTokens != 5 || branch.CompletionTokens != 2 || tree.PromptTokens != 8*int(tc.wantManagers) || tree.CompletionTokens != 3*int(tc.wantManagers) {
				t.Fatalf("lost provider usage for failed request: %+v", tree)
			}
			if tc.budget < 7 {
				if branch.Status != "failed" || branch.ErrorCode != exhausted || branch.Summary != "" {
					t.Fatalf("over-budget report published or failure lost: %+v", branch)
				}
			} else if branch.Status != "completed" || branch.Summary != "checked" {
				t.Fatalf("manager exhaustion discarded a completed report: %+v", branch)
			}
		})
	}
}

func TestTeamTokenBudgetMissingSpecialistUsage(t *testing.T) {
	var managers, specialists atomic.Int32
	owner := teamModelFixture(t, func(w http.ResponseWriter, req taskTestChat, system string) {
		if strings.Contains(system, "analyst-instruction") {
			specialists.Add(1)
			taskTestReply(t, w, req, "", nil, `{"summary":"unchecked","evidenceRefs":[],"limitations":[]}`)
			return
		}
		managers.Add(1)
		w.Header().Set("Content-Type", "application/json")
		if strings.Contains(system, "dynamic-instruction") && req.Messages[len(req.Messages)-1].Role != "tool" {
			fmt.Fprint(w, `{"id":"delegate","choices":[{"index":0,"finish_reason":"tool_calls","message":{"role":"assistant","tool_calls":[{"id":"check","type":"function","function":{"name":"delegate_1","arguments":"{\"request\":\"Check the facts.\"}"}}]}}],"usage":{"prompt_tokens":8,"completion_tokens":3,"total_tokens":11}}`)
			return
		}
		fmt.Fprint(w, `{"id":"summary","choices":[{"index":0,"finish_reason":"stop","message":{"role":"assistant","content":"Final answer"}}],"usage":{"prompt_tokens":8,"completion_tokens":3,"total_tokens":11}}`)
	})
	publishTeamTestAgent(t, owner, 1, "analyst", nil)
	for i, tc := range []struct {
		mode         string
		wantManagers int32
	}{{"workflow", 0}, {"dynamic", 1}} {
		mode := tc.mode
		t.Run(mode, func(t *testing.T) {
			managers.Store(0)
			specialists.Store(0)
			publishTeamTestAgent(t, owner, i+2, mode, map[string]any{"collaboration": mode, "tokenBudget": 100,
				"subAgents": []map[string]string{{"ref": "analyst@1", "description": "Check the facts."}}})
			result := owner.request(t, http.MethodPost, "/api/ai/runs", map[string]any{
				"sessionId": mode, "question": "Check the facts.", "agentRef": mode + "@1"}, true)
			// Only dynamic delegation needs an initial manager call. Neither
			// mode may synthesize a response after losing the shared meter.
			if specialists.Load() != 1 || managers.Load() != tc.wantManagers || result.Code < 400 || decodeBody[genai.IAMProblem](t, result).Code != "unavailable" {
				t.Fatalf("unmetered specialist did not stop team: specialists=%d managers=%d response=%s", specialists.Load(), managers.Load(), result.Body)
			}
			reply := owner.request(t, http.MethodGet, "/api/ai/runs?sessionId="+mode, nil, false)
			checkStatus(t, reply, http.StatusOK)
			runs := decodeBody[[]genai.AIRun](t, reply)
			if len(runs) != 1 || runs[0].Status != "failed" || runs[0].Answer != "" || runs[0].ErrorCode != "unavailable" {
				t.Fatalf("missing usage did not fail the root: %+v", runs)
			}
			tree := inspectTeam(t, owner, runs[0].ID)
			if len(tree.Items) != 1 || tree.Items[0].Status != "failed" || tree.Items[0].Summary != "" || tree.Items[0].ErrorCode != "unavailable" {
				t.Fatalf("missing usage did not fail the specialist: %+v", tree)
			}
		})
	}
}
