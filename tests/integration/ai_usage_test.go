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
	ar "horizon/foundation/kernel/applicationruntime"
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
	definition := decodeData[ar.ApplicationV2](t, page)
	if definition.Protocol == nil || len(definition.Protocol.Pages) != 1 || definition.Protocol.Pages[0].Route != "/ai/usage" {
		t.Fatal("active usage application has no reporting page")
	}
	requestsComponent, _ := ar.FindAIComponent(definition.Protocol.Pages[0].Root, "usage-requests")
	if requestsComponent == nil || requestsComponent.Data != "$_requests" {
		t.Fatal("active request list must consume the Runtime request provider")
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
	for action, field := range map[string]string{"get": "id", "options": "field"} {
		response := root.invoke(t, "ai.usage."+action, filter, true)
		checkStatus(t, response, http.StatusBadRequest)
		missing := decodeBody[gencapability.IAMProblem](t, response)
		if missing.Code != "invalid" || missing.Issue == nil || missing.Issue.Reason != "required" || missing.Issue.Field == nil || *missing.Issue.Field != "input."+field {
			t.Fatalf("missing %s in %s: %s", field, action, response.Body)
		}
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

	t.Run("cache aggregation", func(t *testing.T) {
		const scene = "fixture-cache-aggregation"
		for _, sample := range []struct {
			day           string
			input, cached any
		}{
			{"2026-01-01", 8, 6},
			{"2026-01-03", 13, 2},
			{"2026-01-03", 9, 7},
			{"2026-01-04", 2, 0},
			{"2026-01-05", 0, 0},
			{"2026-01-06", 4, 6},
			{"2026-01-06", 9, nil},
			{"2026-01-06", nil, 3},
		} {
			result, err := pool.Exec(t.Context(), `
				INSERT INTO ai_model_usage (
					id, tenant_id, account_id, department_id, identity_binding_id, organization_id, portal,
					agent, agent_version, origin, scene, run_ref, session_ref, invocation_id, provider, model,
					model_configuration, started_at, status, input_tokens, output_tokens, total_tokens, cached_tokens
				)
				SELECT gen_random_uuid(), tenant_id, account_id, department_id, identity_binding_id, organization_id, portal,
					agent, agent_version, origin, $2, gen_random_uuid()::text, session_ref, invocation_id, provider, model,
					model_configuration, $3::timestamptz, status, $4::bigint, 0, $4::bigint, $5::bigint
				FROM ai_model_usage WHERE id = $1::uuid`, item["id"], scene, sample.day+"T12:00:00Z", sample.input, sample.cached)
			if err != nil || result.RowsAffected() != 1 {
				t.Fatalf("seed cache sample %+v: rows=%d, err=%v", sample, result.RowsAffected(), err)
			}
		}
		cacheFilter := map[string]any{"from": "2026-01-03", "to": "2026-01-07", "zone": "UTC", "scene": scene, "agent": "workspace_agent"}
		queryCache := func(client iamClient, action string) map[string]any {
			t.Helper()
			response := client.invoke(t, "ai.usage."+action, cacheFilter, true)
			checkSucceeded(t, response)
			return decodeData[map[string]any](t, response)
		}
		summary := queryCache(root, "summary")
		current := map[string]float64{"cachedTokens": 9, "uncachedTokens": 15, "cacheRate": 0.375, "cacheMeasuredRequests": 4}
		checkUsageCache(t, summary["current"], current)
		checkUsageCache(t, summary["previous"], map[string]float64{"cachedTokens": 6, "uncachedTokens": 2, "cacheRate": 0.75, "cacheMeasuredRequests": 1})
		foreignSummary := queryCache(other, "summary")
		checkUsageCache(t, foreignSummary["current"], map[string]float64{"cacheMeasuredRequests": 0})

		cacheFilter["grain"] = "day"
		series := queryCache(root, "series")["items"].([]any)
		if len(series) != 4 {
			t.Fatalf("expected four daily buckets, got %+v", series)
		}
		checkUsageCache(t, series[0], map[string]float64{"cachedTokens": 9, "uncachedTokens": 13, "cacheRate": 9.0 / 22, "cacheMeasuredRequests": 2})
		checkUsageCache(t, series[1], map[string]float64{"cachedTokens": 0, "uncachedTokens": 2, "cacheRate": 0, "cacheMeasuredRequests": 1})
		checkUsageCache(t, series[2], map[string]float64{"cachedTokens": 0, "uncachedTokens": 0, "cacheMeasuredRequests": 1})
		checkUsageCache(t, series[3], map[string]float64{"cacheMeasuredRequests": 0})
		delete(cacheFilter, "grain")

		cacheFilter["group"] = "agent"
		ranking := queryCache(root, "breakdown")["items"].([]any)
		if len(ranking) != 1 || ranking[0].(map[string]any)["dimension"] != "workspace_agent" {
			t.Fatalf("expected one ranked Agent, got %+v", ranking)
		}
		checkUsageCache(t, ranking[0], current)
	})
}

func checkUsageCache(t *testing.T, value any, want map[string]float64) {
	t.Helper()
	row, ok := value.(map[string]any)
	if !ok {
		t.Fatalf("expected a usage bucket, got %+v", value)
	}
	for _, field := range []string{"cachedTokens", "uncachedTokens", "cacheRate", "cacheMeasuredRequests"} {
		expected, required := want[field]
		if actual, present := row[field]; present != required || present && actual != expected {
			t.Errorf("%s = %v (present=%t), want %v (present=%t) in %+v", field, actual, present, expected, required, row)
		}
	}
}
