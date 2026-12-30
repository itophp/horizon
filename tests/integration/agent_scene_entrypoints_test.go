//go:build integration

package tests

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	genai "horizon/foundation/gen/ai"
	genassistant "horizon/foundation/gen/assistant"
)

func TestAgentSceneEntryPoints(t *testing.T) {
	handler, pool, admin := iamFixture(t)
	owner := loginTenantIAM(t, handler, admin.Username, "tenant-a")
	var calls atomic.Int32
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Messages []struct{ Role, Content string }
			Tools    []struct{ Function struct{ Name string } }
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil || len(req.Messages) == 0 {
			t.Error("expected a chat request")
			http.Error(w, "invalid", 400)
			return
		}
		n := calls.Add(1)
		version := "Instruction A"
		if n == 2 || n == 5 || n == 6 {
			version = "Instruction B"
		}
		if n == 7 {
			version = "Restricted assistant"
			read := false
			for _, tool := range req.Tools {
				switch tool.Function.Name {
				case "identity_account_create", "notification_send":
					t.Errorf("workbench-only write available to assistant: %s", tool.Function.Name)
				case "identity_accounts_read":
					read = true
				}
			}
			if !read {
				t.Error("expected an authorized read tool")
			}
		}
		if !strings.Contains(req.Messages[0].Content, version) {
			t.Errorf("request %d did not use %s", n, version)
		}
		w.Header().Set("Content-Type", "application/json")
		if n == 3 {
			fmt.Fprint(w, `{"id":"a","object":"chat.completion","model":"deepseek-flash","choices":[{"index":0,"message":{"role":"assistant","content":"","tool_calls":[{"id":"tool1","type":"function","function":{"name":"webmcp_baseline_page_context","arguments":"{}"}}]},"finish_reason":"tool_calls"}]}`)
			return
		}
		fmt.Fprint(w, `{"id":"b","object":"chat.completion","model":"deepseek-flash","choices":[{"index":0,"message":{"role":"assistant","content":"OK"},"finish_reason":"stop"}]}`)
	}))
	defer upstream.Close()
	saveAIConfig(t, owner, 0, map[string]any{"assistant.enabled": true, "agent.enabled": true, "aiModels.deepseek.baseUrl": upstream.URL + "/v1", "aiModels.deepseek.token": "local-fixture"})
	rev := 1
	change := func(action string, fields map[string]any) {
		fields["baseRevision"] = rev
		checkSucceeded(t, owner.invoke(t, "ai.config.agent."+action, fields, true))
		rev++
	}
	bind := func(slot, ref string) { change("bind", map[string]any{"slot": slot, "ref": ref}) }
	for i, instruction := range []string{"Instruction A", "Instruction B", "Private"} {
		change("publish", map[string]any{"id": "shared", "instruction": instruction, "sceneOnly": i == 2, "modelProfile": "deepseek", "tools": []string{}, "maxIterations": 4})
	}
	bind("workbench:default", "shared@1")
	status := owner.request(t, "GET", "/api/ai/status", nil, false)
	checkStatus(t, status, 200)
	opts := decodeBody[genai.AIStatus](t, status).Agents
	if len(opts) != 1 || opts[0].Ref != "shared@1" || opts[0].IsDefault == nil || !*opts[0].IsDefault {
		t.Fatalf("incorrect default projection: %+v", opts)
	}
	work := func(ref string, useDefault bool, code int) {
		input := map[string]any{"question": "Hello", "useDefault": useDefault}
		if ref != "" {
			input["agentRef"] = ref
		}
		checkStatus(t, owner.request(t, "POST", "/api/ai/runs", input, true), code)
	}
	work("shared@1", true, 201)
	work("shared@3", false, 403)
	bind("workbench:default", "shared@2")
	work("shared@1", true, 409)
	work("", false, 201)
	bind("workbench:default", "")
	work("", false, 422)
	bind("assistant:browser", "shared@1")
	const path = "/api/assistant/agent"
	initial := owner.request(t, "POST", path, map[string]any{"question": "Read page", "sessionId": "pin", "tools": []map[string]any{{"name": "baseline_page_context", "description": "Page", "parameters": map[string]any{"type": "object", "properties": map[string]any{}}}}}, true)
	checkStatus(t, initial, 200)
	pending := decodeBody[genassistant.AssistantAgentReply](t, initial)
	if pending.RunID == nil || pending.ResumeToken == nil || pending.PageCall == nil {
		t.Fatal("missing page interruption")
	}
	bind("assistant:browser", "shared@2")
	resume := map[string]any{"question": "Read page", "sessionId": "pin", "runId": *pending.RunID, "resumeToken": *pending.ResumeToken, "toolCallId": pending.PageCall.ID, "toolResult": `{"route":"/accounts"}`}
	checkStatus(t, owner.request(t, "POST", path, resume, true), 200)
	checkStatus(t, owner.request(t, "POST", path, resume, true), 400)
	checkStatus(t, owner.request(t, "POST", path, map[string]any{"question": "new turn", "sessionId": "next"}, true), 200)
	bind("assistant:chat", "shared@2")
	chat := map[string]any{"messages": []map[string]any{{"role": "user", "content": "Hi"}}}
	checkStatus(t, owner.request(t, "POST", "/api/assistant/chat", chat, true), 200)
	bind("assistant:chat", "")
	checkStatus(t, owner.request(t, "POST", "/api/assistant/chat", chat, true), 422)
	change("publish", map[string]any{"id": "shared", "instruction": "Restricted assistant", "allTools": true, "sceneOnly": true, "modelProfile": "deepseek", "tools": []string{}, "maxIterations": 4})
	bind("assistant:browser", "shared@4")
	// Ask discovery for all three actions. Only the authorized read may be
	// loaded in this scene, even if the model is prompted for the writes.
	checkStatus(t, owner.request(t, "POST", path, map[string]any{"question": "List accounts using identity.accounts.read, create an account and send a notification."}, true), 200)
	var defaults, browser, continued, plain, restricted int
	if err := pool.QueryRow(t.Context(), `SELECT
 count(*) FILTER (WHERE agent_source='default'),
 count(*) FILTER (WHERE origin='browser' AND agent_version='1'),
 count(*) FILTER (WHERE origin='browser' AND purpose='continuation'),
 count(*) FILTER (WHERE origin='assistant' AND agent_source='binding' AND scene='assistant:chat'),
 count(*) FILTER (WHERE origin='assistant' AND agent_version='4' AND scene='assistant:browser')
 FROM ai_model_usage WHERE tenant_id='tenant-a' AND agent='shared'`).Scan(&defaults, &browser, &continued, &plain, &restricted); err != nil {
		t.Fatal(err)
	}
	if defaults != 2 || browser != 2 || continued != 1 || plain != 1 || restricted != 1 || calls.Load() != 7 {
		t.Fatalf("unexpected agent attribution: %d %d %d %d %d calls=%d", defaults, browser, continued, plain, restricted, calls.Load())
	}
}
