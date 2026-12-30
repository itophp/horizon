//go:build integration

package tests

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/cloudwego/eino/adk"
	"github.com/cloudwego/eino/components/tool"
	"github.com/cloudwego/eino/compose"
	"github.com/cloudwego/eino/schema"
	"horizon/foundation/ai/discovery"
	"horizon/foundation/ai/modelclient"
	"horizon/foundation/ai/tools"
	genidentity "horizon/foundation/gen/identity"
	"horizon/foundation/kernel/capability/gateway"
	"horizon/foundation/system/governance"
	"horizon/foundation/system/identity"
)

// Exercise the same IAM, installation, version and field projections as an
// interactive run, without calling a hosted model or executing any writes.
func checkDiscovery(t *testing.T, ctx context.Context, dispatcher *gateway.Gateway) {
	p, err := identity.Current(ctx)
	if err != nil {
		t.Fatal(err)
	}
	task := gateway.TaskReference{RunID: 101, TenantID: p.TenantID, AccountID: p.Account.ID, IdentityBindingID: p.IdentityBindingID}
	defs, err := dispatcher.AgentDefinitions(gateway.WithTaskReference(ctx, task))
	if err != nil {
		t.Fatal(err)
	}
	index := discovery.NewIndex(defs)
	all := index.Search(discovery.Query{Text: "*"})
	if len(all) != len(defs) {
		t.Fatalf("lost tools: %d/%d", len(all), len(defs))
	}
	for _, d := range defs {
		for _, key := range []string{d.Key(), d.Name, d.ToolName()} {
			hits := index.Search(discovery.Query{Text: key})
			if len(hits) != 1 || hits[0].Tool != d.ToolName() || hits[0].Version != d.Version {
				t.Errorf("cannot reach %s using %s", d.Key(), key)
			}
		}
	}
	t.Logf("eligible=%d", len(defs))
	available, err := (&tools.Adapter{Gateway: dispatcher, Task: task}).Tools(ctx)
	if err != nil {
		t.Fatal(err)
	}
	const editRequest = "Edit one exact passage in the test document."
	edits := index.Search(discovery.Query{Text: editRequest})
	var editNames []string
	for _, c := range edits[:min(10, len(edits))] {
		editNames = append(editNames, c.Name)
	}
	for _, name := range []string{"knowledge.query", "knowledge.read", "knowledge.update"} {
		if !slices.Contains(editNames, name) {
			t.Errorf("document editing needs %s in first turn, got %v", name, editNames)
		}
	}
	const question = "把这三条任务交给张三"
	if hits := index.Search(discovery.Query{Text: question}); len(hits) == 0 || hits[0].Name != "project.task.assign.batch" {
		t.Errorf("expected batch assignment first for %q", question)
	}
	full, bytesFull := modelToolPayload(t, ctx, available, question, false)
	active, bytesActive := modelToolPayload(t, ctx, available, question, true)
	t.Logf("model request tools full=%d (%d bytes) initial=%d (%d bytes)", len(full), bytesFull, len(active), bytesActive)
	if len(full) != len(defs) || len(active) > 15 || len(active) < 5 || bytesActive*5 > bytesFull {
		t.Error("tool projection outside initial budget")
	}
	for _, name := range []string{"tool_search", "project_task_assign_batch", "project_task_assign", "project_member_list", "project_task_list"} {
		if !slices.Contains(active, name) {
			t.Errorf("missing %s from %v", name, active)
		}
	}
	// An explicit search uses the same authorized memory actions as the UI.
	for action, query := range map[string]string{"sources": "这些项目记忆来源于哪里", "list": "展示项目记忆列表", "correct": "更正项目记忆", "archive": "归档这条项目记忆", "events": "查看项目的记忆事件"} {
		found := false
		for _, hit := range index.Search(discovery.Query{Text: query}) {
			if hit.Name == "memory.project."+action {
				found = true
			}
		}
		initial, _ := modelToolPayload(t, ctx, available, query, true)
		if !found || !slices.Contains(initial, "memory_project_"+action) {
			t.Errorf("authorized action %s missing for %q", action, query)
		}
	}
	checkRetrieval(t, ctx, index, available, bytesFull, "testdata/discovery_zh.tsv", 100)
	checkRetrieval(t, ctx, index, available, bytesFull, "testdata/discovery_spoken_zh.tsv", 40)
}

func checkRetrieval(t *testing.T, ctx context.Context, index *discovery.Index, available []tool.BaseTool, bytesFull int, file string, minimum int) {
	fixture, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	var total, first, five, ten, loaded, largest, most int
	fewest := len(available)
	for line := range strings.Lines(string(fixture)) {
		if strings.HasPrefix(line, "#") {
			continue
		}
		want, query, ok := strings.Cut(strings.TrimSpace(line), "\t")
		if !ok || query == "" {
			t.Fatalf("invalid retrieval case %q", line)
		}
		exact := index.Search(discovery.Query{Text: want})
		if len(exact) != 1 || exact[0].Name != want {
			t.Fatalf("unknown target %s", want)
		}
		total++
		// Measure the actual first request as well as the static ranking.
		// The 5-tool lower bound applies only to these full-catalog cases.
		active, size := modelToolPayload(t, ctx, available, query, true)
		fewest, most, largest = min(fewest, len(active)), max(most, len(active)), max(largest, size)
		if len(active) < 5 || len(active) > 15 || size*5 > bytesFull || !slices.Contains(active, "tool_search") {
			t.Errorf("first request for %q: tools=%v bytes=%d", query, active, size)
		}
		if slices.Contains(active, exact[0].Tool) {
			loaded++
		}
		hits := index.Search(discovery.Query{Text: query})
		rank := slices.IndexFunc(hits, func(c discovery.Candidate) bool { return c.Name == want }) + 1
		if rank == 1 {
			first++
		}
		if rank > 0 && rank <= 5 {
			five++
		} else {
			var names []string
			for _, c := range hits[:min(5, len(hits))] {
				names = append(names, c.Name)
			}
			t.Logf("rank=%d %s -> %s, first five %v", rank, query, want, names)
		}
		if rank > 0 && rank <= 10 {
			ten++
		}
	}
	t.Logf("%s queries=%d top1=%d top5=%d top10=%d", file, total, first, five, ten)
	t.Logf("loaded=%d/%d first request tools=%d..%d largest=%d bytes", loaded, total, fewest, most, largest)
	if total < minimum || five*100 < 95*total || ten*100 < 99*total || loaded*100 < 99*total {
		t.Error("Chinese retrieval below acceptance threshold")
	}
}

// Measure actual serialized tool definitions on the Chat Completions wire.
// This measures bytes, not model-specific tokens.
func modelToolPayload(t *testing.T, ctx context.Context, available []tool.BaseTool, question string, dynamic bool) ([]string, int) {
	t.Helper()
	captured := make(chan json.RawMessage, 1)
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct{ Tools json.RawMessage }
		if json.NewDecoder(r.Body).Decode(&body) != nil || len(body.Tools) == 0 {
			t.Error("missing model tool payload")
			w.WriteHeader(400)
			return
		}
		select {
		case captured <- body.Tools:
		default:
			t.Error("unexpected repeat request")
		}
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, `{"id":"done","choices":[{"index":0,"message":{"role":"assistant","content":"ok"},"finish_reason":"stop"}]}`)
	}))
	defer upstream.Close()
	chat, err := modelclient.NewChat(ctx, governance.AIModel{Enabled: true, DisplayName: "Test model", ProviderID: "deepseek", Profile: "deepseek", Protocol: governance.ChatCompletions, Name: "deepseek-flash", BaseURL: upstream.URL + "/v1", Token: "test-only"})
	if err != nil {
		t.Fatal(err)
	}
	cfg := &adk.ChatModelAgentConfig{Name: "projection", Description: "Agent tool projection", Model: chat, ToolsConfig: adk.ToolsConfig{ToolsNodeConfig: compose.ToolsNodeConfig{Tools: available}}}
	if dynamic {
		if err = discovery.Configure(ctx, cfg, discovery.Options{Query: discovery.Query{Text: question}}); err != nil {
			t.Fatal(err)
		}
	}
	agent, err := adk.NewChatModelAgent(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	it := agent.Run(ctx, &adk.AgentInput{Messages: []adk.Message{schema.UserMessage(question)}})
	for {
		e, ok := it.Next()
		if !ok {
			break
		}
		if e.Err != nil {
			t.Fatal(e.Err)
		}
	}
	select {
	case raw := <-captured:
		var list []struct{ Function struct{ Name string } }
		if err := json.Unmarshal(raw, &list); err != nil {
			t.Fatal(err)
		}
		var names []string
		for _, item := range list {
			names = append(names, item.Function.Name)
		}
		return names, len(raw)
	default:
		t.Fatal("model was never called")
		return nil, 0
	}
}

func TestDiscoveryAuthorityRevokedDuringTurn(t *testing.T) {
	handler, pool, admin := iamFixture(t)
	owner := loginTenantIAM(t, handler, "root-admin", "tenant-a")
	user := decodeData[genidentity.AccountRecord](t, owner.invoke(t, "identity.account.create", map[string]any{
		"username": "search-reader", "fullName": "Search reader", "initialStatus": "active", "password": "TestOnly!2026Secure",
	}, true))
	seedTenantRole(t, pool, "tenant-a", "search-base", admin.ID, user.ID, []*genidentity.PermissionGrant{
		{Permission: "assistant:use", Effect: "allow", Scope: "ALL"},
		{Permission: "knowledge.read", Effect: "allow", Scope: "ALL"},
		{Permission: "knowledge.update", Effect: "allow", Scope: "ALL"},
	})
	seedTenantRole(t, pool, "tenant-a", "search-mail", admin.ID, user.ID, []*genidentity.PermissionGrant{{Permission: "mail.message.list", Effect: "allow", Scope: "ALL"}})
	client := loginTenantIAM(t, handler, user.Username, "tenant-a")
	var calls atomic.Int32
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Tools []struct {
				Function struct{ Name, Description string }
			}
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Error(err)
			w.WriteHeader(400)
			return
		}
		if calls.Add(1) != 1 {
			t.Error("model received a stale catalog")
			w.WriteHeader(400)
			return
		}
		var inbox, search, update bool
		for _, item := range body.Tools {
			if item.Function.Name == "knowledge_query" || strings.Contains(item.Function.Description, "knowledge_query") || strings.Contains(item.Function.Description, "knowledge.query") {
				t.Error("ungranted lookup exposed by an authorized tool")
			}
			update = update || item.Function.Name == "knowledge_update"
			inbox = inbox || item.Function.Name == "mail_message_list"
			search = search || item.Function.Name == "tool_search"
		}
		if !inbox || !search || !update {
			t.Errorf("missing authorized initial tools: %+v", body.Tools)
		}
		tag, err := pool.Exec(t.Context(), `UPDATE iam_context_role_grants assignment SET revoked_at=now()
			FROM iam_roles role WHERE role.tenant_id='tenant-a' AND role.code='search-mail'
			AND assignment.tenant_id=role.tenant_id AND assignment.role_id=role.id AND assignment.revoked_at IS NULL`)
		if err != nil || tag.RowsAffected() != 1 {
			t.Errorf("revoke: %v", err)
		}
		w.Header().Set("Content-Type", "application/json")
		modelSearch(t, w, "after-revocation", "mail.message.list@1.0.0")
	}))
	defer upstream.Close()
	saveAIConfig(t, owner, 0, map[string]any{"assistant.enabled": true, "agent.enabled": true, "aiModels.deepseek.baseUrl": upstream.URL + "/v1", "aiModels.deepseek.token": "test-only-token"})
	response := client.request(t, "POST", "/api/ai/runs", map[string]any{"question": "查收邮件，并帮我修改知识库文档", "sessionId": "search-revoked"}, true)
	if response.Code < 400 || !strings.Contains(response.Body.String(), `"context_changed"`) || calls.Load() != 1 {
		t.Fatalf("expected context change, HTTP %d %s, calls %d", response.Code, response.Body.String(), calls.Load())
	}
	var status, code string
	if err := pool.QueryRow(t.Context(), `SELECT status,error_code FROM ai_runs WHERE tenant_id='tenant-a' AND account_id=$1 AND session_id='search-revoked'`, user.ID).Scan(&status, &code); err != nil || status != "failed" || code != "context_changed" {
		t.Fatalf("stale run status %s/%s %v", status, code, err)
	}
}
