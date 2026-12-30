//go:build integration

package tests

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"horizon/foundation/ai/harness"
	genai "horizon/foundation/gen/ai"
	genassistant "horizon/foundation/gen/assistant"
	gencapability "horizon/foundation/gen/capability"
	genidentity "horizon/foundation/gen/identity"
	"horizon/foundation/system/identity"
	"horizon/internal/repository/dbgen"

	"github.com/jackc/pgx/v5"
)

func modelSearch(t *testing.T, w http.ResponseWriter, id, query string) {
	t.Helper()
	args, err := json.Marshal(map[string]string{"query": query})
	if err != nil {
		t.Error(err)
		return
	}
	call := map[string]any{"id": id, "type": "function", "function": map[string]string{"name": "tool_search", "arguments": string(args)}}
	message := map[string]any{"role": "assistant", "content": "", "tool_calls": []any{call}}
	if err = json.NewEncoder(w).Encode(map[string]any{"id": id, "choices": []any{map[string]any{"index": 0, "message": message, "finish_reason": "tool_calls"}}}); err != nil {
		t.Error(err)
	}
}

func TestEmbeddedWorkspaceAgentUsesBrowserToolAndResumesSameTask(t *testing.T) {
	handler, pool, root := iamFixture(t)
	ctx := context.Background()
	var calls atomic.Int32
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Model string `json:"model"`
			Tools []struct {
				Function struct {
					Name       string
					Parameters struct{ Properties map[string]json.RawMessage }
				}
			} `json:"tools"`
			Messages []struct {
				Role       string `json:"role"`
				Content    string `json:"content"`
				ToolCallID string `json:"tool_call_id"`
			} `json:"messages"`
		}
		if json.NewDecoder(r.Body).Decode(&body) != nil {
			t.Error("bad model request")
			w.WriteHeader(400)
			return
		}
		if body.Model != "deepseek-flash" || r.Header.Get("Authorization") != "Bearer test-only-token" {
			t.Error("workspace agent did not use the DeepSeek default")
		}
		available := map[string]bool{}
		for _, tool := range body.Tools {
			available[tool.Function.Name] = true
			if tool.Function.Name == "mail_mailbox_onboard" && tool.Function.Parameters.Properties["password"] != nil {
				t.Error("mail onboarding exposed a password field to the model")
			}
		}
		if !available["tool_search"] || !available["webmcp_baseline_page_context"] || available["mail_inbox_sync"] || len(body.Tools) > 20 {
			t.Errorf("wrong browser discovery scope: %v", available)
		}
		w.Header().Set("Content-Type", "application/json")
		turn := calls.Add(1)
		switch turn {
		case 1:
			if available["mail_mailbox_onboard"] || available["knowledge_update"] || len(body.Tools) > 15 {
				t.Errorf("unrelated schemas loaded before search: %v", available)
			}
			modelSearch(t, w, "find-knowledge", "knowledge")
			return
		case 2:
			if !available["knowledge_read"] || available["mail_mailbox_onboard"] {
				t.Errorf("wrong projection after first search: %v", available)
			}
			modelSearch(t, w, "find-mail", "mail message list get mailbox onboard connection test")
			return
		}
		for _, name := range []string{"knowledge_query", "knowledge_read", "knowledge_update", "mail_message_list", "mail_message_get", "mail_mailbox_onboard", "mail_mailbox_connection_test"} {
			if !available[name] {
				t.Errorf("embedded agent is missing %s after discovery on turn %d: %v", name, turn, available)
			}
		}
		if turn == 3 {
			_, _ = w.Write([]byte(`{"id":"model1","object":"chat.completion","model":"deepseek-flash","choices":[{"index":0,"message":{"role":"assistant","content":"","tool_calls":[{"id":"page_call_1","type":"function","function":{"name":"webmcp_baseline_page_context","arguments":"{}"}}]},"finish_reason":"tool_calls"}]}`))
		} else {
			found := false
			for _, m := range body.Messages {
				if m.Role == "tool" && m.ToolCallID == "page_call_1" && strings.Contains(m.Content, "/accounts") {
					found = true
				}
			}
			if !found {
				t.Error("resumed model did not receive browser result")
			}
			_, _ = w.Write([]byte(`{"id":"model2","object":"chat.completion","model":"deepseek-flash","choices":[{"index":0,"message":{"role":"assistant","content":"You are on the accounts page."},"finish_reason":"stop"}]}`))
		}
	}))
	defer upstream.Close()
	owner := loginTenantIAM(t, handler, "root-admin", "tenant-a")
	saveAIConfig(t, owner, 0, map[string]any{
		"assistant.enabled": true, "agent.enabled": true,
		"aiModels.deepseek.baseUrl": upstream.URL + "/v1",
		"aiModels.deepseek.token":   "test-only-token",
	})
	question := "Which page am I on?"
	first := owner.request(t, "POST", "/api/assistant/agent", map[string]any{"question": question, "sessionId": "embedded-test", "tools": []map[string]any{{"name": "baseline_page_context", "description": "Current page", "parameters": map[string]any{"type": "object", "properties": map[string]any{}}}}}, true)
	checkStatus(t, first, 200)
	pending := decodeBody[genassistant.AssistantAgentReply](t, first)
	if pending.RunID == nil || pending.ResumeToken == nil || pending.PageCall == nil || pending.PageCall.Name != "baseline_page_context" {
		t.Fatalf("missing browser suspension: %+v", pending)
	}
	var storedStatus string
	if err := pool.QueryRow(ctx, "SELECT status FROM ai_runs WHERE tenant_id='tenant-a' AND account_id=$1 AND id=$2", root.ID, *pending.RunID).Scan(&storedStatus); err != nil || storedStatus != "running" {
		t.Fatalf("task not running: %s %v", storedStatus, err)
	}
	resume := map[string]any{"question": question, "sessionId": "embedded-test", "runId": *pending.RunID, "resumeToken": *pending.ResumeToken, "toolCallId": "wrong-call", "toolResult": `{"route":"/accounts"}`}
	resume["runId"] = *pending.RunID + 1000000
	checkStatus(t, owner.request(t, "POST", "/api/assistant/agent", resume, true), 400)
	resume["runId"] = *pending.RunID
	checkStatus(t, owner.request(t, "POST", "/api/assistant/agent", resume, true), 400)
	resume["toolCallId"] = pending.PageCall.ID
	second := owner.request(t, "POST", "/api/assistant/agent", resume, true)
	checkStatus(t, second, 200)
	final := decodeBody[genassistant.AssistantAgentReply](t, second)
	if final.RunID == nil || *final.RunID != *pending.RunID || final.PageCall != nil || final.Content != "You are on the accounts page." || calls.Load() != 4 {
		t.Fatalf("did not resume the same task: %+v", final)
	}
	if err := pool.QueryRow(ctx, "SELECT status FROM ai_runs WHERE tenant_id='tenant-a' AND account_id=$1 AND id=$2", root.ID, *pending.RunID).Scan(&storedStatus); err != nil || storedStatus != "completed" {
		t.Fatalf("task not completed: %s %v", storedStatus, err)
	}
	checkStatus(t, owner.request(t, "POST", "/api/assistant/agent", resume, true), 400)
}

func TestWorkspaceAgentEntrypointsDiscoverAuthorizedMailFromGateway(t *testing.T) {
	handler, pool, admin := iamFixture(t)
	owner := loginTenantIAM(t, handler, "root-admin", "tenant-a")
	created := owner.invoke(t, "identity.account.create", map[string]any{
		"username": "mail-reader", "fullName": "Mail reader", "initialStatus": "active", "password": "TestOnly!2026Secure",
	}, true)
	checkSucceeded(t, created)
	reader := decodeData[genidentity.AccountRecord](t, created)
	seedTenantRole(t, pool, "tenant-a", "mail-reader", admin.ID, reader.ID, []*genidentity.PermissionGrant{
		{Permission: "assistant:use", Effect: "allow", Scope: "ALL"},
		{Permission: "mail.message.list", Effect: "allow", Scope: "ALL"},
		{Permission: "mcp.connection.list", Effect: "allow", Scope: "ALL"},
		{Permission: "mcp.connection.tools", Effect: "allow", Scope: "ALL"},
		{Permission: "mcp.connection.invokeRead", Effect: "allow", Scope: "ALL"},
	})
	var connectionID int64
	if err := pool.QueryRow(t.Context(), `INSERT INTO mcp_connections
		(tenant_id, owner_id, name, scope, enabled, published_revision)
		VALUES ('tenant-a', $1, 'Agent references', 'personal', true, 1) RETURNING id`, reader.ID).Scan(&connectionID); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(t.Context(), `INSERT INTO mcp_connection_revisions
		(connection_id, revision, endpoint, transport, protocol_policy, protocol_version, session_mode, manifest, approved, released)
		VALUES ($1, 1, 'https://example.com/mcp', 'streamable_http', 'auto', '2026-07-28', 'stateless', $2, $2, true)`, connectionID,
		[]byte(`[{"name":"lookup","description":"Look up a reference","schema":{"type":"object"},"readOnlyHint":true}]`)); err != nil {
		t.Fatal(err)
	}
	client := loginTenantIAM(t, handler, reader.Username, "tenant-a")
	status := decodeBody[genai.AIStatus](t, client.request(t, "GET", "/api/ai/status", nil, false))
	var disableDuringSearch atomic.Bool
	var calls atomic.Int32
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var request struct {
			Tools    []struct{ Function struct{ Name string } }
			Messages []struct {
				Role, Content string
				ToolCallID    string `json:"tool_call_id"`
			}
		}
		if json.NewDecoder(r.Body).Decode(&request) != nil {
			http.Error(w, "bad model request", http.StatusBadRequest)
			return
		}
		if disableDuringSearch.CompareAndSwap(true, false) {
			if _, err := pool.Exec(t.Context(), "UPDATE mcp_connections SET enabled=false WHERE id=$1", connectionID); err != nil {
				t.Error(err)
			}
			w.Header().Set("Content-Type", "application/json")
			modelSearch(t, w, "find-disabled", "lookup")
			return
		}
		calls.Add(1)
		seen := map[string]bool{}
		remote := false
		for _, tool := range request.Tools {
			seen[tool.Function.Name] = true
			remote = remote || strings.HasPrefix(tool.Function.Name, "remote_"+itoa(connectionID)+"_lookup_")
			switch tool.Function.Name {
			case "mail_message_get", "mail_message_send", "mcp_connection_setCredential":
				t.Errorf("tool without a grant was exposed: %s", tool.Function.Name)
			}
		}
		if !seen["mail_message_list"] || !seen["tool_search"] || len(request.Tools) > 20 || len(request.Tools) >= status.CapabilityCount {
			t.Errorf("wrong active/eligible projection: %v of %d", seen, status.CapabilityCount)
		}
		w.Header().Set("Content-Type", "application/json")
		searched, denied := false, false
		for _, message := range request.Messages {
			if message.Role != "tool" {
				continue
			}
			if strings.Contains(message.Content, "mail.message.send") || strings.Contains(message.Content, "mail_message_send") {
				t.Error("ungranted tool leaked from search")
			}
			switch message.ToolCallID {
			case "find-denied":
				denied = true
				if message.Content != `{"matches":[]}` {
					t.Errorf("unauthorized search revealed metadata: %s", message.Content)
				}
			case "find-mcp":
				searched = true
				if !strings.Contains(message.Content, "remote_"+itoa(connectionID)+"_lookup_") {
					t.Errorf("missing published tool: %s", message.Content)
				}
			}
		}
		if !denied {
			if remote {
				t.Error("unrelated remote tool was preloaded")
			}
			modelSearch(t, w, "find-denied", "mail.message.send@1.0.0")
			return
		}
		if !searched {
			modelSearch(t, w, "find-mcp", "mcp connection lookup")
			return
		}
		for _, name := range []string{"mail_message_list", "mcp_connection_list", "mcp_connection_tools", "mcp_connection_invokeRead"} {
			if !seen[name] {
				t.Errorf("authorized tool not exposed: %s", name)
			}
		}
		if !remote {
			t.Errorf("published remote tool missing after search: %v", seen)
		}
		for _, message := range request.Messages {
			if message.Role == "tool" && message.ToolCallID == "mail-list" {
				if !strings.Contains(message.Content, `"ok":true`) || !strings.Contains(message.Content, `"items":[]`) {
					t.Errorf("expected an authorized empty inbox, got %s", message.Content)
				}
				_, _ = w.Write([]byte(`{"id":"finish","choices":[{"index":0,"message":{"role":"assistant","content":"Inbox checked."},"finish_reason":"stop"}]}`))
				return
			}
		}
		_, _ = w.Write([]byte(`{"id":"list","choices":[{"index":0,"message":{"role":"assistant","content":"","tool_calls":[{"id":"mail-list","type":"function","function":{"name":"mail_message_list","arguments":"{\"folder\":\"inbox\"}"}}]},"finish_reason":"tool_calls"}]}`))
	}))
	defer upstream.Close()
	saveAIConfig(t, owner, 0, map[string]any{
		"assistant.enabled": true, "agent.enabled": true,
		"aiModels.deepseek.baseUrl": upstream.URL + "/v1", "aiModels.deepseek.token": "test-only-token",
	})
	workbench := client.request(t, "POST", "/api/ai/runs", map[string]any{"question": "Check my inbox."}, true)
	checkStatus(t, workbench, http.StatusCreated)
	run := decodeBody[genai.AIRun](t, workbench)
	if run.Status != "completed" || run.Answer != "Inbox checked." || len(run.Invocations) != 1 || run.Invocations[0].Capability != "mail.message.list" {
		t.Fatalf("workbench did not execute the mail list capability: %+v", run)
	}
	embedded := client.request(t, "POST", "/api/assistant/agent", map[string]any{"question": "Check my inbox.", "sessionId": "embedded-mail"}, true)
	checkStatus(t, embedded, http.StatusOK)
	reply := decodeBody[genassistant.AssistantAgentReply](t, embedded)
	if reply.Content != "Inbox checked." || !slices.Equal(reply.Tools, []string{"mail.message.list"}) || calls.Load() != 8 {
		t.Fatalf("embedded assistant did not execute the mail list capability: %+v", reply)
	}
	disableDuringSearch.Store(true)
	rejected := client.request(t, "POST", "/api/assistant/agent", map[string]any{"question": "Find a published remote reference.", "sessionId": "embedded-removal"}, true)
	if rejected.Code < 400 || !strings.Contains(rejected.Body.String(), `"context_changed"`) || calls.Load() != 8 {
		t.Fatalf("disabled connection remained searchable: HTTP %d %s, model requests %d", rejected.Code, rejected.Body.String(), calls.Load())
	}

}

func TestBrowserAgentResumeLeaseIsScopedSingleUseAndExpiring(t *testing.T) {
	_, pool, root := iamFixture(t)
	ctx := context.Background()
	q := dbgen.New(pool)
	run, err := harness.NewStore(pool).Start(ctx, harness.Run{TenantID: "tenant-a", AccountID: root.ID, DepartmentID: root.DepartmentID, Agent: "workspace_agent", Question: "test", Model: "test", TraceID: "browser-test"})
	if err != nil {
		t.Fatal(err)
	}
	rows, err := q.AIWaitForPageTool(ctx, dbgen.AIWaitForPageToolParams{Agent: run.Agent, InstructionVersion: run.InstructionVersion, TenantID: "tenant-a", AccountID: root.ID, DepartmentID: root.DepartmentID, ID: run.ID, Payload: "encrypted-payload", Token: "single-use"})
	if err != nil || rows != 1 {
		t.Fatalf("wait: %d %v", rows, err)
	}
	owner := dbgen.AIClaimPageToolParams{Agent: run.Agent, InstructionVersion: run.InstructionVersion, TenantID: "tenant-a", AccountID: root.ID, DepartmentID: root.DepartmentID, RunID: run.ID, Token: "single-use"}
	for _, change := range []func(*dbgen.AIClaimPageToolParams){func(p *dbgen.AIClaimPageToolParams) { p.Agent = "other" }, func(p *dbgen.AIClaimPageToolParams) { p.InstructionVersion = "other" }, func(p *dbgen.AIClaimPageToolParams) { p.TenantID = "other" }, func(p *dbgen.AIClaimPageToolParams) { p.AccountID++ }, func(p *dbgen.AIClaimPageToolParams) { p.DepartmentID++ }, func(p *dbgen.AIClaimPageToolParams) { p.Token = "wrong" }} {
		other := owner
		change(&other)
		if _, err = q.AIClaimPageTool(ctx, other); !errors.Is(err, pgx.ErrNoRows) {
			t.Fatalf("foreign or invalid resume accepted: %v", err)
		}
	}
	value, err := q.AIClaimPageTool(ctx, owner)
	if err != nil || value != "encrypted-payload" {
		t.Fatalf("owner resume: %v", err)
	}
	if _, err = q.AIClaimPageTool(ctx, owner); !errors.Is(err, pgx.ErrNoRows) {
		t.Fatalf("replay accepted: %v", err)
	}
	owner.Token = "claimed"
	if _, err = q.AIClaimPageTool(ctx, owner); !errors.Is(err, pgx.ErrNoRows) {
		t.Fatalf("claimed lease accepted as a resume token: %v", err)
	}
	_, err = pool.Exec(ctx, "UPDATE orch_checkpoints SET lease_token='expired', lease_until=$1 WHERE tenant_id='tenant-a' AND run_id=$2", time.Now().Add(-time.Minute), run.ID)
	if err != nil {
		t.Fatal(err)
	}
	owner.Token = "expired"
	if _, err = q.AIClaimPageTool(ctx, owner); !errors.Is(err, pgx.ErrNoRows) {
		t.Fatalf("expired resume accepted: %v", err)
	}
	if err = q.AIExpirePageTools(ctx, dbgen.AIExpirePageToolsParams{TenantID: "tenant-a", AccountID: root.ID}); err != nil {
		t.Fatal(err)
	}
	stored, err := harness.NewStore(pool).Get(ctx, "tenant-a", root.ID, run.ID)
	if err != nil || stored.Status != "failed" || stored.ErrorCode != "timeout" {
		t.Fatalf("abandoned task not closed: %+v %v", stored, err)
	}
}

func taskMailboxModel(t *testing.T, owner iamClient) (string, *atomic.Int32) {
	t.Helper()
	const code = "only-the-secure-form-sees-this-code"
	var requestNumber atomic.Int32
	var continuations atomic.Int32
	chat := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasPrefix(r.URL.Path, "/v1/") {
			t.Error("approval continuation switched away from its original model")
			http.Error(w, "wrong model", http.StatusBadRequest)
			return
		}
		var request struct {
			Messages []struct{ Role, Content string }
		}
		if json.NewDecoder(r.Body).Decode(&request) != nil {
			http.Error(w, "bad request", http.StatusBadRequest)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		var continuation, toolResult string
		for _, message := range request.Messages {
			if strings.Contains(message.Content, code) {
				t.Error("submitted code went to the model")
			}
			if strings.Contains(message.Content, `"outcomes":`) {
				continuation = message.Content
			}
			if message.Role == "tool" {
				toolResult = message.Content
			}
		}
		if continuation != "" && toolResult != "" {
			if !strings.Contains(toolResult, `"status":"unverified"`) {
				t.Errorf("expected the saved mailbox configuration, got %s", toolResult)
			}
			_, _ = w.Write([]byte(`{"id":"answer","choices":[{"index":0,"message":{"role":"assistant","content":"I checked the saved mailbox. Its connection still needs verification. The other mailbox was cancelled."},"finish_reason":"stop"}]}`))
			return
		}
		if toolResult != "" {
			if !strings.Contains(toolResult, `"errorCode":"secure_input_pending"`) {
				t.Errorf("expected a secure form result, got %s", toolResult)
			}
			_, _ = w.Write([]byte(`{"id":"answer","choices":[{"index":0,"message":{"role":"assistant","content":"Enter your authorization code in the pending form."},"finish_reason":"stop"}]}`))
			return
		}
		var toolCalls []map[string]any
		if continuation != "" {
			continuations.Add(1)
			for _, fragment := range []string{`"status":"succeeded"`, `"status":"cancelled"`, `"operationStatus":"unverified"`, `"emailAddress":"secure-`, "Connect two IMAP mailboxes and check the saved configuration."} {
				if !strings.Contains(continuation, fragment) {
					t.Errorf("follow-up is missing %s in %s", fragment, continuation)
				}
			}
			var payload struct{ Outcomes []struct{ RecordID int64 } }
			_, raw, _ := strings.Cut(continuation, "\n")
			if json.Unmarshal([]byte(raw), &payload) != nil {
				t.Error("invalid follow-up payload")
			}
			for _, outcome := range payload.Outcomes {
				if outcome.RecordID != 0 {
					toolCalls = append(toolCalls, map[string]any{"id": "read-config", "type": "function",
						"function": map[string]any{"name": "mail_mailbox_get", "arguments": `{"id":` + itoa(outcome.RecordID) + `}`}})
				}
			}
			if len(toolCalls) != 1 {
				t.Errorf("expected one saved record to read, got %d", len(toolCalls))
			}
		}
		for i := 0; continuation == "" && i < 2; i++ {
			arguments, _ := json.Marshal(map[string]any{
				"name": "Mailbox test", "emailAddress": "secure-" + itoa(int64(requestNumber.Add(1))) + "@example.test",
				"smtpHost": "smtp.example.test", "smtpPort": 465, "smtpTls": "tls",
				"receiveProtocol": "imap", "receiveHost": "imap.example.test", "receivePort": 993, "receiveTls": "tls",
			})
			toolCalls = append(toolCalls, map[string]any{"id": "setup-" + itoa(int64(i)), "type": "function",
				"function": map[string]any{"name": "mail_mailbox_onboard", "arguments": string(arguments)}})
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"id": "call", "choices": []map[string]any{{"index": 0, "finish_reason": "tool_calls", "message": map[string]any{
				"role": "assistant", "content": "", "tool_calls": toolCalls,
			}}},
		})
	}))
	t.Cleanup(chat.Close)
	saveAIConfig(t, owner, 0, map[string]any{
		"assistant.enabled": true, "agent.enabled": true,
		"aiModels.deepseek.baseUrl": chat.URL + "/v1", "aiModels.deepseek.token": "test-only-token",
		"aiModels.custom-followup.type": "text", "aiModels.custom-followup.displayName": "Alternate model",
		"aiModels.custom-followup.baseUrl": chat.URL + "/alternate", "aiModels.custom-followup.providerId": "test",
		"aiModels.custom-followup.model": "alternate-model", "aiModels.custom-followup.token": "test-only-token",
	})
	return code, &continuations
}

func TestAgentMailboxSecureFormResumesOriginalInvocation(t *testing.T) {
	handler, pool, root := iamFixture(t)
	owner := loginTenantIAM(t, handler, "root-admin", "tenant-a")
	if _, err := identity.Bootstrap(t.Context(), pool, "tenant-b", "other-admin", "TestOnly!2026Secure"); err != nil {
		t.Fatal(err)
	}
	outsider := loginTenantIAM(t, handler, "other-admin", "tenant-b")
	code, continuations := taskMailboxModel(t, owner)

	for _, surface := range []string{"workbench", "embedded-assistant"} {
		t.Run(surface, func(t *testing.T) {
			var runID int64
			question := map[string]any{"question": "Connect two IMAP mailboxes and check the saved configuration.", "sessionId": surface}
			if surface == "workbench" {
				response := owner.request(t, "POST", "/api/ai/runs", question, true)
				checkStatus(t, response, http.StatusCreated)
				run := decodeBody[genai.AIRun](t, response)
				if run.Status != "awaiting_approval" || len(run.Invocations) != 2 {
					t.Fatalf("expected waiting mailbox invocation: %+v", run)
				}
				runID = run.ID
			} else {
				response := owner.request(t, "POST", "/api/assistant/agent", question, true)
				checkStatus(t, response, http.StatusOK)
				reply := decodeBody[genassistant.AssistantAgentReply](t, response)
				if len(reply.ApprovalIds) != 2 || reply.RunID == nil {
					t.Fatalf("assistant did not return the pending form: %+v", reply)
				}
				runID = *reply.RunID
			}
			cards := decodeBody[[]gencapability.CapabilityApproval](t, owner.request(t, "GET", "/api/capabilities/approvals", nil, false))
			if len(cards) != 2 || !slices.Equal(cards[0].SecureFields, []string{"password"}) || !slices.Equal(cards[1].SecureFields, []string{"password"}) {
				t.Fatalf("expected two owner-only mailbox forms: %+v", cards)
			}
			approvalID := cards[0].ID
			if !strings.Contains(cards[0].Arguments.(map[string]any)["emailAddress"].(string), "@example.test") {
				t.Fatal("mailbox configuration missing from the confirmation")
			}
			var exists bool
			if err := pool.QueryRow(t.Context(), `SELECT EXISTS (SELECT 1 FROM mail_mailboxes WHERE tenant_id='tenant-a' AND email_address=$1)`, cards[0].Arguments.(map[string]any)["emailAddress"]).Scan(&exists); err != nil || exists {
				t.Fatalf("mailbox exists before confirmation: %v, %v", exists, err)
			}
			path := "/api/capabilities/approvals/" + itoa(approvalID) + "/decisions"
			otherSession := loginTenantIAM(t, handler, "root-admin", "tenant-a")
			if cards := decodeBody[[]gencapability.CapabilityApproval](t, otherSession.request(t, "GET", "/api/capabilities/approvals", nil, false)); len(cards) != 0 {
				t.Fatal("another session can see the secure form")
			}
			for _, view := range []struct {
				client iamClient
				canAct bool
			}{{owner, true}, {otherSession, false}} {
				task := taskTestGet(t, view.client, runID)
				if len(task.Items) != 2 || task.Status != "waiting" || !task.CanCancel {
					t.Fatalf("missing parallel waits: %+v", task)
				}
				for _, item := range task.Items {
					deadline, err := time.Parse(time.RFC3339, item.ExpiresAt)
					if err != nil || item.Kind != "secure_input" || item.CanAct != view.canAct || item.Ref != "" || item.ResourceRef != "" || time.Until(deadline) > 10*time.Minute || time.Until(deadline) < 9*time.Minute {
						t.Fatalf("secure task projection: %+v", item)
					}
				}
			}
			valid := map[string]any{"approve": true, "secureInput": map[string]string{"password": code}}
			checkStatus(t, otherSession.request(t, "POST", path, valid, true), http.StatusForbidden)
			checkStatus(t, owner.request(t, "POST", path, map[string]any{"approve": true}, true), http.StatusBadRequest)
			checkStatus(t, owner.request(t, "POST", path, map[string]any{"approve": true, "secureInput": map[string]string{"password": code, "emailAddress": "override@example.test"}}, true), http.StatusBadRequest)
			response := owner.request(t, "POST", path, valid, true)
			checkStatus(t, response, http.StatusOK)
			result := decodeBody[gencapability.CapabilityResult](t, response)
			if result.Status != "succeeded" || result.InvocationID != cards[0].InvocationID || result.Data.(map[string]any)["status"] != "unverified" {
				t.Fatalf("confirmation did not run the original mailbox setup: %+v", result)
			}
			checkStatus(t, owner.request(t, "POST", path, valid, true), http.StatusConflict)
			continuePath := "/api/ai/runs/" + itoa(runID) + "/continue-after-approvals"
			checkStatus(t, outsider.request(t, "POST", continuePath, nil, true), http.StatusNotFound)
			waiting := owner.request(t, "POST", continuePath, nil, true)
			checkStatus(t, waiting, http.StatusOK)
			if decodeBody[genai.AIApprovalContinuation](t, waiting).Run != nil {
				t.Fatal("continued while the second approval was still pending")
			}
			rejectPath := "/api/capabilities/approvals/" + itoa(cards[1].ID) + "/decisions"
			checkStatus(t, owner.request(t, "POST", rejectPath, map[string]any{"approve": false}, true), http.StatusOK)
			revision := decodeData[map[string]any](t, owner.invoke(t, "ai.config.read", map[string]any{}, true))["revision"].(float64)
			saveAIConfig(t, owner, int64(revision), map[string]any{"aiModels.route.workspace": "custom-followup"})
			t.Cleanup(func() {
				saveAIConfig(t, owner, int64(revision)+1, map[string]any{"aiModels.route.workspace": "inherit"})
			})
			before := continuations.Load()
			responses := make(chan *httptest.ResponseRecorder, 2)
			for range 2 {
				go func() { responses <- owner.request(t, "POST", continuePath, nil, true) }()
			}
			var childID int64
			for range 2 {
				response := <-responses
				checkStatus(t, response, http.StatusOK)
				next := decodeBody[genai.AIApprovalContinuation](t, response).Run
				if next == nil || next.CausationID != "approval-continuation:"+itoa(runID) || (childID != 0 && childID != next.ID) {
					t.Fatalf("approval replay did not use the same continuation: %+v", next)
				}
				childID = next.ID
			}
			if continuations.Load() != before+1 {
				t.Fatal("the model did not run exactly once after both outcomes settled")
			}
			history := decodeBody[[]genai.AIRun](t, owner.request(t, "GET", "/api/ai/runs?sessionId="+surface, nil, false))
			if len(history) != 2 || history[1].ID != childID || !strings.Contains(history[1].Answer, "other mailbox was cancelled") ||
				len(history[1].Invocations) != 1 || history[1].Invocations[0].Capability != "mail.mailbox.get" || history[1].Invocations[0].Status != "succeeded" {
				t.Fatalf("follow-up did not persist in the original history: %+v", history)
			}
			run := decodeBody[genai.AIRun](t, owner.request(t, "GET", "/api/ai/runs/"+itoa(runID), nil, false))
			if run.Status != "completed" || len(run.Invocations) != 2 || !slices.ContainsFunc(run.Invocations, func(invocation *genai.CapabilityInvocation) bool {
				return invocation.InvocationID == result.InvocationID && invocation.Status == "succeeded"
			}) {
				t.Fatalf("task did not reflect the original invocation's outcome: %+v", run)
			}
			var leaked bool
			err := pool.QueryRow(t.Context(), `SELECT EXISTS (SELECT 1 FROM cap_approvals WHERE id = $1 AND (strpos(arguments::text, $3) > 0 OR strpos(decision_note, $3) > 0))
			  OR EXISTS (SELECT 1 FROM ai_runs WHERE id = $2 AND (strpos(question, $3) > 0 OR strpos(answer, $3) > 0))
			  OR EXISTS (SELECT 1 FROM cap_invocations WHERE approval_id = $1 AND (strpos(input::text, $3) > 0 OR strpos(result::text, $3) > 0))`, approvalID, runID, code).Scan(&leaked)
			if err != nil || leaked {
				t.Fatalf("secure input must stay out of approvals, chat and audit: %v", err)
			}
		})
	}
	var mailboxCount int
	if err := pool.QueryRow(t.Context(), `SELECT count(*) FROM mail_mailboxes WHERE tenant_id='tenant-a' AND owner_account_id=$1`, root.ID).Scan(&mailboxCount); err != nil || mailboxCount != 2 {
		t.Fatalf("expected one mailbox per confirmation: %d, %v", mailboxCount, err)
	}
}

func TestAITaskStopAfterOneMailboxCommit(t *testing.T) {
	handler, pool, root := iamFixture(t)
	owner := loginTenantIAM(t, handler, "root-admin", "tenant-a")
	code, continuations := taskMailboxModel(t, owner)
	before := continuations.Load()
	response := owner.request(t, "POST", "/api/ai/runs", map[string]any{
		"question": "Connect two IMAP mailboxes and check the saved configuration.", "sessionId": "stop-remaining",
	}, true)
	checkStatus(t, response, http.StatusCreated)
	parent := decodeBody[genai.AIRun](t, response)
	if len(parent.Invocations) != 2 || parent.Status != "awaiting_approval" {
		t.Fatal("missing original bookings")
	}
	first, pending := parent.Invocations[0].ApprovalID, parent.Invocations[1].ApprovalID
	confirm := func(id int64) *httptest.ResponseRecorder {
		return owner.request(t, "POST", "/api/capabilities/approvals/"+itoa(id)+"/decisions",
			map[string]any{"approve": true, "secureInput": map[string]string{"password": code}}, true)
	}
	committed := confirm(first)
	checkStatus(t, committed, http.StatusOK)
	if receipt := decodeBody[gencapability.CapabilityResult](t, committed); receipt.Status != "succeeded" || receipt.InvocationID != parent.Invocations[0].InvocationID {
		t.Fatal("first confirmation lost its original invocation")
	}
	task := taskTestGet(t, owner, parent.ID)
	checkIAMInvocation(t, owner.invoke(t, "ai.task.cancel", map[string]any{"runId": parent.ID, "revision": task.Revision}, true))
	checkStatus(t, confirm(pending), http.StatusConflict)
	after := taskTestGet(t, owner, parent.ID)
	if after.Status != "cancelled" || after.CanCancel || len(after.Items) != 2 || after.ChildRunID != 0 {
		t.Fatal("remaining work was not stopped")
	}
	for _, item := range after.Items {
		if item.CanAct || !(item.ApprovalID == first && item.Status == "succeeded" || item.ApprovalID == pending && item.Status == "cancelled") {
			t.Fatal("withdrawal changed the wrong receipt")
		}
	}
	for range 2 {
		r := owner.request(t, "POST", "/api/ai/runs/"+itoa(parent.ID)+"/continue-after-approvals", nil, true)
		checkStatus(t, r, http.StatusOK)
		if decodeBody[genai.AIApprovalContinuation](t, r).Run != nil || continuations.Load() != before {
			t.Fatal("stopped work resumed")
		}
	}
	var count, active int
	err := pool.QueryRow(t.Context(), `SELECT count(*),
			(SELECT count(*) FROM cap_approvals WHERE id=$2 AND status IN ('pending','approved'))
			FROM mail_mailboxes WHERE tenant_id='tenant-a' AND owner_account_id=$1`, root.ID, pending).Scan(&count, &active)
	if err != nil || count != 1 || active != 0 {
		t.Fatalf("unexpected writes or pending approvals after stop: mailboxes=%d active=%d err=%v", count, active, err)
	}
}
