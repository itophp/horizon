//go:build integration

package tests

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"

	"horizon/deployment"
	genai "horizon/foundation/gen/ai"
	gencapability "horizon/foundation/gen/capability"
	genidentity "horizon/foundation/gen/identity"
	"horizon/foundation/system/identity"
)

func TestWorkbenchPublishedAgentIsPinnedAndTenantScoped(t *testing.T) {
	handler, pool, admin := iamFixture(t)
	owner := loginTenantIAM(t, handler, admin.Username, "tenant-a")
	const firstInstruction = "Use the first published instructions."
	latestInstruction := strings.Repeat("指令", 2500) + "Use the latest published instructions."
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var request struct {
			Stream   bool
			Messages []struct{ Role, Content string }
			Tools    []struct{ Function struct{ Name string } }
		}
		if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
			t.Error(err)
			http.Error(w, "invalid request", http.StatusBadRequest)
			return
		}
		instruction := firstInstruction
		if request.Stream {
			instruction = latestInstruction
		}
		found := false
		for _, message := range request.Messages {
			found = found || message.Role == "system" && strings.Contains(message.Content, instruction)
		}
		if !found || len(request.Tools) != 1 || request.Tools[0].Function.Name != "example_record_list" {
			t.Errorf("selected instructions or tool allowlist missing: instruction=%v tools=%v", found, request.Tools)
		}
		if request.Stream {
			w.Header().Set("Content-Type", "text/event-stream")
			fmt.Fprint(w, "data: {\"id\":\"test\",\"object\":\"chat.completion.chunk\",\"choices\":[{\"index\":0,\"delta\":{\"role\":\"assistant\",\"content\":\"Agent ready.\"},\"finish_reason\":\"stop\"}]}\n\ndata: [DONE]\n\n")
			return
		}
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, `{"id":"test","choices":[{"index":0,"message":{"role":"assistant","content":"Agent ready."},"finish_reason":"stop"}]}`)
	}))
	defer upstream.Close()
	saveAIConfig(t, owner, 0, map[string]any{
		"agent.enabled": true, "aiModels.deepseek.baseUrl": upstream.URL + "/v1",
		"aiModels.deepseek.token": "test-only-token",
	})
	const agentID = "workbench-review"
	for index, instruction := range []string{firstInstruction, latestInstruction} {
		checkSucceeded(t, owner.invoke(t, "ai.config.agent.publish", map[string]any{
			"baseRevision": index + 1, "id": agentID, "instruction": instruction, "modelProfile": "",
			"tools": []string{"example.record.list@1.0.0"}, "maxIterations": 3,
		}, true))
	}
	config := decodeData[struct {
		Agents []struct{ Instruction string }
	}](t, owner.invoke(t, "ai.config.read", map[string]any{}, true))
	if len(config.Agents) != 2 || config.Agents[1].Instruction != latestInstruction {
		t.Fatal("AI configuration did not preserve the full published instruction")
	}
	status := owner.request(t, "GET", "/api/ai/status", nil, false)
	checkStatus(t, status, 200)
	options := decodeBody[genai.AIStatus](t, status).Agents
	if len(options) != 1 || options[0].Ref != agentID+"@2" || strings.Contains(status.Body.String(), latestInstruction) {
		t.Fatalf("unexpected published Agent projection: %s", status.Body)
	}
	start := func(client iamClient, path, ref string) *httptest.ResponseRecorder {
		return client.request(t, "POST", path, map[string]any{"question": "Check the records.", "agentRef": ref}, true)
	}
	result := start(owner, "/api/ai/runs", agentID+"@1")
	checkStatus(t, result, 201)
	run := decodeBody[genai.AIRun](t, result)
	if run.Agent != agentID || run.InstructionVersion != "1" || run.Status != "completed" {
		t.Fatalf("did not run the exact requested Agent version: %+v", run)
	}
	stream := start(owner, "/api/ai/runs/stream", agentID+"@2")
	checkStatus(t, stream, 200)
	if body := stream.Body.String(); !strings.Contains(body, `"kind":"completed"`) || !strings.Contains(body, `"instructionVersion":"2"`) {
		t.Fatalf("stream did not complete with the selected Agent version: %s", body)
	}
	if _, err := identity.BootstrapWithTenantProvisioning(t.Context(), pool, "tenant-b", "agent-tenant-admin", "TestOnly!2026Secure", deployment.ProvisionIdentityTenant); err != nil {
		t.Fatal(err)
	}
	foreign := loginTenantIAM(t, handler, "agent-tenant-admin", "tenant-b")
	foreignStatus := foreign.request(t, "GET", "/api/ai/status", nil, false)
	checkStatus(t, foreignStatus, 200)
	if len(decodeBody[genai.AIStatus](t, foreignStatus).Agents) != 0 {
		t.Fatalf("Agent leaked to another tenant: %s", foreignStatus.Body)
	}
	for _, path := range []string{"/api/ai/runs", "/api/ai/runs/stream"} {
		checkStatus(t, start(foreign, path, agentID+"@2"), 404)
		checkStatus(t, start(owner, path, agentID+"@3"), 404)
	}
}

func TestWorkbenchPublishedAgentConfirmsWritesAndResumesPinnedVersion(t *testing.T) {
	t.Run("selected tools", func(t *testing.T) { testWorkbenchPublishedAgentWrites(t, false) })
	t.Run("all eligible tools", func(t *testing.T) { testWorkbenchPublishedAgentWrites(t, true) })
}

func TestWorkbenchPublishedAgentUsesSessionProofForPlatformActions(t *testing.T) {
	handler, pool, admin := iamFixture(t, func(iam *identity.Service, _ *pgxpool.Pool, root *genidentity.AccountRecord) {
		operator, err := iam.PrincipalForTask(t.Context(), "tenant-a", root.ID)
		if err != nil {
			t.Fatal(err)
		}
		iam.ConfigurePlatformOperators([]string{operator.SubjectID})
	})
	owner := loginTenantIAM(t, handler, admin.Username, "tenant-a")
	const tenant, username = "workbench-tenant", "workspace-owner"
	const password, initial = "TestOnly!2026Secure", "IsolatedOwner!2026Secure"
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var chat taskTestChat
		if json.NewDecoder(r.Body).Decode(&chat) != nil || len(chat.Messages) == 0 {
			t.Error("missing model request")
			http.Error(w, "invalid", 400)
			return
		}
		last := chat.Messages[len(chat.Messages)-1]
		if last.Role == "tool" {
			if !strings.Contains(last.Content, "secure_input_pending") {
				t.Error("expected a proof-bound secure form")
			}
			taskTestReply(t, w, chat, "", nil, "Complete the secure form.")
			return
		}
		input := map[string]any{"targetTenantId": tenant, "reason": "Platform proof verification"}
		if last.Content == "identity.tenant.create" {
			input["target"] = username
		}
		taskTestReply(t, w, chat, last.Content, input, "")
	}))
	defer upstream.Close()
	saveAIConfig(t, owner, 0, map[string]any{
		"agent.enabled": true, "aiModels.deepseek.baseUrl": upstream.URL + "/v1", "aiModels.deepseek.token": "test-only-token",
	})
	checkSucceeded(t, owner.invoke(t, "ai.config.agent.publish", map[string]any{
		"baseRevision": 1, "id": "workspace-agent", "instruction": "Manage workspaces.", "modelProfile": "", "maxIterations": 3,
		"tools": []string{"identity.tenant.create@1.0.0", "identity.tenant.deactivate@1.0.0", "identity.tenant.restore@1.0.0"},
	}, true))
	for _, step := range []struct{ action, status string }{{"create", "active"}, {"deactivate", "inactive"}, {"restore", "active"}} {
		name := "identity.tenant." + step.action
		start := owner.request(t, "POST", "/api/ai/runs", map[string]any{
			"agentRef": "workspace-agent@1", "sessionId": "platform-" + step.action, "question": name,
		}, true)
		checkStatus(t, start, http.StatusCreated)
		cards := decodeBody[[]gencapability.CapabilityApproval](t, owner.request(t, "GET", "/api/capabilities/approvals", nil, false))
		if len(cards) != 1 || cards[0].Capability != name || !slices.Contains(cards[0].SecureFields, "password") ||
			!slices.Contains(cards[0].SecureFields, "?factor") || slices.Contains(cards[0].SecureFields, "proof") ||
			slices.Contains(cards[0].SecureFields, "initialPassword") != (step.action == "create") {
			t.Fatalf("%s did not request the correct proof and action controls", name)
		}
		path := "/api/capabilities/approvals/" + itoa(cards[0].ID) + "/decisions"
		values := map[string]string{"password": password, "proof": strings.Repeat("a", 64)}
		if step.action == "create" {
			values["initialPassword"] = initial
		}
		decision := map[string]any{"approve": true, "secureInput": values}
		checkStatus(t, owner.request(t, "POST", path, decision, true), http.StatusBadRequest)
		delete(values, "proof")
		checkSucceeded(t, owner.request(t, "POST", path, decision, true))
		var status string
		if err := pool.QueryRow(t.Context(), `SELECT status FROM iam_tenants WHERE id=$1`, tenant).Scan(&status); err != nil || status != step.status {
			t.Fatalf("%s did not persist the expected workspace state: %s %v", name, status, err)
		}
	}
	var generated, unused int
	if err := pool.QueryRow(t.Context(), `SELECT
		(SELECT count(*) FROM cap_invocations WHERE tenant_id='tenant-a' AND capability='identity.principal.reauthenticate'
		 AND status='succeeded' AND origin='human-ui' AND NOT (result ? 'data' AND result->>'data' IS NOT NULL)),
		(SELECT count(*) FROM iam_reauthentication_proofs WHERE tenant_id='tenant-a')`).Scan(&generated, &unused); err != nil || generated != 3 || unused != 0 {
		t.Fatalf("expected one consumed proof per workspace operation: generated=%d unused=%d err=%v", generated, unused, err)
	}
	client := iamClient{handler: deploymentForTenant(handler, tenant)}
	checkStatus(t, client.request(t, "POST", "/api/auth/login", map[string]string{"username": username, "password": initial}, false), http.StatusOK)
}

func TestWorkbenchPublishedAgentDeliversMCPCredentialOnlyToOriginalSession(t *testing.T) {
	handler, pool, admin := iamFixture(t)
	owner := loginTenantIAM(t, handler, admin.Username, "tenant-a")
	const password = "TestOnly!2026Secure"
	const ref = "mcp.token.create@1.0.0"
	const grant = "project.list@1.0.0"
	const name = "Scoped test credential"
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var raw json.RawMessage
		var chat taskTestChat
		if json.NewDecoder(r.Body).Decode(&raw) != nil || json.Unmarshal(raw, &chat) != nil || len(chat.Messages) == 0 {
			t.Error("missing model request")
			http.Error(w, "invalid", 400)
			return
		}
		if strings.Contains(string(raw), password) || strings.Contains(string(raw), "amcp_") {
			t.Error("credential reached the model")
		}
		var request struct {
			Tools []struct {
				Function struct {
					Description string
					Parameters  struct{ Properties map[string]any }
				}
			}
		}
		if json.Unmarshal(raw, &request) != nil || len(chat.Tools) != 1 || chat.Tools[0].Function.Name != "mcp_token_create" {
			t.Error("published credential tool unavailable")
			http.Error(w, "invalid", 400)
			return
		}
		tool := request.Tools[0].Function
		fields := tool.Parameters.Properties
		if fields["name"] == nil || fields["days"] == nil || fields["allowedCapabilities"] == nil || fields["password"] != nil || !strings.Contains(tool.Description, "secure form") {
			t.Error("credential tool must expose public inputs and direct secrets to the original session")
		}
		last := chat.Messages[len(chat.Messages)-1]
		switch {
		case strings.Contains(last.Content, `"outcomes":`):
			if !strings.Contains(last.Content, `"status":"succeeded"`) || !strings.Contains(last.Content, "mcp.token.create") || strings.Contains(last.Content, `"arguments":`) {
				t.Error("continuation must receive only the verified receipt")
			}
			taskTestReply(t, w, chat, "", nil, "Credential delivered.")
		case last.Role == "tool":
			if !strings.Contains(last.Content, "secure_input_pending") {
				t.Error("expected the secure form to be pending")
			}
			taskTestReply(t, w, chat, "", nil, "Complete the secure form.")
		default:
			taskTestReply(t, w, chat, "mcp.token.create", map[string]any{"name": name, "days": 1, "allowedCapabilities": []string{grant}}, "")
		}
	}))
	defer upstream.Close()
	saveAIConfig(t, owner, 0, map[string]any{
		"agent.enabled": true, "aiModels.deepseek.baseUrl": upstream.URL + "/v1", "aiModels.deepseek.token": "test-only-token",
	})
	options := owner.invoke(t, "ai.config.read", map[string]any{"toolSearch": map[string]any{"refs": []string{ref}}}, true)
	checkSucceeded(t, options)
	if !strings.Contains(options.Body.String(), "mcp.token.create") {
		t.Fatal("interactive tool picker omitted an authorized credential action")
	}
	checkSucceeded(t, owner.invoke(t, "ai.config.agent.publish", map[string]any{
		"baseRevision": 1, "id": "credential-agent", "instruction": "Issue a scoped credential.", "modelProfile": "", "tools": []string{ref}, "maxIterations": 3,
	}, true))
	start := owner.request(t, "POST", "/api/ai/runs", map[string]any{
		"agentRef": "credential-agent@1", "sessionId": "scoped-issuance", "question": "Issue a credential for listing projects only.",
	}, true)
	checkStatus(t, start, http.StatusCreated)
	run := decodeBody[genai.AIRun](t, start)
	cards := decodeBody[[]gencapability.CapabilityApproval](t, owner.request(t, "GET", "/api/capabilities/approvals", nil, false))
	if run.Status != "awaiting_approval" || len(cards) != 1 || cards[0].Capability != "mcp.token.create" ||
		!slices.Contains(cards[0].SecureFields, "password") || !slices.Contains(cards[0].SecureFields, "$receive") {
		t.Fatal("missing original-session credential controls")
	}
	path := "/api/capabilities/approvals/" + itoa(cards[0].ID) + "/decisions"
	decision := map[string]any{"approve": true, "secureInput": map[string]string{"password": password}}
	other := loginTenantIAM(t, handler, admin.Username, "tenant-a")
	if denied := other.request(t, "POST", path, decision, true); denied.Code != http.StatusForbidden || strings.Contains(denied.Body.String(), "amcp_") {
		t.Fatal("another session could receive the credential")
	}
	issued := owner.request(t, "POST", path, decision, true)
	var response struct {
		Status, InvocationID, ErrorCode string
		Data                            struct{ Secret string }
	}
	if json.Unmarshal(issued.Body.Bytes(), &response) != nil || issued.Code != http.StatusOK || response.Status != "succeeded" ||
		response.InvocationID != cards[0].InvocationID || !strings.HasPrefix(response.Data.Secret, "amcp_") {
		t.Fatalf("secure delivery failed, HTTP=%d code=%s", issued.Code, response.ErrorCode)
	}
	if replay := owner.request(t, "POST", path, decision, true); replay.Code != http.StatusConflict || strings.Contains(replay.Body.String(), response.Data.Secret) {
		t.Fatal("a settled decision could issue the credential again")
	}
	continued := owner.request(t, "POST", "/api/ai/runs/"+itoa(run.ID)+"/continue-after-approvals", nil, true)
	if continued.Code != http.StatusOK || strings.Contains(continued.Body.String(), response.Data.Secret) || !strings.Contains(continued.Body.String(), "Credential delivered.") {
		t.Fatal("failed to continue from the delivery receipt")
	}
	var tokens int
	var stored string
	if err := pool.QueryRow(t.Context(), `SELECT count(*) FROM mcp_tokens WHERE tenant_id='tenant-a' AND account_id=$1 AND name=$2 AND allowed_capabilities=ARRAY[$3]::text[]`, admin.ID, name, grant).Scan(&tokens); err != nil || tokens != 1 {
		t.Fatalf("expected exactly one credential with the requested scope: %d %v", tokens, err)
	}
	if err := pool.QueryRow(t.Context(), `SELECT concat(i.input,i.result,a.arguments) FROM cap_invocations i JOIN cap_approvals a ON a.id=i.approval_id AND a.tenant_id=i.tenant_id WHERE i.tenant_id='tenant-a' AND i.invocation_id=$1 AND i.status='succeeded'`, response.InvocationID).Scan(&stored); err != nil || strings.Contains(stored, response.Data.Secret) || strings.Contains(stored, password) {
		t.Fatalf("credential appeared in a durable receipt or receipt missing: %v", err)
	}
}

func testWorkbenchPublishedAgentWrites(t *testing.T, allTools bool) {
	t.Helper()
	handler, pool, admin := iamFixture(t)
	owner := loginTenantIAM(t, handler, admin.Username, "tenant-a")
	const username = "agent-created-account"
	const password = "IsolatedAgentAccount!2026"
	const originalInstruction = "Use the original Agent configuration."
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var request struct {
			Messages []struct {
				Role, Content string
				ToolCallID    string `json:"tool_call_id"`
			}
			Tools []struct{ Function struct{ Name string } }
		}
		if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
			t.Error(err)
			http.Error(w, "invalid request", http.StatusBadRequest)
			return
		}
		tools := map[string]bool{}
		for _, item := range request.Tools {
			tools[item.Function.Name] = true
		}
		if !tools["identity_account_create"] || (!allTools && tools["identity_account_delete"]) {
			t.Errorf("incorrect workbench write tools, got %v", tools)
		}
		if (allTools && (!tools["identity_accounts_read"] || !tools["tool_search"] || len(tools) > 20)) || (!allTools && len(tools) != 2) {
			t.Errorf("incorrect workbench tool scope, got %v", tools)
		}
		w.Header().Set("Content-Type", "application/json")
		searched := false
		for _, message := range request.Messages {
			if message.ToolCallID == "find-notify" {
				searched = true
				if !strings.Contains(message.Content, "notification.send") {
					t.Error("published Agent did not find its authorized write tool")
				}
			}
		}
		if allTools && !searched {
			modelSearch(t, w, "find-notify", "notification.send")
			return
		}
		if !tools["notification_send"] {
			t.Errorf("workbench tool missing after discovery: %v", tools)
		}
		for _, message := range request.Messages {
			if strings.Contains(message.Content, password) {
				t.Error("secure form password reached the model")
			}
			if message.Role == "system" && (!strings.Contains(message.Content, originalInstruction) || strings.Contains(message.Content, "permissions: none")) {
				t.Error("wrong Agent instruction or misleading permission context")
			}
		}
		for _, message := range request.Messages {
			if strings.Contains(message.Content, `"outcomes":`) {
				if !strings.Contains(message.Content, `"status":"succeeded"`) {
					t.Error("confirmed write outcome missing from continuation")
				}
				fmt.Fprint(w, `{"id":"done","choices":[{"index":0,"message":{"role":"assistant","content":"Account created."},"finish_reason":"stop"}]}`)
				return
			}
			if message.Role == "tool" && message.ToolCallID != "find-notify" {
				if !strings.Contains(message.Content, "secure_input_pending") {
					t.Errorf("expected pending secure input, got %s", message.Content)
				}
				fmt.Fprint(w, `{"id":"pending","choices":[{"index":0,"message":{"role":"assistant","content":"Complete the secure form."},"finish_reason":"stop"}]}`)
				return
			}
		}
		fmt.Fprint(w, `{"id":"call","choices":[{"index":0,"finish_reason":"tool_calls","message":{"role":"assistant","tool_calls":[{"id":"create","type":"function","function":{"name":"identity_account_create","arguments":"{\"username\":\"`+username+`\",\"fullName\":\"Agent Test\",\"initialStatus\":\"active\"}"}}]}}]}`)
	}))
	defer upstream.Close()
	saveAIConfig(t, owner, 0, map[string]any{
		"agent.enabled": true, "aiModels.deepseek.baseUrl": upstream.URL + "/v1", "aiModels.deepseek.token": "test-only-token",
	})
	options := owner.invoke(t, "ai.config.read", map[string]any{"toolSearch": map[string]any{"refs": []string{"identity.account.create@1.0.0", "notification.send@1.0.0", "identity.account.delete@1.0.0"}}}, true)
	checkSucceeded(t, options)
	if body := options.Body.String(); !strings.Contains(body, "identity.account.create") || !strings.Contains(body, "notification.send") || !strings.Contains(body, "identity.account.delete") {
		t.Fatalf("unexpected writes in the tool picker: %s", body)
	}
	const agentID = "workbench-write-test"
	publish := func(revision int, instruction string, tools []string, useAll bool) {
		checkSucceeded(t, owner.invoke(t, "ai.config.agent.publish", map[string]any{
			"baseRevision": revision, "id": agentID, "instruction": instruction, "modelProfile": "", "tools": tools,
			"allTools": useAll, "contextSources": []string{"workspace"}, "maxIterations": 3,
		}, true))
	}
	selected := []string{"identity.account.create@1.0.0", "notification.send@1.0.0"}
	if allTools {
		selected = []string{}
	}
	publish(1, originalInstruction, selected, allTools)
	response := owner.request(t, "POST", "/api/ai/runs", map[string]any{
		"agentRef": agentID + "@1", "sessionId": "workbench-write", "question": "Create an account.",
	}, true)
	checkStatus(t, response, http.StatusCreated)
	run := decodeBody[genai.AIRun](t, response)
	if run.Status != "awaiting_approval" || len(run.Invocations) != 1 {
		t.Fatalf("expected a pending write: %+v", run)
	}
	var exists bool
	accountExists := func() bool {
		t.Helper()
		if err := pool.QueryRow(t.Context(), `SELECT EXISTS(SELECT 1 FROM iam_accounts WHERE tenant_id='tenant-a' AND username=$1)`, username).Scan(&exists); err != nil {
			t.Fatal(err)
		}
		return exists
	}
	if accountExists() {
		t.Fatal("account created before confirmation")
	}
	cards := decodeBody[[]gencapability.CapabilityApproval](t, owner.request(t, "GET", "/api/capabilities/approvals", nil, false))
	if len(cards) != 1 || len(cards[0].SecureFields) != 1 || cards[0].SecureFields[0] != "password" {
		t.Fatalf("expected a session-bound password field: %+v", cards)
	}
	decisionPath := "/api/capabilities/approvals/" + itoa(cards[0].ID) + "/decisions"
	decision := map[string]any{"approve": true, "secureInput": map[string]string{"password": password}}
	otherSession := loginTenantIAM(t, handler, admin.Username, "tenant-a")
	checkStatus(t, otherSession.request(t, "POST", decisionPath, decision, true), http.StatusForbidden)
	checkSucceeded(t, owner.request(t, "POST", decisionPath, decision, true))
	if !accountExists() {
		t.Fatal("confirmed account creation did not persist")
	}
	publish(2, "Use the newer configuration.", []string{"identity.accounts.read@1.0.0"}, false)
	continued := owner.request(t, "POST", "/api/ai/runs/"+itoa(run.ID)+"/continue-after-approvals", nil, true)
	checkStatus(t, continued, http.StatusOK)
	child := decodeBody[genai.AIApprovalContinuation](t, continued).Run
	if child == nil || child.Agent != agentID || child.InstructionVersion != "1" || child.Answer != "Account created." {
		t.Fatalf("continuation did not use the pinned Agent: %+v", child)
	}
}
