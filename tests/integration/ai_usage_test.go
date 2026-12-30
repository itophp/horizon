//go:build integration

package tests

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"horizon/deployment/database"
	"horizon/foundation/ai/usage"
	gencapability "horizon/foundation/gen/capability"
	ar "horizon/foundation/kernel/applicationruntime"
	"horizon/foundation/kernel/approval"
	"horizon/foundation/kernel/audit"
	"horizon/foundation/kernel/capability/contracts"
	"horizon/foundation/kernel/capability/gateway"
	"horizon/foundation/kernel/capability/registry"
	"horizon/foundation/kernel/eventhub"
	"horizon/foundation/system/governance"
	"horizon/foundation/system/identity"
)

func TestAIModelUsageWorkbenchAndTenantScope(t *testing.T) {
	dir := t.TempDir()
	handler, pool, account := iamFixtureWithTraceDir(t, dir)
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
	if item["agentNameStatus"] != "builtin" || item["agentName"] != nil {
		t.Fatalf("built-in workspace Agent must be identified separately: %+v", item)
	}
	if item["cachedTokens"] != float64(2) || item["usageStatus"] != "reported" || item["agent"] != "workspace_agent" || item["model"] != "fixture-reported" {
		t.Fatal(item)
	}
	if item["trace"] != nil || item["traceStatus"] != nil {
		t.Fatal("list exposed exchange data")
	}
	detail := call(root, "get", map[string]any{"id": item["id"]})
	if detail["id"] != item["id"] || detail["sessionRef"] != "usage-acceptance" || detail["traceStatus"] != "available" {
		t.Fatalf("expected an available owner exchange, got %v", detail["traceStatus"])
	}
	trace, err := json.Marshal(detail["trace"])
	if err != nil || !strings.Contains(string(trace), "Fixture question") || !strings.Contains(string(trace), "fixture reply") || strings.Contains(string(trace), "fixture-only") {
		t.Fatal("missing workbench messages or leaked provider credential")
	}
	files, err := os.ReadDir(dir)
	if err != nil || len(files) != 1 {
		t.Fatalf("expected one model exchange file: %v", err)
	}
	path := filepath.Join(dir, files[0].Name())
	raw, err := os.ReadFile(path)
	if err != nil || !strings.HasPrefix(string(raw), "enc:v1:") || strings.Contains(string(raw), "Fixture question") || strings.Contains(string(raw), "fixture reply") {
		t.Fatal("expected encrypted request and response")
	}
	var persisted bool
	if err := pool.QueryRow(t.Context(), `SELECT EXISTS (
		SELECT 1 FROM cap_invocations WHERE capability = 'ai.usage.get'
		AND (result::text LIKE '%Fixture question%' OR result::text LIKE '%fixture reply%')
	)`).Scan(&persisted); err != nil || persisted {
		t.Fatalf("sensitive exchange in invocation history: %t, err=%v", persisted, err)
	}
	if out := call(root, "breakdown", map[string]any{"group": "run"}); len(out["items"].([]any)) != 1 {
		t.Fatal(out)
	}
	out := call(root, "export", nil)
	if out["rows"] != float64(1) || !strings.Contains(out["csv"].(string), "workspace_agent") || strings.Contains(out["csv"].(string), "Fixture question") || strings.Contains(out["csv"].(string), "fixture reply") {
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

	t.Run("agent sees the exchange of the same account and identity binding", func(t *testing.T) {
		iam := identity.New(pool, false)
		core := governance.New(pool, iam, governance.Options{AITraceDir: dir, EncryptionKey: []byte("01234567890123456789012345678901")})
		catalog := registry.New(usage.Entries(core))
		iam.BindAuthorizationCatalog(catalog)
		principal, err := iam.PrincipalForTask(t.Context(), "tenant-a", account.ID)
		if err != nil {
			t.Fatal(err)
		}
		gw := gateway.New(gateway.Options{
			Registry: catalog, Identity: iam, Pool: pool,
			Approvals: approval.NewStore(pool), Audit: audit.NewStore(pool), Events: eventhub.NewStore(pool),
		})
		result, err := gw.Invoke(identity.WithPrincipal(t.Context(), principal), gateway.Request{
			Name: "ai.usage.get", Version: "1.0.0", Origin: contracts.OriginAgent, Input: filter,
		})
		if err != nil || result.Status != contracts.StatusSucceeded {
			t.Fatalf("agent metadata read failed: %v", err)
		}
		metadata := result.Data.(map[string]any)
		agentTrace, err := json.Marshal(metadata["trace"])
		if err != nil || metadata["id"] != item["id"] || metadata["traceStatus"] != "available" ||
			!strings.Contains(string(agentTrace), "Fixture question") || !strings.Contains(string(agentTrace), "fixture reply") || strings.Contains(string(agentTrace), "fixture-only") {
			t.Fatal("agent trace missing owner data or exposed credentials")
		}
	})
	t.Run("workspace reporting never grants another identity's exchange", func(t *testing.T) {
		var original string
		if err := pool.QueryRow(t.Context(), "SELECT identity_binding_id FROM ai_model_usage WHERE id=$1", item["id"]).Scan(&original); err != nil {
			t.Fatal(err)
		}
		if _, err := pool.Exec(t.Context(), "UPDATE ai_model_usage SET identity_binding_id='different' WHERE id=$1", item["id"]); err != nil {
			t.Fatal(err)
		}
		foreign := call(root, "get", map[string]any{"scope": "workspace", "id": item["id"]})
		if foreign["trace"] != nil || foreign["traceStatus"] != nil || foreign["sessionRef"] != nil {
			t.Fatal("workspace administrator was able to access another identity's conversation")
		}
		if _, err := pool.Exec(t.Context(), "UPDATE ai_model_usage SET identity_binding_id=$2 WHERE id=$1", item["id"], original); err != nil {
			t.Fatal(err)
		}
	})

	delete(filter, "id")
	t.Run("historical names and mixed runs", func(t *testing.T) {
		const id = "usage-support"
		for i, label := range []string{"", "Original support", "Renamed support"} {
			input := map[string]any{
				"baseRevision": i + 1, "id": id, "instruction": "Test only", "modelProfile": "",
				"tools": []string{}, "maxIterations": 1,
			}
			if label != "" {
				input["name"] = label
			}
			checkSucceeded(t, root.invoke(t, "ai.config.agent.publish", input, true))
		}
		const scene = "fixture-agent-attribution"
		_, err := pool.Exec(t.Context(), `
			INSERT INTO ai_model_usage (
				id, tenant_id, account_id, department_id, identity_binding_id, organization_id, portal,
				agent, agent_version, origin, scene, run_ref, session_ref, invocation_id, provider, model,
				model_configuration, started_at, status, input_tokens, output_tokens, total_tokens, agent_source,purpose
			)
			SELECT gen_random_uuid(), tenant_id, account_id, department_id, identity_binding_id, organization_id, portal,
				v.a, v.ver, origin, $2, 'fixture-run', '', invocation_id, provider, model, model_configuration,
				started_at+v.i*interval '1 second', status,10,0,10,v.source,v.purpose
			FROM ai_model_usage CROSS JOIN (VALUES
				(1,'usage-support','2','binding','generation'),
				(2,'usage-support','2','binding','correction'),
				(3,'usage-support','3','manual','generation'),
				(4,'workspace_agent','1.0.0','',''),
				(5,'','','direct','generation'),
				(6,'','','','')
			) AS v(i,a,ver,source,purpose) WHERE id=$1::uuid`, item["id"], scene)
		if err != nil {
			t.Fatal(err)
		}
		run := call(root, "breakdown", map[string]any{"agent": "", "group": "run", "scene": scene})["items"].([]any)[0].(map[string]any)
		if run["agentCount"] != float64(2) || run["versionCount"] != float64(3) || run["directRequests"] != float64(1) || run["unattributedRequests"] != float64(1) || run["runAgent"] != "" || run["runVersion"] != "" || run["requests"] != float64(6) || run["totalTokens"] != float64(60) {
			t.Fatalf("inconsistent mixed run: %+v", run)
		}
		single := call(root, "breakdown", map[string]any{"agent": id, "group": "run", "scene": scene})["items"].([]any)[0].(map[string]any)
		if single["agentCount"] != float64(1) || single["versionCount"] != float64(2) || single["runVersion"] != "" || single["agentNameStatus"] != "multiple" || single["totalTokens"] != float64(30) {
			t.Fatalf("cross-version run: %+v", single)
		}
		rows := call(root, "list", map[string]any{"agent": "", "scene": scene, "sort": "sequence"})["items"].([]any)
		if len(rows) != 6 || rows[0].(map[string]any)["agentName"] != "Original support" || rows[1].(map[string]any)["purpose"] != "correction" || rows[2].(map[string]any)["agentName"] != "Renamed support" || rows[4].(map[string]any)["agentNameStatus"] != "direct" || rows[5].(map[string]any)["agentNameStatus"] != "unrecorded" {
			t.Fatalf("incorrect historical identity: %+v", rows)
		}
		options := call(root, "options", map[string]any{"agent": id, "field": "agent", "keyword": "Original"})["items"].([]any)
		if len(options) != 1 || options[0].(map[string]any)["label"] != "Original support" {
			t.Fatalf("historical Agent options: %+v", options)
		}
		if got := call(other, "options", map[string]any{"agent": id, "field": "agent"})["items"].([]any); len(got) != 0 {
			t.Fatal("another tenant's Agent choice leaked")
		}
		// Insert unnamed and missing versions behind a newer named request.
		// Page size one proves that name filtering runs before LIMIT.
		_, err = pool.Exec(t.Context(), `
			UPDATE ai_model_usage SET agent_version=CASE purpose WHEN 'correction' THEN '1' ELSE '99' END
			WHERE tenant_id='tenant-a' AND scene=$1 AND agent=$2 AND agent_version='2'`, scene, id)
		if err != nil {
			t.Fatal(err)
		}
		input := map[string]any{"agent": "", "scene": scene, "unverifiedOnly": true, "limit": 1}
		first := call(root, "list", input)
		firstRows := first["items"].([]any)
		if len(firstRows) != 1 || firstRows[0].(map[string]any)["version"] != "1" || first["nextCursor"] == nil {
			t.Fatalf("historical filter first page: %+v", first)
		}
		input["cursor"] = first["nextCursor"]
		last := call(root, "list", input)
		lastRows := last["items"].([]any)
		if len(lastRows) != 1 || lastRows[0].(map[string]any)["version"] != "99" || last["nextCursor"] != nil {
			t.Fatalf("historical filter last page: %+v", last)
		}
	})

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

	checkStatus(t, root.request(t, "PATCH", "/api/ai/conversations/usage-acceptance", map[string]any{"archived": true}, true), 200)
	checkSucceeded(t, root.invoke(t, "ai.conversation.delete", map[string]any{"sessionId": "usage-acceptance"}, true))
	after := call(root, "get", map[string]any{"id": item["id"]})
	if after["traceStatus"] != "missing" || after["trace"] != nil || after["sessionRef"] != nil {
		t.Fatal("deleted conversation is still visible through usage detail")
	}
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
