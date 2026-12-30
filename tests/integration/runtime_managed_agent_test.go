//go:build integration

package tests

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	gencapability "horizon/foundation/gen/capability"
)

func TestRuntimeManagedAgentProjectSceneUsesPublishedBinding(t *testing.T) {
	t.Run("explicit binding", func(t *testing.T) { checkManagedAgentScene(t, false) })
	t.Run("batch", func(t *testing.T) { checkManagedAgentScene(t, true) })
}
func checkManagedAgentScene(t *testing.T, batchScene bool) {
	handler, _, _ := iamFixtureWithTraceDir(t, t.TempDir())
	root := loginTenantIAM(t, handler, "root-admin", "tenant-a")
	call := func(name string, input map[string]any) map[string]any {
		t.Helper()
		reply := root.invoke(t, name, input, true)
		checkSucceeded(t, reply)
		return decodeData[map[string]any](t, reply)
	}
	aiSettings := call("application.runtime.resolve", map[string]any{"applicationId": "ai-settings"})
	published, err := json.Marshal(aiSettings)
	if err != nil || !strings.Contains(string(published), "ai-agent-settings") || !strings.Contains(string(published), "ai-agent-bindings") {
		t.Fatalf("Agent management is missing from the published AI settings page: %v", err)
	}
	const slot = "component:projects.task-blockers"
	const private = "Do not include this task description"
	const inScope = "Waiting on release approval"
	const outOfScope = "Other project private task"
	var otherProject, firstProject float64
	var modelCalls atomic.Int32
	model := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, err := io.ReadAll(io.LimitReader(r.Body, 256*1024))
		if err != nil {
			t.Error(err)
			w.WriteHeader(500)
			return
		}
		request := string(raw)
		if strings.Contains(request, private) || strings.Contains(request, outOfScope) || !strings.Contains(request, "Published version one") || strings.Contains(request, "Unbound version two") {
			t.Errorf("unexpected task context or Agent version: %s", request)
		}
		w.Header().Set("Content-Type", "application/json")
		switch modelCalls.Add(1) {
		case 1:
			var input struct {
				Tools []struct {
					Function struct{ Name string }
				}
			}
			if err := json.Unmarshal(raw, &input); err != nil || len(input.Tools) != 1 || input.Tools[0].Function.Name != "project_task_list" {
				t.Errorf("all eligible mode offered tools outside the component scene: %+v %v", input.Tools, err)
			}
			fmt.Fprintf(w, `{"id":"test","object":"chat.completion","usage":{"prompt_tokens":10,"completion_tokens":7,"total_tokens":17},"choices":[{"index":0,"finish_reason":"tool_calls","message":{"role":"assistant","tool_calls":[{"id":"call_list","type":"function","function":{"name":"project_task_list","arguments":"{\"projectId\":%.0f}"}}]}}]}`, otherProject)
		case 2:
			if !strings.Contains(request, inScope) {
				t.Error("authorized project task missing")
			}
			fmt.Fprint(w, `{"id":"test","object":"chat.completion","usage":{"prompt_tokens":10,"completion_tokens":7,"total_tokens":17},"choices":[{"index":0,"finish_reason":"stop","message":{"role":"assistant","content":"{\"summary\":\"One task is awaiting approval.\"}"}}]}`)
		case 3:
			if !strings.Contains(request, "recordId") || !strings.Contains(request, "Number of overdue tasks") {
				t.Errorf("missing batch context: %s", request)
			}
			fmt.Fprintf(w, `{"id":"batch","object":"chat.completion","choices":[{"index":0,"finish_reason":"tool_calls","message":{"role":"assistant","tool_calls":[{"id":"batch_list","type":"function","function":{"name":"project_task_list","arguments":"{\"recordId\":%.0f}"}}]}}]}`, firstProject)
		case 4:
			if !strings.Contains(request, inScope) {
				t.Error("batch tool did not fetch selected project")
			}
			fmt.Fprintf(w, `{"id":"batch","object":"chat.completion","choices":[{"index":0,"finish_reason":"stop","message":{"role":"assistant","content":"{\"results\":[{\"recordId\":%.0f,\"status\":\"insufficient\",\"reason\":\"Missing deadline\"},{\"recordId\":%.0f,\"status\":\"succeeded\",\"summary\":\"Review pending\",\"label\":\"high\"}]}"}}]}`, otherProject, firstProject)
		case 5:
			var custom struct {
				Tools []struct {
					Function struct{ Name string }
				}
			}
			if err := json.Unmarshal(raw, &custom); err != nil || len(custom.Tools) != 1 || custom.Tools[0].Function.Name != "project_task_list" ||
				!strings.Contains(request, "Managed Agent scene") || !strings.Contains(request, "Other project") || !strings.Contains(request, "Project lifecycle status") {
				t.Error("custom column input or tools were not scoped")
			}
			fmt.Fprintf(w, `{"id":"custom","object":"chat.completion","choices":[{"index":0,"finish_reason":"stop","message":{"role":"assistant","content":"{\"results\":[{\"recordId\":%.0f,\"status\":\"succeeded\",\"value\":\"First\"},{\"recordId\":%.0f,\"status\":\"succeeded\",\"value\":\"Other\"}]}"}}]}`, firstProject, otherProject)
		default:
			t.Error("unexpected model turn")
			w.WriteHeader(500)
		}
	}))
	t.Cleanup(model.Close)

	if !batchScene {
		installation := call("application.runtime.installation.get", map[string]any{"pluginId": "com.horizon.projects"})["installation"].(map[string]any)
		call("application.runtime.installation.upgrade", map[string]any{
			"pluginId": "com.horizon.projects", "version": "2.0.5", "revision": installation["revision"],
		})
	}
	project := createProjectFixture(t, root, map[string]any{"code": "MANAGED-AI", "name": "Managed Agent scene"}, "managed-ai-project").Data.(map[string]any)["id"]
	firstProject = project.(float64)
	otherProject = createProjectFixture(t, root, map[string]any{"code": "OTHER-AI", "name": "Other project"}, "other-ai-project").Data.(map[string]any)["id"].(float64)
	call("project.task.create", map[string]any{"projectId": project, "title": inScope, "description": private})
	call("project.task.create", map[string]any{"projectId": otherProject, "title": outOfScope})
	saveAIConfig(t, root, 0, map[string]any{
		"agent.enabled": true, "aiModels.default": "custom-managed",
		"aiModels.custom-managed.type": "text", "aiModels.custom-managed.displayName": "Managed Agent fixture",
		"aiModels.custom-managed.baseUrl": model.URL, "aiModels.custom-managed.providerId": "fixture",
		"aiModels.custom-managed.model": "fixture", "aiModels.custom-managed.token": "fixture-only-key",
	})
	toolOptions := call("ai.config.read", map[string]any{"toolSearch": map[string]any{"keyword": "project.task.list"}})["agentToolOptions"].([]any)
	if len(toolOptions) != 1 || toolOptions[0].(map[string]any)["name"] != "project.task.list" {
		t.Fatalf("authorized task capability missing from choices: %v", toolOptions)
	}
	writeOptions := call("ai.config.read", map[string]any{"toolSearch": map[string]any{"keyword": "project.task.create"}})["agentToolOptions"].([]any)
	if len(writeOptions) != 1 || writeOptions[0].(map[string]any)["name"] != "project.task.create" || writeOptions[0].(map[string]any)["write"] != true {
		t.Fatalf("authorized write missing from the Agent picker: %v", writeOptions)
	}
	var agentID string
	publish := func(revision int64, instructions string, all bool) {
		t.Helper()
		input := map[string]any{"baseRevision": revision, "name": "Project Blockers", "instruction": instructions,
			"modelProfile": "", "maxIterations": 5, "tools": []string{}, "allTools": all}
		if agentID != "" {
			input["id"] = agentID
		}
		if !all {
			input["tools"] = []string{"project.task.list@1.0.0"}
		}
		call("ai.config.agent.publish", input)
	}
	publish(1, "Published version one", true)
	created := call("ai.config.read", map[string]any{})["agents"].([]any)[0].(map[string]any)
	agentID = created["id"].(string)
	if !strings.HasPrefix(agentID, "agent-") || created["version"] != float64(1) || created["name"] != "Project Blockers" {
		t.Fatalf("Agent ID and name were not saved: %v", created)
	}
	ref := agentID + "@1"
	versions := call("ai.config.read", map[string]any{"agentSearch": map[string]any{"keyword": "no match", "selected": ref}})["agentOptions"].([]any)
	if len(versions) != 1 || versions[0].(map[string]any)["ref"] != ref {
		t.Fatalf("saved selection missing from Agent version options: %v", versions)
	}
	call("ai.config.agent.bind", map[string]any{"baseRevision": 2, "slot": slot, "ref": ref})
	publish(3, "Unbound version two", false)
	stale := decodeBody[gencapability.CapabilityResult](t, root.invoke(t, "ai.config.agent.bind", map[string]any{
		"baseRevision": 3, "slot": slot, "ref": agentID + "@2",
	}, true))
	if stale.Status != "failed" || stale.ErrorCode != "conflict" {
		t.Fatalf("stale binding accepted: %+v", stale)
	}
	config := call("ai.config.read", map[string]any{})
	if bindings := config["agentBindings"].([]any); len(bindings) != 1 || bindings[0].(map[string]any)["ref"] != ref {
		t.Fatalf("publishing changed the live binding: %v", bindings)
	}
	app := call("application.runtime.resolve", map[string]any{"applicationId": "projects"})
	out := call("application.runtime.ai.analyze", map[string]any{
		"runtime": map[string]any{
			"applicationId": "projects", "pageId": "project.detail", "applicationVersion": app["applicationVersion"],
			"definitionDigest": app["definitionDigest"], "metadataVersion": app["metadataVersion"],
			"installationRevision": app["installationRevision"], "catalogRevision": app["catalogRevision"],
		},
		"componentId": "project-ai-analysis", "sceneId": "task-blockers", "recordId": project,
	})
	if out["summary"] != "One task is awaiting approval." || modelCalls.Load() != 2 {
		t.Fatalf("unexpected Agent result: %v, %d model calls", out, modelCalls.Load())
	}
	observations := call("application.runtime.ai.observations.list", map[string]any{"componentKind": "detail"})["items"].([]any)
	if len(observations) != 1 || !strings.HasSuffix(observations[0].(map[string]any)["configurationVersion"].(string), ":"+ref) {
		t.Fatalf("missing bound Agent version in observation: %v", observations)
	}
	now := time.Now().UTC()
	usage := call("ai.usage.summary", map[string]any{
		"from": now.Add(-time.Hour).Format(time.RFC3339Nano), "to": now.Add(time.Hour).Format(time.RFC3339Nano), "zone": "Asia/Shanghai",
		"agent": agentID, "agentVersion": "1", "origin": "component",
	})["current"].(map[string]any)
	if usage["requests"] != float64(2) || usage["runs"] != float64(1) || usage["totalTokens"] != float64(34) {
		t.Fatalf("component requests did not aggregate under the published Agent version: %v", usage)
	}
	usageFilter := map[string]any{
		"from": now.Add(-time.Hour).Format(time.RFC3339Nano), "to": now.Add(time.Hour).Format(time.RFC3339Nano), "zone": "UTC",
		"agent": agentID, "origin": "component", "sort": "sequence",
	}
	requests := call("ai.usage.list", usageFilter)["items"].([]any)
	if len(requests) != 2 {
		t.Fatalf("expected two requests in one component run, got %d", len(requests))
	}
	delete(usageFilter, "sort")
	readTrace := func(item any) map[string]any {
		t.Helper()
		usageFilter["id"] = item.(map[string]any)["id"]
		detail := call("ai.usage.get", usageFilter)
		if detail["traceStatus"] != "available" {
			t.Fatalf("component exchange unavailable: %v", detail["traceStatus"])
		}
		return detail["trace"].(map[string]any)
	}
	first, second := readTrace(requests[0]), readTrace(requests[1])
	firstReply := first["response"].([]any)[0].(map[string]any)
	tool := firstReply["toolCalls"].([]any)[0].(map[string]any)
	if tool["name"] != "project_task_list" || tool["id"] != "call_list" || !strings.Contains(tool["arguments"].(string), "projectId") {
		t.Fatal("the first request must show the tool call")
	}
	received, err := json.Marshal(second)
	if err != nil || !strings.Contains(string(received), "One task is awaiting approval.") || !strings.Contains(string(received), "call_list") ||
		strings.Contains(string(received), inScope) || strings.Contains(string(received), "Published version one") || strings.Contains(string(received), "fixture-only-key") {
		t.Fatal("expected the follow-up response without protected context or tool result")
	}

	if !batchScene {
		return
	}
	input := map[string]any{
		"runtime":     map[string]any{"applicationId": "projects", "pageId": "project.list", "applicationVersion": app["applicationVersion"], "definitionDigest": app["definitionDigest"], "metadataVersion": app["metadataVersion"], "installationRevision": app["installationRevision"], "catalogRevision": app["catalogRevision"]},
		"componentId": "project-list", "sceneId": "aiRisk", "recordIds": []any{project, otherProject},
	}
	unbound := decodeBody[gencapability.CapabilityResult](t, root.invoke(t, "application.runtime.ai.analyze", input, true))
	if unbound.ErrorCode != "ai_agent_unbound" || modelCalls.Load() != 2 {
		t.Fatalf("unexpected unbound run %+v", unbound)
	}
	call("ai.config.agent.bind", map[string]any{"baseRevision": config["revision"], "slot": "component:table-column", "ref": ref})
	batch := call("application.runtime.ai.analyze", input)["results"].([]any)
	if len(batch) != 2 || batch[0].(map[string]any)["recordId"] != otherProject || batch[1].(map[string]any)["tools"] == nil || modelCalls.Load() != 4 {
		t.Fatal(batch, modelCalls.Load())
	}
	runs := call("application.runtime.ai.observations.list", map[string]any{"componentKind": "column"})["items"].([]any)
	if len(runs) != 1 {
		t.Fatalf("expected one batch run: %v", runs)
	}
	id := runs[0].(map[string]any)["invocationId"]
	call("application.runtime.ai.feedback.record", map[string]any{"invocationId": id, "recordId": project, "signal": "rating", "rating": "helpful"})
	forged := decodeBody[gencapability.CapabilityResult](t, root.invoke(t, "application.runtime.ai.feedback.record", map[string]any{"invocationId": id, "recordId": 999999, "signal": "rating", "rating": "helpful"}, true))
	if forged.ErrorCode != "not_found" {
		t.Fatalf("out of scope feedback accepted %+v", forged)
	}
	target := map[string]any{"applicationId": "projects", "pageId": "project.list", "componentId": "project-list", "metadataVersion": app["metadataVersion"]}
	target["revision"] = 0
	target["hidden"] = []string{}
	target["columns"] = []any{map[string]any{"id": "summary", "kind": "ai", "name": "Summary", "output": "text", "prompt": "Compare project names.", "agentRef": ref}}
	call("application.runtime.tableColumns.savePersonal", target)
	delete(target, "hidden")
	delete(target, "columns")
	target["revision"] = 1
	target["columnId"] = "personal/summary"
	target["recordIds"] = []any{project, otherProject}
	results := call("application.runtime.tableColumns.generate", target)["results"].([]any)
	if len(results) != 2 || results[0].(map[string]any)["value"] != "First" || results[1].(map[string]any)["agentRef"] != ref || modelCalls.Load() != 5 {
		t.Fatal(results, modelCalls.Load())
	}
	delete(usageFilter, "id")
	usageFilter["scene"] = "projects/project.list/project-list/personal/summary"
	column := call("ai.usage.list", usageFilter)["items"].([]any)
	if len(column) != 1 {
		t.Fatalf("expected one personal column request, got %d", len(column))
	}
	data, err := json.Marshal(readTrace(column[0]))
	if err != nil || !strings.Contains(string(data), "Managed Agent scene") || !strings.Contains(string(data), "First") {
		t.Fatal("missing personal column input or reply")
	}
}

func bindComponentFixture(t *testing.T, client iamClient, slot string) {
	t.Helper()
	checkIAMInvocation(t, client.invoke(t, "ai.config.agent.publish", map[string]any{
		"baseRevision": 1, "name": "Component test", "instruction": "Use only the component evidence.", "modelProfile": "", "maxIterations": 3, "tools": []string{},
	}, true))
	config := checkIAMInvocation(t, client.invoke(t, "ai.config.read", map[string]any{}, true))
	ref := config["agents"].([]any)[0].(map[string]any)["id"].(string) + "@1"
	checkIAMInvocation(t, client.invoke(t, "ai.config.agent.bind", map[string]any{"baseRevision": config["revision"], "slot": slot, "ref": ref}, true))
}
