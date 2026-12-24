//go:build integration

package tests

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"horizon/applications/example"
	"horizon/foundation/ai/harness"
	"horizon/foundation/kernel/approval"
	"horizon/foundation/kernel/audit"
	"horizon/foundation/kernel/capability/contracts"
	"horizon/foundation/kernel/capability/gateway"
	"horizon/foundation/kernel/capability/registry"
	"horizon/foundation/kernel/eventhub"
	runtime "horizon/foundation/kernel/workflow"
	"horizon/foundation/system/governance"
	"horizon/foundation/system/identity"
	orchmodule "horizon/foundation/system/orchestration"
)

func TestWorkflowSceneRebindPreservesAcceptedRunsAndUsage(t *testing.T) {
	dir := t.TempDir()
	handler, pool, account := iamFixtureWithTraceDir(t, dir)
	root := loginTenantIAM(t, handler, "root-admin", "tenant-a")
	call := func(name string, input map[string]any) map[string]any {
		t.Helper()
		w := root.invoke(t, name, input, true)
		checkSucceeded(t, w)
		return decodeData[map[string]any](t, w)
	}

	// Both nodes need one correction. Exercise the real Eino and HTTP clients,
	// replacing only the external Chat Completions provider.
	var calls atomic.Int32
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Messages []struct{ Content string }
			Tools    []json.RawMessage
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil || len(req.Messages) == 0 {
			t.Errorf("invalid model request: %v", err)
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		n := calls.Add(1)
		if len(req.Tools) != 0 || !strings.Contains(req.Messages[0].Content, fmt.Sprintf("Agent revision %d", (n-1)/4+1)) {
			t.Errorf("unexpected tools or Agent version on request %d", n)
		}
		reply := "malformed"
		if n%2 == 0 {
			reply = `{"decision":"safe"}`
		}
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprintf(w, `{"id":"scene","object":"chat.completion","model":"scene-model","choices":[{"index":0,"finish_reason":"stop","message":{"role":"assistant","content":%q}}],"usage":{"prompt_tokens":11,"completion_tokens":3,"total_tokens":14}}`, reply)
	}))
	t.Cleanup(upstream.Close)
	saveAIConfig(t, root, 0, map[string]any{
		"agent.enabled": true, "aiModels.deepseek.baseUrl": upstream.URL, "aiModels.deepseek.token": "fixture-only",
	})
	graphs := example.Graphs()
	graph := graphs[0]
	flow := runtime.Definition{
		Name: "scene-flow", Version: "1.0.0", Input: graph.Input,
		Steps: []runtime.Step{
			{ID: "assess", Input: map[string]runtime.Mapping{"id": {From: "input", Field: "id"}},
				Agent: &runtime.Agent{Instruction: "Return a decision.", Tools: []string{"example.record.list@1.0.0"}, MaxIterations: 3, Output: graph.Output}},
			{ID: "verify", Graph: graph.Reference(), DependsOn: []string{"assess"}, Input: map[string]runtime.Mapping{"id": {From: "input", Field: "id"}}},
		},
	}
	definitions := []runtime.Definition{flow}
	var agentID string
	revision := 1
	publishAndBind := func(version int) {
		t.Helper()
		agent := map[string]any{
			"baseRevision": revision, "name": fmt.Sprintf("Review %d", version),
			"instruction": fmt.Sprintf("Agent revision %d", version), "modelProfile": "deepseek",
			"maxIterations": 3, "tools": []string{}, "sceneOnly": true,
		}
		if agentID != "" {
			agent["id"] = agentID
		}
		call("ai.config.agent.publish", agent)
		revision++
		if agentID == "" {
			agentID = call("ai.config.read", map[string]any{})["agents"].([]any)[0].(map[string]any)["id"].(string)
		}
		for _, slot := range runtime.AgentSlots(definitions, graphs) {
			call("ai.config.agent.bind", map[string]any{
				"baseRevision": revision, "slot": slot, "ref": fmt.Sprintf("%s@%d", agentID, version),
			})
			revision++
		}
	}
	publishAndBind(1)

	iam := pluginIAM(t, pool)
	core := governance.New(pool, iam, governance.Options{EncryptionKey: []byte("01234567890123456789012345678901"), AITraceDir: dir})
	engine := runtime.NewWithGraphs(core, definitions, graphs)
	catalog := registry.New(append(example.New(pool).Entries(), (&orchmodule.Module{Engine: engine}).Entries()...))
	iam.BindAuthorizationCatalog(catalog)
	gw := gateway.New(gateway.Options{
		Registry: catalog, Identity: iam, Pool: pool, Approvals: approval.NewStore(pool),
		Audit: audit.NewStore(pool), Events: eventhub.NewStore(pool),
	})
	if err := engine.Attach(gw, catalog); err != nil {
		t.Fatal(err)
	}
	p, err := iam.PrincipalForTask(t.Context(), "tenant-a", account.ID)
	if err != nil {
		t.Fatal(err)
	}
	ctx := identity.WithPrincipal(t.Context(), p)
	invoke := func(name, key string, args contracts.Input) map[string]any {
		t.Helper()
		r, err := gw.Invoke(ctx, gateway.Request{Name: name, Input: args, IdempotencyKey: key, Origin: contracts.OriginHumanUI})
		if err != nil || r.Status != contracts.StatusSucceeded {
			t.Fatalf("%s: %v %+v", name, err, r)
		}
		return r.Data.(map[string]any)
	}
	record := invoke("example.record.create", "scene-record", contracts.Input{"title": "Bounded graph read"})
	start := func(key string) any {
		t.Helper()
		return invoke("orchestration.workflow.run", key, contracts.Input{
			"flow": flow.Name, "version": flow.Version, "input": map[string]any{"id": record["id"]},
		})["runId"]
	}
	first := start("first")
	publishAndBind(2)
	run := func(id any, version int) {
		t.Helper()
		// A new worker cannot rely on the accepting engine's in-memory state.
		worker := runtime.NewWithGraphs(core, definitions, graphs)
		if err := worker.Attach(gw, catalog); err != nil {
			t.Fatal(err)
		}
		worker.AgentModel = (&harness.Service{Core: core}).WorkflowModel
		if err := worker.Tick(t.Context()); err != nil {
			t.Fatal(err)
		}
		status := invoke("orchestration.workflow.get", "", contracts.Input{"runId": id})
		if status["status"] != "completed" || int(calls.Load()) != version*4 {
			t.Fatalf("unexpected run after %d requests: %v", calls.Load(), status)
		}
		now := time.Now().UTC()
		rows := call("ai.usage.list", map[string]any{
			"from": now.Add(-time.Hour).Format(time.RFC3339Nano), "to": now.Add(time.Hour).Format(time.RFC3339Nano),
			"zone": "UTC", "runRef": fmt.Sprint("workflow:", id), "sort": "sequence", "scope": "workspace",
		})["items"].([]any)
		if len(rows) != 4 {
			t.Fatalf("got %d usage records for one run", len(rows))
		}
		for i, item := range rows {
			row := item.(map[string]any)
			origin, scene := "workflow", "scene-flow/1.0.0/assess"
			if i >= 2 {
				origin, scene = "graph", "scene-flow/1.0.0/verify"
			}
			purpose := []string{"generation", "correction"}[i%2]
			if row["agent"] != agentID || row["version"] != fmt.Sprint(version) || row["agentName"] != fmt.Sprintf("Review %d", version) ||
				row["agentSource"] != "binding" || row["origin"] != origin || row["scene"] != scene || row["purpose"] != purpose ||
				row["totalTokens"] != float64(14) || row["status"] != "succeeded" {
				t.Fatalf("incorrect attribution for request %d: %v", i+1, row)
			}
		}
	}
	run(first, 1)
	run(start("second"), 2)
	if files, err := os.ReadDir(dir); err != nil || len(files) != 0 {
		t.Fatalf("workflow must not retain message bodies: %d files, %v", len(files), err)
	}
}
