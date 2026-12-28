//go:build integration

package tests

import (
	"encoding/json"
	"fmt"
	"horizon/foundation/system/memory"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	genai "horizon/foundation/gen/ai"
	gencapability "horizon/foundation/gen/capability"
)

func TestMemoryRecallInteractiveAgents(t *testing.T) {
	handler, pool, admin := iamFixture(t)
	departmentID := assignNotificationDepartment(t, pool, admin.ID)
	owner := loginTenantIAM(t, handler, admin.Username, "tenant-a")
	var stage atomic.Int32
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Messages []struct{ Role, Content string }
			Tools    []struct{ Function struct{ Name string } }
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Error(err)
			return
		}
		var system string
		for _, message := range req.Messages {
			if message.Role == "system" {
				system += message.Content
			}
		}
		for _, tool := range req.Tools {
			if strings.HasPrefix(tool.Function.Name, "memory_item_") {
				t.Error("raw memory tool exposed")
			}
		}
		step := stage.Load()
		if strings.Contains(system, "按项目分组") != (step == 1 || step == 3) || strings.Contains(system, "金额保留两位小数") != (step == 0) || strings.Contains(system, "金额按整数") != (step == 1) || strings.Contains(system, "按自然月汇总") != (step > 0 && step < 4) || strings.Contains(system, "统一核对季度") != (step < 2) || strings.Contains(system, "其他部门") || strings.Contains(system, "未经确认") || strings.Contains(system, "不相关材料") {
			t.Error("prompt must include only relevant, confirmed notes")
		}
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, `{"id":"test","choices":[{"index":0,"message":{"role":"assistant","content":"OK"},"finish_reason":"stop"}]}`)
	}))
	defer upstream.Close()
	saveAIConfig(t, owner, 0, map[string]any{"assistant.enabled": true, "agent.enabled": true, "aiModels.deepseek.baseUrl": upstream.URL + "/v1", "aiModels.deepseek.token": "test-only-token"})
	create := func(title, summary string, confirmed bool) *httptest.ResponseRecorder {
		return owner.invoke(t, "memory.item.create", map[string]any{"partition": "agent", "memoryType": "rule", "title": title, "summary": summary, "confirmed": confirmed}, true)
	}
	checkSucceeded(t, owner.invoke(t, "memory.group.create", map[string]any{"scopeType": "department", "scopeId": departmentID, "partition": "business", "memoryType": "note", "title": "报表", "summary": "统一核对季度", "confirmed": true}, true))
	var otherDept int64
	if err := pool.QueryRow(t.Context(), "INSERT INTO identity_departments(tenant_id,organization_id,name,code,status) SELECT tenant_id,organization_id,'Other','MEM-OTHER','active' FROM identity_departments WHERE tenant_id='tenant-a' AND id=$1 RETURNING id", departmentID).Scan(&otherDept); err != nil {
		t.Fatal(err)
	}
	checkSucceeded(t, owner.invoke(t, "memory.group.create", map[string]any{"scopeType": "department", "scopeId": otherDept, "partition": "business", "memoryType": "note", "title": "报表", "summary": "其他部门", "confirmed": true}, true))
	project := createProjectFixture(t, owner, map[string]any{"code": "RECALL", "name": "Memory test project"}, "recall-project")
	projectID := project.Data.(map[string]any)["id"]
	checkSucceeded(t, owner.invoke(t, "memory.project.create", map[string]any{"projectId": projectID, "partition": "business", "memoryType": "rule", "title": "报表", "summary": "按项目分组", "confirmed": true}, true))
	checkSucceeded(t, create("报表", "未经确认", false))
	checkSucceeded(t, create("办公", "不相关材料", true))
	created := create("报表", "金额保留两位小数", true)
	checkSucceeded(t, created)
	duplicate := create("重复", "金额 保留两位小数", true)
	if duplicate.Code == 200 && decodeBody[gencapability.CapabilityResult](t, duplicate).Status == "succeeded" {
		t.Fatal("duplicate confirmation accepted")
	}
	input := map[string]any{"question": "生成报表", "sessionId": "recall"}
	response := owner.request(t, "POST", "/api/ai/runs", input, true)
	checkStatus(t, response, 201)
	run := decodeBody[genai.AIRun](t, response)
	hit := false
	for _, call := range run.Invocations {
		if call.Capability == "memory.item.list" {
			t.Fatal("candidate scan appeared as a business tool call")
		}
		if call.Capability == "memory.item.get" && call.Origin == "agent" && call.Status == "succeeded" && call.Input.(map[string]any)["id"] != nil {
			hit = true
		}
	}
	if !hit || strings.Contains(response.Body.String(), "金额保留") {
		t.Fatalf("incorrect recall trace: %s", response.Body.String())
	}
	var scanned bool
	if err := pool.QueryRow(t.Context(), `SELECT EXISTS (SELECT 1 FROM cap_invocations
		WHERE tenant_id='tenant-a' AND account_id=$1 AND capability='memory.item.list'
		AND causation_id=$2 AND correlation_id=$3 AND status='succeeded')`, admin.ID,
		fmt.Sprintf("run:%d:memory", run.ID), "memory-search:"+run.CorrelationID).Scan(&scanned); err != nil || !scanned {
		t.Fatalf("missing candidate scan audit: %v", err)
	}
	input["sessionId"] = "recall-embedded"
	checkStatus(t, owner.request(t, "POST", "/api/assistant/agent", input, true), 200)
	// Link an explicitly confirmed suggestion to the originating run.
	if err := memory.NewConsumer(pool).Once(t.Context()); err != nil {
		t.Fatal(err)
	}
	source := fmt.Sprintf("run:%d:completed", run.ID)
	candidate := owner.invoke(t, "memory.item.create", map[string]any{"partition": "agent", "memoryType": "preference", "title": "报表", "summary": "按自然月汇总", "confirmed": true, "sourceEventId": source}, true)
	checkSucceeded(t, candidate)
	candidateID := decodeBody[gencapability.CapabilityResult](t, candidate).Data.(map[string]any)["id"]
	sources := owner.invoke(t, "memory.item.sources", map[string]any{"id": candidateID}, true)
	checkSucceeded(t, sources)
	if !strings.Contains(sources.Body.String(), source) {
		t.Fatal("confirmed suggestion is missing the authorized source")
	}
	id := decodeBody[gencapability.CapabilityResult](t, created).Data.(map[string]any)["id"]
	checkSucceeded(t, owner.invoke(t, "memory.item.correct", map[string]any{"id": id, "version": 1, "title": "报表", "summary": "金额按整数", "confirmed": true}, true))
	stage.Store(1)
	input["sessionId"] = "corrected"
	input["page"] = map[string]any{"entity": "project", "entityId": projectID}
	checkStatus(t, owner.request(t, "POST", "/api/ai/runs", input, true), 201)
	checkSucceeded(t, owner.invoke(t, "memory.item.archive", map[string]any{"id": id, "version": 2}, true))
	if _, err := pool.Exec(t.Context(), "DELETE FROM identity_department_memberships WHERE tenant_id='tenant-a' AND account_id=$1 AND department_id=$2", admin.ID, departmentID); err != nil {
		t.Fatal(err)
	}
	stage.Store(2)
	input["sessionId"] = "archived"
	delete(input, "page")
	checkStatus(t, owner.request(t, "POST", "/api/ai/runs", input, true), 201)
	for i, sources := range [][]string{{"memory"}, {"workspace"}} {
		checkSucceeded(t, owner.invoke(t, "ai.config.agent.publish", map[string]any{
			"baseRevision": i + 1, "id": "recall-profile", "instruction": "Answer the user.", "modelProfile": "", "tools": []string{}, "contextSources": sources, "maxIterations": 3,
		}, true))
		stage.Store(int32(3 + i))
		input["sessionId"] = fmt.Sprintf("published-%d", i)
		input["page"] = map[string]any{"entity": "project", "entityId": projectID}
		input["agentRef"] = fmt.Sprintf("recall-profile@%d", i+1)
		checkStatus(t, owner.request(t, "POST", "/api/ai/runs", input, true), 201)
	}
}
