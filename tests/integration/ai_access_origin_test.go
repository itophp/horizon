//go:build integration

package tests

import (
	"context"
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"
	"time"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	businessmcp "horizon/foundation/integrations/mcp"
	c "horizon/foundation/kernel/capability/contracts"
	"horizon/foundation/kernel/capability/gateway"
	"horizon/foundation/system/identity"
)

// Exercise reviewed policy versions, including simulation, without changing
// the subject, member grants or application data between policy revisions.
func originPolicyPublisher(t *testing.T, h *projectHarness, action, resource string) (context.Context, func(c.Origin)) {
	t.Helper()
	owner := loginTenantIAM(t, newRuntimeHandler(h.pool, "tenant-a"), h.rootAccount.Username, "tenant-a")
	reviewer := policyTestAccount(t, owner, h.pool, h.root.id, "origin-reviewer", "ALL")
	p, err := h.iam.Authenticate(t.Context(), owner.cookie.Value)
	if err != nil {
		t.Fatal(err)
	}
	ctx := identity.WithPrincipal(identity.WithInteractiveTenant(t.Context(), p.TenantID), p)
	var base any = 0
	current := true
	return ctx, func(origin c.Origin) {
		t.Helper()
		draft := checkIAMInvocation(t, owner.invoke(t, "identity.policy.draft", c.Input{
			"baseVersion": base, "reason": "Review the origin condition for this action", "rules": []c.Input{{
				"action": action, "resource": resource, "effect": "require_attribute", "attribute": "environment.origin", "equals": origin,
			}},
		}, true))
		sim := checkIAMInvocation(t, reviewer.invoke(t, "identity.policy.simulate", c.Input{
			"id": draft["id"], "accountId": p.Account.ID, "action": action, "resource": resource,
		}, true))
		want := origin == c.OriginHumanUI || origin == c.OriginAgent
		if sim["currentAllowed"] != current || sim["proposedAllowed"] != want || (!want && sim["proposedReason"] != "attribute_mismatch") {
			t.Fatalf("%s under %s: current %v (%s) proposed %v (%s)", action, origin, sim["currentAllowed"], sim["currentReason"], sim["proposedAllowed"], sim["proposedReason"])
		}
		checkIAMInvocation(t, reviewer.invoke(t, "identity.policy.publish", draft, true))
		base, current = draft["id"], want
	}
}

func TestAIAccessOriginProject(t *testing.T) {
	h := newProjectHarness(t)
	row := h.ok(t, h.root, "project.create", c.Input{"name": "Origin policy project", "code": "IAM-ORIGIN"})
	checkOriginList(t, h, "project.list", "project", c.Input{}, "id", float64(rowID(t, row)))
}

func TestAIAccessOriginRemoteCredential(t *testing.T) {
	handler, pool, root := iamFixture(t)
	h := projectHarnessForPool(t, pool, root)
	owner := loginTenantIAM(t, handler, root.Username, "tenant-a")
	server := httptest.NewServer(handler)
	defer server.Close()
	ctx := t.Context()
	connect := func(app bool) *sdk.ClientSession {
		t.Helper()
		input := c.Input{"name": "origin-personal", "days": 1, "password": "TestOnly!2026Secure"}
		if app {
			input["name"] = "origin-scoped"
			input["allowedCapabilities"] = []string{"project.list@1.0.0"}
		}
		token := decodeData[businessmcp.MCPTokenCreated](t, owner.invoke(t, "mcp.token.create", input, true))
		bearer := workflowBearer{token: token.Secret}
		var transport http.RoundTripper = bearer
		if app {
			transport = appRevocationTransport{bearer}
		}
		client, err := sdk.NewClient(&sdk.Implementation{Name: "origin-test", Version: "1"}, nil).Connect(ctx,
			&sdk.StreamableClientTransport{Endpoint: server.URL + "/mcp", DisableStandaloneSSE: true, MaxRetries: -1,
				HTTPClient: &http.Client{Transport: transport, Timeout: 30 * time.Second}}, nil)
		if err != nil {
			t.Fatal(err)
		}
		return client
	}
	personal := connect(false)
	defer personal.Close()
	app := connect(true)
	defer app.Close()
	_, publish := originPolicyPublisher(t, h, "project.list", "project")
	for _, rule := range []c.Origin{"", c.OriginHumanUI, c.OriginAgent} {
		if rule != "" {
			publish(rule)
		}
		for name, client := range map[string]*sdk.ClientSession{"project_list": personal, "app.project_list.1.0.0": app} {
			want := rule != c.OriginHumanUI
			dir := mcpDirectory(t, ctx, client)
			if (dir[name] != nil) != want {
				t.Fatalf("MCP %s under %q: wrong discovery", name, rule)
			}
			result, err := client.CallTool(ctx, &sdk.CallToolParams{Name: name, Arguments: map[string]any{}})
			if (err == nil && !result.IsError) != want {
				t.Fatalf("MCP %s under %q: unexpected authorization", name, rule)
			}
		}
	}
}

func TestAIAccessOriginApproval(t *testing.T) {
	h := newProjectHarness(t)
	const action = "identity.audit.requestExport"
	ctx, publish := originPolicyPublisher(t, h, action, "audit_export_permit")
	reviewer := h.account(t, "origin-export-reviewer", "capability:approve")
	request := func(caller context.Context, origin c.Origin) *c.Result {
		t.Helper()
		var id string
		if err := h.pool.QueryRow(ctx, "SELECT gen_random_uuid()::text").Scan(&id); err != nil {
			t.Fatal(err)
		}
		card, err := h.gw.Invoke(caller, gateway.Request{Name: action, Version: "1.0.0", Origin: origin, IdempotencyKey: id, Input: c.Input{
			"requestId": id, "reason": "Check authority on approval",
			"filter": map[string]any{"beforeId": 1000, "afterId": 0, "limit": 10, "workspace": true},
		}})
		if err != nil || card.Status != c.StatusAwaitingApproval || card.ApprovalID == 0 {
			t.Fatalf("missing approval via %s: %v", origin, err)
		}
		if _, err = h.gw.Decide(ctx, card.ApprovalID, true, "self"); c.Code(err) != "forbidden" {
			t.Fatalf("requester approved own request: %v", err)
		}
		return card
	}
	decide := func(card *c.Result, origin c.Origin, want bool) {
		t.Helper()
		result, err := h.gw.Decide(reviewer.ctx, card.ApprovalID, true, "Review requester authorization")
		if want && (err != nil || result.Status != c.StatusSucceeded || result.InvocationID != card.InvocationID) {
			t.Fatalf("%s approval should succeed: %v", origin, err)
		}
		if !want && (c.Code(err) != "forbidden" || result != nil) {
			t.Fatalf("%s approval should be blocked by the new origin rule: %v", origin, err)
		}
		var recorded string
		var emitted bool
		err = h.pool.QueryRow(ctx, `SELECT origin, EXISTS (
			SELECT 1 FROM cap_outbox WHERE tenant_id=$1 AND invocation_id=$2 AND event_type='identity.audit.export.authorized'
		) FROM cap_invocations WHERE tenant_id=$1 AND invocation_id=$2`, "tenant-a", card.InvocationID).Scan(&recorded, &emitted)
		if err != nil || recorded != string(origin) || emitted != want {
			t.Fatalf("approval via %s recorded %s, emitted=%t, want=%t: %v", origin, recorded, emitted, want, err)
		}
	}
	agent := request(ctx, c.OriginAgent)
	token := request(gateway.WithRemoteCredential(h.root.ctx), c.OriginAgent)
	api := request(h.root.ctx, c.OriginAPI)
	publish(c.OriginHumanUI)
	decide(agent, c.OriginAgent, true)
	decide(token, c.OriginAgent, false)
	decide(api, c.OriginAPI, false)
	web := request(ctx, c.OriginHumanUI)
	publish(c.OriginAgent)
	decide(web, c.OriginHumanUI, true)
	revoked := request(ctx, c.OriginAgent)
	publish(c.OriginAPI)
	decide(revoked, c.OriginAgent, false)
}

func checkOriginList(t *testing.T, h *projectHarness, action, resource string, input c.Input, idField string, id any) {
	t.Helper()
	ctx, publish := originPolicyPublisher(t, h, action, resource)
	p, err := identity.Current(ctx)
	if err != nil {
		t.Fatal(err)
	}
	task := gateway.TaskReference{TenantID: p.TenantID, AccountID: p.Account.ID, IdentityBindingID: p.IdentityBindingID, RunID: p.Account.ID}
	active := gateway.WithTaskReference(ctx, task)
	ref := action + "@1.0.0"
	remote := gateway.WithRemoteCredential(h.root.ctx)
	var baseline any
	var toolName string
	for _, rule := range []c.Origin{"", c.OriginHumanUI, c.OriginAgent, c.OriginAPI} {
		if rule != "" {
			publish(rule)
		}
		local := rule != c.OriginAPI
		token := rule == "" || rule == c.OriginAgent
		find := func(defs []c.Definition, err error) c.Definition {
			t.Helper()
			if err != nil {
				t.Fatal(err)
			}
			return exactDirectory(t, defs)[ref]
		}
		ui, ai := find(h.gw.Definitions(ctx)), find(h.gw.AgentDefinitions(active))
		if (ui.Name == action) != local || !reflect.DeepEqual(ui, ai) ||
			!reflect.DeepEqual(ui, find(h.gw.DefinitionsFor(ctx, []string{ref}))) ||
			!reflect.DeepEqual(ai, find(h.gw.AgentDefinitionsFor(active, []string{ref}))) {
			t.Fatalf("%s under %q: regular and pinned directories disagree with policy", action, rule)
		}
		if (find(h.gw.AgentDefinitions(remote)).Name == action) != token {
			t.Fatalf("%s under %q: unexpected remote visibility", action, rule)
		}
		invoke := func(caller context.Context, origin c.Origin, allowed bool) {
			t.Helper()
			result, err := h.gw.Invoke(caller, gateway.Request{Name: action, Version: "1.0.0", Origin: origin, Input: input})
			if !allowed {
				if c.Code(err) != "forbidden" || result != nil {
					t.Fatalf("%s under %q: expected forbidden via %s, got %v", action, rule, origin, err)
				}
				return
			}
			data := decodePayload[any](t, succeeded(t, result, err).Data)
			if baseline == nil || origin == c.OriginAPI {
				page := decodePayload[struct {
					Items []map[string]any
					Total int
				}](t, data)
				if page.Total != 1 || len(page.Items) != 1 || page.Items[0][idField] != id {
					t.Fatalf("%s did not return the expected business record", action)
				}
			}
			// The API can have its own projection. Compare all fields across
			// the two member interfaces and the Agent tool.
			if baseline == nil {
				baseline = data
			} else if origin != c.OriginAPI && !reflect.DeepEqual(data, baseline) {
				t.Fatalf("%s under %q: data changed via %s", action, rule, origin)
			}
		}
		invoke(ctx, c.OriginHumanUI, local)
		invoke(active, c.OriginAgent, local)
		invoke(remote, c.OriginAgent, token)
		invoke(h.root.ctx, c.OriginAPI, rule == "" || rule == c.OriginAPI)
		tools := channelAgentTools(t, ctx, h.gw, task)
		if local {
			toolName = ai.ToolName()
			model := agentCall(t, ctx, tools, toolName, input)
			if model.Status != c.StatusSucceeded || !reflect.DeepEqual(model.Data, baseline) {
				t.Fatalf("%s under %q: tool access or data differed, status=%s code=%s", action, rule, model.Status, model.ErrorCode)
			}
		} else if tools[toolName] != nil {
			t.Fatalf("%s still offered as a tool under %q", action, rule)
		}
	}
}
