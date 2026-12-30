//go:build integration

package tests

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/cloudwego/eino/components/tool"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
	"golang.org/x/time/rate"

	"horizon/deployment"
	"horizon/foundation/ai/configuration"
	"horizon/foundation/ai/tools"
	genai "horizon/foundation/gen/ai"
	gen "horizon/foundation/gen/capability"
	genidentity "horizon/foundation/gen/identity"
	businessmcp "horizon/foundation/integrations/mcp"
	"horizon/foundation/kernel/capability/contracts"
	"horizon/foundation/kernel/capability/gateway"
	"horizon/foundation/kernel/policy"
	"horizon/foundation/runtime/app"
	"horizon/foundation/runtime/transport"
	"horizon/foundation/system/governance"
	"horizon/foundation/system/identity"
)

// Catalog parity sends many requests through one token. Pace the client at
// the real 120/minute limit, allowing headroom in the server's 30-call burst
// for transport timing. Never retry a rejection or change the server limits.
type channelTransport struct {
	workflowBearer
	pace *rate.Limiter
}

func (c channelTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	if err := c.pace.Wait(r.Context()); err != nil {
		return nil, err
	}
	return c.workflowBearer.RoundTrip(r)
}

func connectMCP(t *testing.T, handler http.Handler, actor iamClient) *sdk.ClientSession {
	t.Helper()
	token := decodeData[businessmcp.MCPTokenCreated](t, actor.invoke(t, "mcp.token.create", map[string]any{
		"name": "channel-test", "password": "TestOnly!2026Secure", "days": 1,
	}, true))
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	transport := channelTransport{workflowBearer{token: token.Secret}, rate.NewLimiter(2, 28)}
	client, err := sdk.NewClient(&sdk.Implementation{Name: "channel-test", Version: "1"}, nil).Connect(t.Context(),
		&sdk.StreamableClientTransport{Endpoint: server.URL + "/mcp", HTTPClient: &http.Client{Transport: transport, Timeout: 30 * time.Second}, DisableStandaloneSSE: true, MaxRetries: -1}, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = client.Close() })
	return client
}

func mcpDirectory(t *testing.T, ctx context.Context, client *sdk.ClientSession) map[string]*sdk.Tool {
	t.Helper()
	remote := map[string]*sdk.Tool{}
	params := &sdk.ListToolsParams{}
	for {
		list, err := client.ListTools(ctx, params)
		if err != nil {
			t.Fatal(err)
		}
		for _, def := range list.Tools {
			if remote[def.Name] != nil {
				t.Fatalf("duplicate MCP tool %q", def.Name)
			}
			remote[def.Name] = def
		}
		if list.NextCursor == "" {
			break
		}
		params.Cursor = list.NextCursor
	}
	return remote
}

func channelAgentTools(t *testing.T, ctx context.Context, dispatcher *gateway.Gateway, task gateway.TaskReference) map[string]tool.InvokableTool {
	t.Helper()
	base, err := (&tools.Adapter{Gateway: dispatcher, Task: task}).Tools(ctx)
	if err != nil {
		t.Fatal(err)
	}
	index := map[string]tool.InvokableTool{}
	for _, item := range base {
		info, e := item.Info(ctx)
		if e != nil {
			t.Fatal(e)
		}
		if index[info.Name] != nil {
			t.Fatalf("duplicate Agent tool %q", info.Name)
		}
		index[info.Name] = item.(tool.InvokableTool)
	}
	return index
}

func (evidence channelEvidence) channelCatalog(t *testing.T, ctx context.Context, owner iamClient, dispatcher *gateway.Gateway, client *sdk.ClientSession, reader bool) map[string]tool.InvokableTool {
	t.Helper()
	response := owner.request(t, "GET", "/api/capabilities", nil, false)
	checkStatus(t, response, http.StatusOK)
	page := map[string]string{}
	for _, d := range decodeBody[[]*gen.CapabilityContract](t, response) {
		if _, dup := page[d.Name]; dup {
			t.Fatal("duplicate web action", d.Name)
		}
		page[d.Name] = d.Version
	}
	human, err := dispatcher.Definitions(ctx)
	if err != nil || len(page) != len(human) {
		t.Fatalf("human catalog mismatch %d/%d: %v", len(page), len(human), err)
	}
	p, err := identity.Current(ctx)
	if err != nil {
		t.Fatal(err)
	}
	task := gateway.TaskReference{RunID: 101, TenantID: p.TenantID, AccountID: p.Account.ID, IdentityBindingID: p.IdentityBindingID}
	taskCtx := gateway.WithTaskReference(ctx, task)
	agent, err := dispatcher.AgentDefinitions(taskCtx)
	if err != nil {
		t.Fatal(err)
	}
	versions := map[string]string{}
	refs := make([]string, 0, len(human))
	for _, d := range agent {
		versions[d.Name] = d.Version
		if !d.AllowsOrigin(contracts.OriginHumanUI) {
			if d.Name != "ai.task.request" || !slices.Equal(d.AllowedOrigins, []contracts.Origin{contracts.OriginAgent}) || !slices.Contains(d.Tags, contracts.TagSessionRequired) || page[d.Name] != "" {
				t.Fatalf("unexpected agent-only entry %s", d.Key())
			}
			refs = append(refs, d.Key())
		}
	}
	caller := contracts.Caller{Grants: p.Effective(), RestrictAdmin: true}
	for _, d := range human {
		if page[d.Name] != d.Version || !d.AllowsOrigin(contracts.OriginHumanUI) || slices.Contains(d.Tags, "internal-only") || slices.Contains(d.Tags, "system-only") || slices.Contains(d.Tags, "durable-system") || slices.Contains(d.Tags, identity.PlatformOperatorTag) {
			t.Errorf("not a tenant-admin action: %s", d.Key())
		}
		refs = append(refs, d.Key())
		if d.Name == "navigation.menu.order" {
			if d.Version != "2.0.0" || !p.Can(d.Name) || versions[d.Name] != "1.0.0" || !slices.Equal(d.AllowedOrigins, []contracts.Origin{contracts.OriginHumanUI}) {
				t.Errorf("unexpected tenant menu edit policy: %s %s", d.Key(), versions[d.Name])
			}
			refs = append(refs, "navigation.menu.order@1.0.0")
			continue
		}
		if d.Name == "navigation.menu.read" {
			if d.Version != "3.0.0" || !d.AllowsOrigin(contracts.OriginHumanUI) || d.AllowsOrigin(contracts.OriginAgent) ||
				(p.Can(d.Name) && versions[d.Name] != "1.0.0") || (!p.Can(d.Name) && versions[d.Name] != "") {
				t.Errorf("bootstrap shadowed the authorized menu: %s %s", d.Key(), versions[d.Name])
			}
			continue
		}

		if d.Name == "application.runtime.tableColumns.suggest" {
			if !slices.Equal(d.AllowedOrigins, []contracts.Origin{contracts.OriginHumanUI}) || d.Authorization != contracts.AuthorizationAuthenticated || !d.TransientResult || !d.ReadOnly || versions[d.Name] != "" {
				t.Fatalf("unexpected AI column draft policy %s", d.Key())
			}
			continue
		}
		if !d.AllowsOrigin(contracts.OriginAgent) {
			browserOnly := []string{
				"mcp.capability.options",
				"navigation.menu.visit",
				"navigation.home.read", "navigation.home.save", "navigation.home.widget", "navigation.home.propose",
				"ai.task.choose", "ai.task.cancel", "ai.team.get", "ai.team.cancel",
				"ai.job.start", "ai.job.get", "ai.job.list", "ai.job.cancel", "ai.job.retry",
			}
			if !slices.Contains(browserOnly, d.Name) || !slices.Equal(d.AllowedOrigins, []contracts.Origin{contracts.OriginHumanUI}) || versions[d.Name] != "" || !slices.Contains(d.Tags, contracts.TagSessionRequired) {
				t.Fatalf("unexpected browser-only action %s", d.Key())
			}
			continue
		}
		decision := policy.Admit(d, caller, contracts.OriginAgent)
		protected := d.Output.HasConfidentialFields() || d.Input.NeedsConfidentialInput(contracts.Input{}) && (len(d.SecureInputFields) == 0 || slices.Contains(d.Tags, contracts.TagWorkbenchWrite))
		resumeWithoutSession := decision.Approval != contracts.ApprovalAuto && (slices.Contains(d.Tags, contracts.TagSessionRequired) || d.TransientResult && !d.ReadOnly)
		if slices.Contains(d.Tags, contracts.TagPrivateContext) || protected || resumeWithoutSession || !decision.Allowed {
			if versions[d.Name] != "" {
				t.Errorf("unusable Agent definition %s", d.Key())
			}
			continue
		}
		if versions[d.Name] != d.Version {
			t.Errorf("authorized shared action %s missing from Agent (got %q)", d.Key(), versions[d.Name])
		}
	}
	if version := versions["navigation.menu.read"]; version != "" {
		// The web catalog pins the human bootstrap projection, not the
		// independent management version.
		refs = append(refs, "navigation.menu.read@"+version)
	}
	pinned, err := dispatcher.AgentDefinitionsFor(taskCtx, refs)
	if err != nil {
		t.Fatal(err)
	}
	if len(pinned) != len(agent) {
		t.Fatalf("eligible pinned Agent tools %d, expected %d", len(pinned), len(agent))
	}
	for _, d := range pinned {
		if versions[d.Name] != d.Version {
			t.Fatalf("pinned tool escaped active policy: %s", d.Key())
		}
	}
	index := channelAgentTools(t, ctx, dispatcher, task)
	remote := mcpDirectory(t, ctx, client)
	advertised := decodeData[[]string](t, owner.invoke(t, "mcp.capability.list", map[string]any{}, true))
	names := make([]string, 0, len(remote))
	for name := range remote {
		names = append(names, name)
	}
	slices.Sort(names)
	slices.Sort(advertised)
	if !slices.Equal(names, advertised) {
		t.Fatalf("personal MCP directory disagrees with tools/list (%d vs %d)", len(advertised), len(names))
	}
	expectedRemote := 0
	for _, d := range agent {
		name := d.ToolName()
		if index[name] == nil || (page[d.Name] == "" && d.Name != "ai.task.request") {
			t.Fatalf("unmatched Agent tool %s", d.Key())
		}
		checkToolInput(t, ctx, d, index[name], remote[name])
		if len(d.SecureInputFields) > 0 || slices.Contains(d.Tags, contracts.TagSessionRequired) {
			if remote[name] != nil {
				t.Fatalf("MCP advertised browser-dependent %s", d.Key())
			}
			continue
		}
		expectedRemote++
		if remote[name] == nil {
			t.Fatalf("MCP tool missing %s", d.Key())
		}
	}
	if len(index) != len(agent) || len(remote) != expectedRemote {
		t.Fatalf("unexpected tools Agent %d/%d MCP %d/%d", len(index), len(agent), len(remote), expectedRemote)
	}
	workspace := owner.request(t, http.MethodGet, "/api/ai/status", nil, false)
	checkStatus(t, workspace, http.StatusOK)
	status := decodeBody[genai.AIStatus](t, workspace)
	if status.CapabilityCount != len(index) {
		t.Fatalf("workspace shows %d capabilities but the eligible set contains %d", status.CapabilityCount, len(index))
	}
	evidence.compareChannels(t, reader, page, agent, remote)
	t.Logf("discovery human=%d Agent=%d MCP=%d", len(page), len(index), len(remote))
	return index
}

func checkToolInput(t *testing.T, ctx context.Context, d contracts.Definition, local tool.InvokableTool, remote *sdk.Tool) {
	t.Helper()
	info, err := local.Info(ctx)
	if err != nil {
		t.Fatal(err)
	}
	input, err := info.ParamsOneOf.ToJSONSchema()
	if err != nil {
		t.Fatal(err)
	}
	normalize := func(value any) any {
		t.Helper()
		b, err := json.Marshal(value)
		if err != nil {
			t.Fatal(err)
		}
		var obj any
		if err = json.Unmarshal(b, &obj); err != nil {
			t.Fatal(err)
		}
		return obj
	}
	model := d.Input.ModelInput()
	if d.Name == "ai.config.read" {
		for _, key := range []string{"toolSearch", "agentSearch"} {
			if d.Input.Properties[key] == nil || model.Properties[key] != nil {
				t.Fatalf("%s: %s must only be advertised to the configuration UI", d.Key(), key)
			}
		}
	}
	want := normalize(model)
	if !reflect.DeepEqual(normalize(input), want) {
		t.Fatalf("Eino input schema diverges for %s", d.Key())
	}
	if remote != nil && !reflect.DeepEqual(normalize(remote.InputSchema), want) {
		t.Fatalf("MCP input schema diverges for %s", d.Key())
	}
}

func agentCall(t *testing.T, ctx context.Context, index map[string]tool.InvokableTool, name string, args contracts.Input) contracts.Result {
	t.Helper()
	if index[name] == nil {
		t.Fatal("undiscoverable Agent action", name)
	}
	body, err := json.Marshal(args)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := index[name].InvokableRun(ctx, string(body))
	if err != nil {
		t.Fatal(err)
	}
	var result contracts.Result
	if err = json.Unmarshal([]byte(raw), &result); err != nil {
		t.Fatal(err)
	}
	return result
}

func remoteCall(t *testing.T, ctx context.Context, client *sdk.ClientSession, name string, args contracts.Input, key string) contracts.Result {
	t.Helper()
	req := &sdk.CallToolParams{Name: name, Arguments: args}
	if key != "" {
		req.Meta = sdk.Meta{"idempotencyKey": key}
	}
	res, err := client.CallTool(ctx, req)
	if err != nil {
		t.Fatal(err)
	}
	if res.IsError {
		t.Fatalf("MCP rejected %s", name)
	}
	return decodePayload[contracts.Result](t, res.StructuredContent)
}

func TestCapabilityChannelParity(t *testing.T) {
	_, pool, root := iamFixture(t)
	iam := identity.New(pool, false)
	core := governance.New(pool, iam, governance.Options{
		EncryptionKey: []byte("01234567890123456789012345678901"),
		StorageRoot:   t.TempDir(), PublicWorkspace: "tenant-a",
	})
	registration := deployment.Register(core)
	var dispatcher *gateway.Gateway
	registration.AttachGateway = append(registration.AttachGateway, func(g *gateway.Gateway) { dispatcher = g })
	handler, _ := transport.HandlerWithRegistration(app.System{}, core, registration, iam)
	owner := loginTenantIAM(t, handler, "root-admin", "tenant-a")
	principal, err := iam.Authenticate(t.Context(), owner.cookie.Value)
	if err != nil {
		t.Fatal(err)
	}
	ctx := identity.WithPrincipal(t.Context(), principal)
	remote := connectMCP(t, handler, owner)
	t.Run("discovery", func(t *testing.T) { checkDiscovery(t, ctx, dispatcher) })
	t.Run("authorized reads match declared result types", func(t *testing.T) {
		human, err := dispatcher.Definitions(ctx)
		if err != nil {
			t.Fatal(err)
		}
		byName := map[string]contracts.Definition{}
		for _, d := range human {
			byName[d.Name] = d
		}
		project := map[string]any{"applicationId": "projects"}
		for name, input := range map[string]map[string]any{
			"application.runtime.list": {}, "application.runtime.resolve": project,
			"application.runtime.page.resolve":   {"applicationId": "projects", "pageId": "project.list"},
			"application.runtime.definition.get": project, "application.runtime.definition.history": project,
			"application.runtime.definition.list": {}, "application.runtime.installation.list": {},
			"application.runtime.definition.baselines": project,
			"mcp.capability.list":                      {}, "file.list.read": {}, "file.drivers.read": {},
			"notification.audience.read": {}, "notification.delivery.read": {},
			"notification.inbox.read": {}, "notification.inbox.unread.count": {}, "notification.sent.read": {}, "knowledge.list": {},
		} {
			result := invokeCapability(t, owner, name, map[string]any{"input": input})
			if result.Status != "succeeded" {
				t.Errorf("%s %s", name, result.ErrorCode)
				continue
			}
			if err := byName[name].Output.ValidateValue(result.Data); err != nil {
				t.Errorf("%s response violates contract: %v", name, err)
			}
		}
	})
	evidence := channelExpectations(t, pool)
	index := evidence.channelCatalog(t, ctx, owner, dispatcher, remote, false)
	t.Run("published Agent scopes", func(t *testing.T) {
		task := gateway.TaskReference{RunID: 101, TenantID: principal.TenantID, AccountID: principal.Account.ID, IdentityBindingID: principal.IdentityBindingID}
		for _, workbench := range []bool{false, true} {
			task.WorkbenchAgent = workbench
			allow := configuration.ManagedToolAllowed
			if workbench {
				allow = configuration.WorkbenchToolAllowed
			}
			available, err := (&tools.Adapter{Gateway: dispatcher, Task: task, Allow: allow}).Tools(ctx)
			if err != nil {
				t.Fatal(err)
			}
			seen := map[string]bool{}
			for _, item := range available {
				info, e := item.Info(ctx)
				if e != nil {
					t.Fatal(e)
				}
				seen[info.Name] = true
			}
			if seen["identity_account_create"] != workbench || seen["notification_send"] != workbench || seen["mcp_connection_setCredential"] || !seen["project_get"] {
				t.Fatalf("unexpected tool set for published Agent, workbench=%t", workbench)
			}
		}
	})
	t.Run("session and result boundaries", func(t *testing.T) {
		for _, field := range []string{"toolSearch", "agentSearch"} {
			input := contracts.Input{field: map[string]any{"keyword": "project"}}
			checkSucceeded(t, owner.invoke(t, "ai.config.read", input, true))
			denied := agentCall(t, ctx, index, "ai_config_read", input)
			if denied.ErrorCode != "forbidden" || denied.Data != nil {
				t.Fatalf("non-UI %s was not denied: %s %s", field, denied.Status, denied.ErrorCode)
			}
			if response, e := remote.CallTool(ctx, &sdk.CallToolParams{Name: "ai_config_read", Arguments: input}); e == nil && !response.IsError {
				t.Fatalf("MCP accepted %s", field)
			}
		}
		// A task-principal resume cannot satisfy the active-session check.
		// Even a pinned call must not create an impossible confirmation card.
		result, err := dispatcher.Invoke(ctx, gateway.Request{
			Name: "identity.review.start", Version: "1.0.0", Origin: contracts.OriginAgent,
			Input: contracts.Input{}, IdempotencyKey: "session-only-review",
		})
		if contracts.Code(err) != "forbidden" || result != nil {
			t.Fatalf("unexpected session-only approval: %+v, %v", result, err)
		}
		var cards int
		if err = pool.QueryRow(ctx, `SELECT count(*) FROM cap_approvals WHERE tenant_id='tenant-a' AND capability='identity.review.start'`).Scan(&cards); err != nil || cards != 0 {
			t.Fatalf("unresumable approvals: %d, %v", cards, err)
		}
		sessionList := agentCall(t, ctx, index, "identity_session_list", contracts.Input{})
		if sessionList.Status != contracts.StatusSucceeded || sessionList.ErrorCode != "" || len(sessionList.Data.(map[string]any)["items"].([]any)) == 0 {
			t.Fatalf("interactive Agent has no session: %s %s", sessionList.Status, sessionList.ErrorCode)
		}
		if response, e := remote.CallTool(ctx, &sdk.CallToolParams{Name: "identity_session_list", Arguments: contracts.Input{}}); e == nil && !response.IsError {
			t.Fatal("session-only tool callable using an MCP token")
		}
		// The complete Runtime catalog exceeds both adapter limits. A caller
		// must still be able to identify and inspect the committed receipt.
		checkReceipt := func(result contracts.Result) {
			t.Helper()
			if result.Status != contracts.StatusSucceeded || result.InvocationID == "" || result.TraceID == "" || result.ErrorCode != "result_too_large" || result.Data != nil {
				t.Fatalf("unexpected receipt: %q %s %s", result.InvocationID, result.Status, result.ErrorCode)
			}
			checkStatus(t, owner.request(t, "GET", "/api/capabilities/history/"+result.InvocationID, nil, false), 200)
		}
		checkReceipt(agentCall(t, ctx, index, "application_runtime_list", contracts.Input{}))
		response, err := remote.CallTool(ctx, &sdk.CallToolParams{Name: "application_runtime_list", Arguments: contracts.Input{}})
		if err != nil || !response.IsError {
			t.Fatalf("large MCP result: %v", err)
		}
		checkReceipt(decodePayload[contracts.Result](t, response.StructuredContent))
	})
	t.Run("large file with current authorization", func(t *testing.T) {
		testFileContentPages(t, ctx, pool, owner, principal.Account.ID, index, remote, handler)
	})
	t.Run("authorized Runtime fragments", func(t *testing.T) {
		readRuntimeFragments(t, ctx, owner, index, remote)
	})
	t.Run("bounded catalog reads", func(t *testing.T) {
		testChannelPages(t, ctx, owner, index, remote)
	})
	t.Run("execution record cursor stays stable across channels", func(t *testing.T) {
		// The next two lookups create more invocation records. Neither may
		// move the page anchored by the first call.
		first := agentCall(t, ctx, index, "execution_plan_records", contracts.Input{"limit": 1})
		cursor := recordPageCursor(t, first)
		args := contracts.Input{"limit": 1, "beforeInvocationId": cursor}
		second := remoteCall(t, ctx, remote, "execution_plan_records", args, "")
		if recordPageCursor(t, second) == cursor {
			t.Fatal("cursor did not advance")
		}
		web := invokeCapability(t, owner, "execution.plan.records", map[string]any{"input": args})
		if web.Status != "succeeded" || !reflect.DeepEqual(web.Data, second.Data) {
			t.Fatalf("anchored page differs on web: %s", web.ErrorCode)
		}
	})
	t.Run("read write approval and idempotency", func(t *testing.T) {
		call := func(name string, input contracts.Input) contracts.Result {
			return agentCall(t, ctx, index, name, input)
		}
		create := func(title string) contracts.Input { return contracts.Input{"title": title} }
		web := invokeCapability(t, owner, "example.record.create", map[string]any{"input": create("human"), "idempotencyKey": "web-create"})
		ai := call("example_record_create", create("agent"))
		mcp := remoteCall(t, ctx, remote, "example_record_create", create("remote"), "remote-create")
		if web.Status != "succeeded" || ai.Status != contracts.StatusSucceeded || mcp.Status != contracts.StatusSucceeded {
			t.Fatalf("creation %s %s %s", web.Status, ai.Status, mcp.Status)
		}
		if again := call("example_record_create", create("agent")); !again.Replayed || again.InvocationID != ai.InvocationID {
			t.Fatal("Agent write duplicated")
		}
		if again := remoteCall(t, ctx, remote, "example_record_create", create("remote"), "remote-create"); !again.Replayed || again.InvocationID != mcp.InvocationID {
			t.Fatal("MCP write duplicated")
		}
		for i, row := range []any{web.Data, ai.Data, mcp.Data} {
			input := contracts.Input{"id": row.(map[string]any)["id"]}
			want := invokeCapability(t, owner, "example.record.get", map[string]any{"input": input})
			got := call("example_record_get", input)
			other := remoteCall(t, ctx, remote, "example_record_get", input, "")
			if want.Status != "succeeded" || got.Status != contracts.StatusSucceeded || other.Status != contracts.StatusSucceeded || !reflect.DeepEqual(want.Data, got.Data) || !reflect.DeepEqual(want.Data, other.Data) {
				t.Fatal("different row projection", i)
			}
			if i == 0 {
				checkSucceeded(t, owner.invoke(t, "example.record.archive", input, true))
				continue
			}
			var pending contracts.Result
			if i == 1 {
				pending = call("example_record_archive", input)
			} else {
				pending = remoteCall(t, ctx, remote, "example_record_archive", input, "remote-archive")
			}
			if pending.Status != contracts.StatusAwaitingApproval || pending.ApprovalID == 0 {
				t.Fatalf("archive did not stop for confirmation: %s %s", pending.Status, pending.ErrorCode)
			}
			if current := call("example_record_get", input); !reflect.DeepEqual(current.Data, want.Data) {
				t.Fatal("record changed before approval")
			}
			decision := owner.request(t, "POST", fmt.Sprintf("/api/capabilities/approvals/%d/decisions", pending.ApprovalID), map[string]any{"approve": true}, true)
			checkStatus(t, decision, 200)
			approved := decodeBody[gen.CapabilityResult](t, decision)
			if approved.Status != "succeeded" || approved.InvocationID != pending.InvocationID {
				t.Fatal("approval lost the originating invocation", approved.Status, approved.ErrorCode)
			}
		}
	})
	t.Run("assignments", func(t *testing.T) {
		evidence.checkAssignments(t, ctx, pool, iam, dispatcher, owner, index, remote, principal.Account.ID)
	})
	t.Run("same durable project workflow", func(t *testing.T) {
		worker := projectHarnessForPool(t, pool, root)
		for _, channel := range []string{"web", "agent", "mcp"} {
			input := contracts.Input{"code": "CHANNEL-" + channel, "name": channel + " workflow"}
			call := func() contracts.Result {
				t.Helper()
				switch channel {
				case "web":
					response := owner.request(t, "POST", "/api/capabilities/project.create", map[string]any{"input": input, "idempotencyKey": "web-project"}, true)
					checkStatus(t, response, 200)
					return decodeBody[contracts.Result](t, response)
				case "agent":
					return agentCall(t, ctx, index, "project_create", input)
				default:
					return remoteCall(t, ctx, remote, "project_create", input, "remote-project")
				}
			}
			accepted := call()
			if accepted.Status != contracts.StatusExecuting || accepted.InvocationID == "" || accepted.Data != nil {
				t.Fatalf("%s did not accept the workflow: %s %s", channel, accepted.Status, accepted.ErrorCode)
			}
			if err := worker.engine.Tick(t.Context()); err != nil {
				t.Fatal(err)
			}
			completed := call()
			if completed.Status != contracts.StatusSucceeded || !completed.Replayed || completed.InvocationID != accepted.InvocationID || len(completed.EventIDs) != 1 {
				t.Fatalf("%s workflow completion: %s %s, replay=%t, events=%d", channel, completed.Status, completed.ErrorCode, completed.Replayed, len(completed.EventIDs))
			}
			var count int
			if err := pool.QueryRow(t.Context(), `SELECT count(*) FROM projects WHERE tenant_id='tenant-a' AND id=$1 AND code=$2`, rowID(t, &completed), input["code"]).Scan(&count); err != nil || count != 1 {
				t.Fatalf("%s project write: count %d error %v", channel, count, err)
			}
		}
	})
	t.Run("restricted account and revocation", func(t *testing.T) {
		created := decodeData[genidentity.AccountRecord](t, owner.invoke(t, "identity.account.create", map[string]any{"username": "channel-reader", "fullName": "Channel reader", "initialStatus": "active", "password": "TestOnly!2026Secure"}, true))
		seedTenantRole(t, pool, "tenant-a", "channel-base", root.ID, created.ID, []*genidentity.PermissionGrant{{Permission: "example.record.get", Effect: "allow", Scope: "OWN"}})
		seedTenantRole(t, pool, "tenant-a", "channel-list", root.ID, created.ID, []*genidentity.PermissionGrant{{Permission: "example.record.list", Effect: "allow", Scope: "ALL"}})
		reader := loginTenantIAM(t, handler, created.Username, "tenant-a")
		checkStatus(t, reader.request(t, http.MethodGet, "/api/ai/status", nil, false), http.StatusForbidden)
		seedTenantRole(t, pool, "tenant-a", "channel-assistant", root.ID, created.ID, []*genidentity.PermissionGrant{{Permission: "assistant:use", Effect: "allow", Scope: "ALL"}})
		reader = loginTenantIAM(t, handler, created.Username, "tenant-a")
		p, err := iam.Authenticate(t.Context(), reader.cookie.Value)
		if err != nil {
			t.Fatal(err)
		}
		rc := identity.WithPrincipal(t.Context(), p)
		mc := connectMCP(t, handler, reader)
		handles := evidence.channelCatalog(t, rc, reader, dispatcher, mc, true)
		assertUnknownTool(t, rc, mc, "example_record_create")
		assertUnknownTool(t, rc, mc, "project_task_assign")
		if handles["example_record_create"] != nil {
			t.Fatal("reader can discover write")
		}
		checkStatus(t, reader.invoke(t, "example.record.create", map[string]any{"title": "denied"}, true), http.StatusForbidden)
		if result := agentCall(t, rc, handles, "example_record_list", contracts.Input{}); result.Status != contracts.StatusSucceeded {
			t.Fatal(result.ErrorCode)
		}
		if result := remoteCall(t, rc, mc, "example_record_list", contracts.Input{}, ""); result.Status != contracts.StatusSucceeded {
			t.Fatal(result.ErrorCode)
		}
		tag, err := pool.Exec(t.Context(), `UPDATE iam_context_role_grants assignment SET revoked_at=now()
			FROM iam_roles role WHERE role.tenant_id='tenant-a' AND role.code='channel-list'
			AND assignment.tenant_id=role.tenant_id AND assignment.role_id=role.id AND assignment.revoked_at IS NULL`)
		if err != nil || tag.RowsAffected() != 1 {
			t.Fatalf("revoke role: %v", err)
		}
		checkStatus(t, reader.invoke(t, "example.record.list", map[string]any{}, true), http.StatusForbidden)
		if result := agentCall(t, rc, handles, "example_record_list", contracts.Input{}); result.ErrorCode != "forbidden" {
			t.Fatalf("old Agent handle usable after revoke: %s %s", result.Status, result.ErrorCode)
		}
		assertUnknownTool(t, rc, mc, "example_record_list")
		if _, found := mcpDirectory(t, rc, mc)["example_record_list"]; found {
			t.Fatal("revoked MCP action visible")
		}
		fresh, err := dispatcher.AgentDefinitions(rc)
		if err != nil {
			t.Fatal(err)
		}
		for _, d := range fresh {
			if d.Name == "example.record.list" {
				t.Fatal("revoked Agent tool visible")
			}
		}
		t.Run("temporary browser grant", func(t *testing.T) {
			testTemporaryChannelGrant(t, iam, dispatcher, owner, reader, mc)
		})
	})
}

func testTemporaryChannelGrant(t *testing.T, iam *identity.Service, dispatcher *gateway.Gateway, owner, reader iamClient, remote *sdk.ClientSession) {
	t.Helper()
	const name = "identity.accounts.read"
	const toolName = "identity_accounts_read"
	const path = "/api/admin/temporary-access"
	checkStatus(t, reader.invoke(t, name, contracts.Input{}, true), http.StatusForbidden)
	grants := []*genidentity.PermissionGrant{{Permission: name, Effect: "allow", Scope: "OWN"}}
	request := reader.request(t, http.MethodPost, path, &genidentity.RequestTemporaryAccessPayload{
		Grants: grants, Minutes: 30, Reason: "Review own account status",
	}, true)
	checkStatus(t, request, http.StatusOK)
	id := decodeBody[genidentity.TemporaryAccessRecord](t, request).ID
	review := owner.request(t, http.MethodPost, fmt.Sprintf("%s/%d/review", path, id), &genidentity.ReviewTemporaryAccessPayload{
		Decision: "approve", Minutes: 30, Grants: grants, Note: "Own account only",
	}, true)
	checkStatus(t, review, http.StatusOK)
	p, err := iam.Authenticate(t.Context(), reader.cookie.Value)
	if err != nil {
		t.Fatal(err)
	}
	ctx := identity.WithPrincipal(t.Context(), p)
	data := decodeData[struct{ Items []struct{ ID int64 } }](t, reader.invoke(t, name, contracts.Input{}, true))
	if len(data.Items) != 1 || data.Items[0].ID != p.Account.ID {
		t.Fatal("temporary grant did not isolate the current account")
	}
	human, err := dispatcher.Definitions(ctx)
	if err != nil || !slices.ContainsFunc(human, func(d contracts.Definition) bool { return d.Name == name }) {
		t.Fatalf("temporary grant missing from browser discovery: %v", err)
	}
	// Explicitly refresh a *browser* principal with the active lease. Both
	// dynamic and pinned Agent discovery must still project formal grants only.
	agent, err := dispatcher.AgentDefinitions(ctx)
	if err != nil || slices.ContainsFunc(agent, func(d contracts.Definition) bool { return d.Name == name }) {
		t.Fatalf("session grant visible in Agent discovery: %v", err)
	}
	pinned, err := dispatcher.AgentDefinitionsFor(ctx, []string{name + "@1.0.0"})
	if err != nil || len(pinned) != 0 {
		t.Fatalf("pinned tool inherited a temporary browser grant: %v", err)
	}
	result, err := dispatcher.Invoke(ctx, gateway.Request{Name: name, Version: "1.0.0", Origin: contracts.OriginAgent, Input: contracts.Input{}})
	if contracts.Code(err) != "forbidden" || result != nil {
		t.Fatalf("Agent used temporary browser grant: %v", err)
	}
	advertised := decodeData[[]string](t, reader.invoke(t, "mcp.capability.list", contracts.Input{}, true))
	if slices.Contains(advertised, toolName) || mcpDirectory(t, ctx, remote)[toolName] != nil {
		t.Fatal("session grant visible in personal MCP discovery")
	}
	if res, e := remote.CallTool(ctx, &sdk.CallToolParams{Name: toolName, Arguments: contracts.Input{}}); e == nil && !res.IsError {
		t.Fatal("MCP used temporary browser grant")
	}
	checkStatus(t, owner.request(t, http.MethodPost, fmt.Sprintf("%s/%d/revoke", path, id), nil, true), http.StatusOK)
	checkStatus(t, reader.invoke(t, name, contracts.Input{}, true), http.StatusForbidden)
}

func recordPageCursor(t *testing.T, result contracts.Result) string {
	t.Helper()
	if result.Status != contracts.StatusSucceeded || result.ErrorCode != "" {
		t.Fatalf("reading records: %s %s", result.Status, result.ErrorCode)
	}
	page := decodePayload[struct {
		Records                []struct{ InvocationID string }
		NextBeforeInvocationID string
	}](t, result.Data)
	if len(page.Records) != 1 || page.NextBeforeInvocationID == "" || page.NextBeforeInvocationID != page.Records[0].InvocationID {
		t.Fatal("record cursor does not identify the last visible row")
	}
	return page.NextBeforeInvocationID
}

// These reads exceed at least one channel's envelope on a newly provisioned
// tenant. Reassemble the full ordered result rather than checking only page 1.
func testChannelPages(t *testing.T, ctx context.Context, owner iamClient, index map[string]tool.InvokableTool, remote *sdk.ClientSession) {
	for _, tc := range []struct {
		name         string
		limit        int
		summary, mcp bool
	}{
		{"identity.roles.read", 15, false, false},
		{"identity.accounts.admin.read", 15, false, false},
		{"settings.workspace.read", 10, false, false},
		{"application.runtime.installation.list", 10, false, false},
		{"application.runtime.list", 4, true, false},
		{"application.runtime.list", 1, false, true},
	} {
		t.Run(fmt.Sprintf("%s/summary=%t/mcp=%t", tc.name, tc.summary, tc.mcp), func(t *testing.T) {
			input := contracts.Input{}
			if tc.summary {
				input["summaryOnly"] = true
			}
			full := invokeCapability(t, owner, tc.name, map[string]any{"input": input})
			if full.Status != "succeeded" {
				t.Fatal(full.ErrorCode)
			}
			want := full.Data.(map[string]any)
			maxLen := 0
			for _, v := range want {
				if items, ok := v.([]any); ok {
					maxLen = max(maxLen, len(items))
				}
			}
			if maxLen <= tc.limit {
				t.Fatalf("expected more than one page, got %d rows", maxLen)
			}
			name := contracts.Definition{Name: tc.name}.ToolName()
			for offset := 0; offset < maxLen; offset += tc.limit {
				input["page"] = map[string]any{"offset": offset, "limit": tc.limit}
				var got contracts.Result
				if tc.mcp {
					got = remoteCall(t, ctx, remote, name, input, "")
				} else {
					got = agentCall(t, ctx, index, name, input)
				}
				if got.Status != contracts.StatusSucceeded || got.ErrorCode != "" {
					t.Fatalf("page %d: %s %s", offset, got.Status, got.ErrorCode)
				}
				expected := map[string]any{}
				for k, v := range want {
					expected[k] = v
					if items, ok := v.([]any); ok {
						expected[k] = items[min(offset, len(items)):min(offset+tc.limit, len(items))]
					}
				}
				if offset+tc.limit < maxLen {
					expected["nextOffset"] = float64(offset + tc.limit)
				}
				if !reflect.DeepEqual(got.Data, expected) {
					t.Fatalf("page at %d differs from the authorized web result", offset)
				}
			}
		})
	}
	for _, name := range []string{"identity_resource_list", "identity_audit_list", "identity_audit_export"} {
		got := agentCall(t, ctx, index, name, contracts.Input{"limit": 1})
		if got.Status != contracts.StatusSucceeded || got.ErrorCode != "" || len(got.Data.(map[string]any)["items"].([]any)) > 1 {
			t.Errorf("%s could not narrow the result: %s %s", name, got.Status, got.ErrorCode)
		}
	}
}

func readRuntimeFragments(t *testing.T, ctx context.Context, owner iamClient, index map[string]tool.InvokableTool, remote *sdk.ClientSession) {
	t.Helper()
	args := contracts.Input{"applicationId": "projects", "pageId": "project.list"}
	full := decodeData[map[string]any](t, owner.invoke(t, "application.runtime.page.resolve", args, true))
	req := map[string]any{"path": []string{}}
	args["fragment"] = req
	var joined strings.Builder
	for n := 0; ; n++ {
		var data map[string]any
		switch n % 3 {
		case 0:
			data = agentCall(t, ctx, index, "application_runtime_page_resolve", args).Data.(map[string]any)
		case 1:
			data = remoteCall(t, ctx, remote, "application_runtime_page_resolve", args, "").Data.(map[string]any)
		case 2:
			data = decodeData[map[string]any](t, owner.invoke(t, "application.runtime.page.resolve", args, true))
		}
		part := data["fragment"].(map[string]any)
		text := part["json"].(string)
		if text == "" || joined.Len()+len(text) > int(part["totalBytes"].(float64)) {
			t.Fatal("fragment did not advance within the snapshot")
		}
		joined.WriteString(text)
		if part["next"] == nil {
			if n < 2 || joined.Len() != int(part["totalBytes"].(float64)) {
				t.Fatal("incomplete cross-channel page")
			}
			break
		}
		req["cursor"] = part["next"]
	}
	var restored map[string]any
	if err := json.Unmarshal([]byte(joined.String()), &restored); err != nil || !reflect.DeepEqual(full, restored) {
		t.Fatal("page differs from authorized web projection", err)
	}
	for name, path := range map[string][]string{
		"application_runtime_resolve":              {"id"},
		"application_runtime_definition_get":       {"application", "id"},
		"application_runtime_definition_preview":   {"application", "id"},
		"application_runtime_definition_diff":      {"candidateDefinition", "id"},
		"application_runtime_definition_inspect":   {"content", "page", "id"},
		"application_runtime_definition_contracts": {"contract", "authority"},
	} {
		input := contracts.Input{"applicationId": "projects"}
		want := "projects"
		switch name {
		case "application_runtime_definition_contracts":
			input = contracts.Input{"kind": "capability", "name": "project.create@1.0.0"}
			want = "project.create"
		case "application_runtime_definition_inspect":
			input["section"] = "page"
			input["itemId"] = "project.list"
			want = "project.list"
		}
		input["fragment"] = map[string]any{"path": path}
		for _, result := range []contracts.Result{agentCall(t, ctx, index, name, input), remoteCall(t, ctx, remote, name, input, "")} {
			if result.Status != contracts.StatusSucceeded || result.ErrorCode != "" {
				t.Fatalf("%s %s %s", name, result.Status, result.ErrorCode)
			}
			part := result.Data.(map[string]any)["fragment"].(map[string]any)
			if part["json"] != fmt.Sprintf("%q", want) || part["next"] != nil {
				t.Fatal(name, part)
			}
		}
	}
}
