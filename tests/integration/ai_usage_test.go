//go:build integration

package tests

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"horizon/deployment/database"
	gencapability "horizon/foundation/gen/capability"
	"horizon/foundation/system/identity"
)

func TestAIModelUsageWorkbenchAndTenantScope(t *testing.T) {
	handler, pool, _ := iamFixture(t)
	// The fixture owns a disposable schema. Simulate a workspace created before metering.
	if _, err := pool.Exec(t.Context(), "DROP TABLE ai_model_usage"); err != nil {
		t.Fatal(err)
	}
	if created, err := database.Initialize(t.Context(), pool.Config().ConnString(), database.Options{}); err != nil || created {
		t.Fatalf("upgrade of existing workspace: created=%t, err=%v", created, err)
	}
	root := loginTenantIAM(t, handler, "root-admin", "tenant-a")
	if _, err := identity.Bootstrap(t.Context(), pool, "tenant-b", "other-admin", "TestOnly!2026Secure"); err != nil {
		t.Fatal(err)
	}
	other := loginTenantIAM(t, handler, "other-admin", "tenant-b")
	page := root.invoke(t, "application.runtime.resolve", map[string]any{"applicationId": "ai-usage"}, true)
	checkSucceeded(t, page)
	if !strings.Contains(page.Body.String(), "ai-usage-dashboard") {
		t.Fatal("AI usage Runtime page is not active")
	}
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, `{"id":"usage-test","object":"chat.completion","model":"fixture-reported","choices":[{"index":0,"finish_reason":"stop","message":{"role":"assistant","content":"fixture reply"}}],"usage":{"prompt_tokens":13,"completion_tokens":5,"total_tokens":18,"prompt_tokens_details":{"cached_tokens":2}}}`)
	}))
	defer upstream.Close()
	saveAIConfig(t, root, 0, map[string]any{"agent.enabled": true, "aiModels.deepseek.baseUrl": upstream.URL, "aiModels.deepseek.token": "fixture-only"})
	reply := root.request(t, http.MethodPost, "/api/ai/runs", map[string]any{"question": "Fixture question", "sessionId": "usage-acceptance"}, true)
	checkStatus(t, reply, http.StatusCreated)
	now := time.Now().UTC()
	filter := map[string]any{"from": now.Add(-time.Hour).Format(time.RFC3339Nano), "to": now.Add(time.Hour).Format(time.RFC3339Nano), "zone": "Asia/Shanghai", "agent": "workspace_agent"}
	call := func(client iamClient, action string, extra map[string]any) map[string]any {
		t.Helper()
		input := map[string]any{}
		for k, v := range filter {
			input[k] = v
		}
		for k, v := range extra {
			input[k] = v
		}
		response := client.invoke(t, "ai.usage."+action, input, true)
		checkSucceeded(t, response)
		return decodeData[map[string]any](t, response)
	}
	summary := call(root, "summary", nil)
	current := summary["current"].(map[string]any)
	if current["totalTokens"] != float64(18) || current["requests"] != float64(1) || current["runs"] != float64(1) || current["reported"] != float64(1) {
		t.Fatalf("wrong workbench usage: %+v", current)
	}
	for _, grain := range []string{"hour", "day", "week", "month"} {
		points := call(root, "series", map[string]any{"grain": grain})["items"].([]any)
		sum := float64(0)
		for _, row := range points {
			sum += row.(map[string]any)["totalTokens"].(float64)
		}
		if sum != 18 {
			t.Fatalf("%s total: %v", grain, points)
		}
	}
	options := call(root, "options", map[string]any{"field": "account", "keyword": "root"})["items"].([]any)
	if len(options) != 1 || options[0].(map[string]any)["label"] != "root-admin" {
		t.Fatal(options)
	}
	requests := call(root, "list", map[string]any{"limit": 1, "sort": "tokens"})["items"].([]any)
	if len(requests) != 1 {
		t.Fatalf("requests: %v", requests)
	}
	item := requests[0].(map[string]any)
	if item["cachedTokens"] != float64(2) || item["usageStatus"] != "reported" || item["agent"] != "workspace_agent" || item["model"] != "fixture-reported" {
		t.Fatal(item)
	}
	if out := call(root, "get", map[string]any{"id": item["id"]}); out["id"] != item["id"] || out["sessionRef"] != "usage-acceptance" {
		t.Fatal(out)
	}
	if out := call(root, "breakdown", map[string]any{"group": "run"}); len(out["items"].([]any)) != 1 {
		t.Fatal(out)
	}
	out := call(root, "export", nil)
	if out["rows"] != float64(1) || !strings.Contains(out["csv"].(string), "workspace_agent") {
		t.Fatal(out)
	}
	foreign := call(other, "summary", nil)["current"].(map[string]any)
	if foreign["requests"] != float64(0) {
		t.Fatal(foreign)
	}
	filter["id"] = item["id"]
	denied := decodeBody[gencapability.CapabilityResult](t, other.invoke(t, "ai.usage.get", filter, true))
	if denied.Status != "failed" || denied.ErrorCode != "not_found" {
		t.Fatalf("foreign request lookup: %+v", denied)
	}
}
