//go:build integration

package tests

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/cloudwego/eino/components/tool"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/modelcontextprotocol/go-sdk/jsonrpc"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
	"horizon/deployment"
	genidentity "horizon/foundation/gen/identity"
	ar "horizon/foundation/kernel/applicationruntime"
	"horizon/foundation/kernel/capability/contracts"
	"horizon/foundation/kernel/capability/gateway"
	"horizon/foundation/kernel/capability/registry"
	"horizon/foundation/runtime/app"
	"horizon/foundation/system/identity"
	"horizon/internal/capcoverage"
	"horizon/internal/repository/dbgen"
)

// The same build digest joins deployment expectations to the two isolated
// identities. A difference list plus the reviewed set reconstructs every
// observed version. No principal, token, prompt or payload enters this log.
type channelEvidence struct {
	capcoverage.Fixture
	build, install string
}

func channelExpectations(t *testing.T, pool *pgxpool.Pool) channelEvidence {
	t.Helper()
	f, err := os.Open("testdata/channels-v1.tsv")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	data, err := capcoverage.ReadFixture(f)
	if err != nil {
		t.Fatal(err)
	}
	registration := deployment.Register(nil)
	reg := registry.New((app.CapabilityModules{Registration: registration}).Entries())
	if err := reg.Err(); err != nil {
		t.Fatal(err)
	}
	defs := reg.All()
	_, versions, err := ar.AssembleDeployment(app.RuntimeContributions(registration), app.EntitiesWithRegistration(registration), defs)
	if err != nil {
		t.Fatal(err)
	}
	var report capcoverage.Report
	if err := report.Analyze(defs, versions); err != nil || len(report.Findings) > 0 {
		t.Fatal(err, report.Findings)
	}
	for _, action := range report.Actions {
		if data[action.Ref].Contract != action.Contract {
			t.Fatal("review changed contract", action.Ref)
		}
	}
	stamp, err := dbgen.New(pool).RuntimeScopeStamp(t.Context(), "tenant-a")
	if err != nil || len(stamp) == 0 {
		t.Fatal("missing fixture installation revisions", err)
	}
	digest, err := capcoverage.Digest(stamp)
	if err != nil {
		t.Fatal(err)
	}
	return channelEvidence{Fixture: data, build: report.Build, install: digest}
}

func (p channelEvidence) record(t *testing.T, role, entry, stage string, expected, actual map[string]bool) {
	t.Helper()
	missing, extra := capcoverage.Difference(expected, actual)
	if len(missing)+len(extra) > 0 {
		t.Errorf("missing %v unexpected %v", missing, extra)
	}
	p.emit(t, role, entry, stage, map[string]any{
		"expected": len(expected), "observed": len(actual), "covered": len(expected) - len(missing),
		"missing": missing, "unexpected": extra, "execution": "untested",
	})
}

func (p channelEvidence) emit(t *testing.T, role, entry, stage string, observation map[string]any) {
	t.Helper()
	verdict := "pass"
	if t.Failed() {
		verdict = "fail"
	}
	raw, err := json.Marshal(map[string]any{
		"fixture": capcoverage.FixtureVersion, "build": p.build, "installation": p.install, "identity": role,
		"entry": entry, "stage": stage, "verdict": verdict, "test": t.Name(), "observation": observation,
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("channel-evidence %s", raw)
}

func (f channelEvidence) compareChannels(t *testing.T, reader bool, page map[string]string, agent []contracts.Definition, remote map[string]*sdk.Tool) {
	t.Helper()
	role := "admin"
	if reader {
		role = "reader"
	}
	sets := map[string]map[string]bool{"W": {}, "A": {}, "M": {}}
	for name, v := range page {
		sets["W"][name+"@"+v] = true
	}
	for _, d := range agent {
		sets["A"][d.Key()] = true
		if remote[d.ToolName()] != nil {
			sets["M"][d.Key()] = true
		}
	}
	if len(sets["M"]) != len(remote) {
		t.Fatal("MCP advertised tools outside the authorized catalog")
	}
	for _, entry := range []string{"W", "A", "M"} {
		expected := f.Expected(reader, entry)
		f.record(t, role, entry, "directory", expected, sets[entry])
	}
}

func assertUnknownTool(t *testing.T, ctx context.Context, client *sdk.ClientSession, name string) {
	t.Helper()
	result, err := client.CallTool(ctx, &sdk.CallToolParams{Name: name, Arguments: contracts.Input{}})
	var issue *jsonrpc.Error
	if result != nil || !errors.As(err, &issue) || issue.Code != jsonrpc.CodeInvalidParams || issue.Message != fmt.Sprintf("unknown tool %q", name) {
		t.Fatalf("expected unknown tool %s, got %T %v", name, err, err)
	}
}

func (f channelEvidence) checkAssignments(t *testing.T, ctx context.Context, pool *pgxpool.Pool, iam *identity.Service, dispatcher *gateway.Gateway, owner iamClient, index map[string]tool.InvokableTool, remote *sdk.ClientSession, actor int64) {
	for _, name := range []string{"ai_task_request", "ai_task_choose", "ai_task_cancel", "ai_task_selection_record", "mail_mailbox_onboard", "mcp_connection_setCredential"} {
		assertUnknownTool(t, ctx, remote, name)
	}
	if index["ai_task_choose"] != nil || index["ai_task_selection_record"] != nil || index["mail_mailbox_onboard"] == nil {
		t.Fatal("human handoff boundary changed")
	}
	outsider := decodeData[genidentity.AccountRecord](t, owner.invoke(t, "identity.account.create", map[string]any{"username": "assignment-outsider", "fullName": "Assignment outsider", "initialStatus": "active", "password": accountCompletionPassword}, true))
	seedTenantRole(t, pool, "tenant-a", "assignment-outsider", actor, outsider.ID, []*genidentity.PermissionGrant{
		{Permission: "project.task.assign", Effect: "allow", Scope: "ALL"},
		{Permission: "assistant:use", Effect: "allow", Scope: "ALL"},
	})
	restricted := loginTenantIAM(t, owner.handler, outsider.Username, "tenant-a")
	principal, err := iam.Authenticate(t.Context(), restricted.cookie.Value)
	if err != nil {
		t.Fatal(err)
	}
	outside := identity.WithPrincipal(t.Context(), principal)
	outsideTools := channelAgentTools(t, outside, dispatcher, gateway.TaskReference{RunID: 102, TenantID: principal.TenantID, AccountID: outsider.ID})
	outsideRemote := connectMCP(t, owner.handler, restricted)
	for _, channel := range []string{"web", "agent", "mcp"} {
		t.Run(channel, func(t *testing.T) {
			observation := map[string]any{"ref": "project.task.assign@1.0.0", "expected": "member_only"}
			defer f.emit(t, "admin-and-outsider", channel, "execute", observation)
			// Distinct projects and tasks avoid inheriting the previous entry's assignment.
			project := createProjectFixture(t, owner, map[string]any{"code": "ASSIGN-" + channel, "name": "Coverage " + channel}, "project-fixture-"+channel)
			task := decodeData[struct{ ID int64 }](t, owner.invoke(t, "project.task.create", contracts.Input{"projectId": project.Data.(map[string]any)["id"], "title": "Coverage"}, true))
			input := contracts.Input{"id": task.ID, "assigneeId": actor}
			call := func(ctx context.Context, client iamClient, tools map[string]tool.InvokableTool, mc *sdk.ClientSession, key string) contracts.Result {
				switch channel {
				case "agent":
					return agentCall(t, ctx, tools, "project_task_assign", input)
				case "mcp":
					return remoteCall(t, ctx, mc, "project_task_assign", input, key)
				default:
					response := client.request(t, "POST", "/api/capabilities/project.task.assign", map[string]any{"version": "1.0.0", "input": input, "idempotencyKey": key}, true)
					checkStatus(t, response, 200)
					return decodeBody[contracts.Result](t, response)
				}
			}
			// The action is explicitly granted, but this subject is outside the project.
			denied := call(outside, restricted, outsideTools, outsideRemote, "outside-"+channel)
			if denied.Status != contracts.StatusFailed || denied.ErrorCode != "not_found" || denied.Data != nil || len(denied.EventIDs) != 0 {
				t.Fatal("assignment bypassed project membership", denied.Status, denied.ErrorCode)
			}
			var unchanged bool
			if err := pool.QueryRow(ctx, `SELECT t.assignee_id IS NULL AND t.assignment_revision=0 AND
              NOT EXISTS (SELECT 1 FROM cap_outbox o WHERE o.tenant_id=t.tenant_id AND o.aggregate_id=t.id::text AND o.event_type='project.task.assigned') AND
              EXISTS (SELECT 1 FROM cap_invocations i WHERE i.tenant_id=t.tenant_id AND i.account_id=$2 AND i.invocation_id=$3 AND i.capability='project.task.assign' AND i.capability_version='1.0.0' AND i.status='failed' AND i.error_code='not_found')
            FROM project_tasks t WHERE t.tenant_id='tenant-a' AND t.id=$1`, task.ID, outsider.ID, denied.InvocationID).Scan(&unchanged); err != nil || !unchanged {
				t.Fatal("denial did not leave an audit-only result", err)
			}
			observation["nonmember"] = denied.ErrorCode
			observation["noDeniedWrite"] = unchanged
			issue := func() contracts.Result { return call(ctx, owner, index, remote, "assignment-"+channel) }
			result, again := issue(), issue()
			if result.Status != contracts.StatusSucceeded || len(result.EventIDs) != 1 || result.Replayed || !again.Replayed || again.InvocationID != result.InvocationID {
				t.Fatalf("assignment %s %s replay=%v", result.Status, result.ErrorCode, again.Replayed)
			}
			var facts, receipts int
			origin := "agent"
			if channel == "web" {
				origin = "human-ui"
			}
			err := pool.QueryRow(ctx, `SELECT count(*), count(*) FILTER(WHERE i.capability='project.task.assign' AND i.capability_version='1.0.0' AND i.origin=$3 AND i.status='succeeded' AND i.invocation_id=$4 AND o.event_id=$5)
    FROM project_tasks t JOIN cap_outbox o ON o.tenant_id=t.tenant_id AND o.aggregate_id=t.id::text AND o.event_type='project.task.assigned'
    JOIN cap_invocations i ON i.tenant_id=o.tenant_id AND i.invocation_id=o.invocation_id
    WHERE t.tenant_id='tenant-a' AND t.id=$1 AND t.assignee_id=$2 AND t.assignment_revision=1 AND o.payload->>'assignmentRevision'='1' AND i.account_id=$2`, task.ID, actor, origin, result.InvocationID, result.EventIDs[0]).Scan(&facts, &receipts)
			if err != nil || facts != 1 || receipts != 1 {
				t.Fatalf("facts=%d receipts=%d err=%v", facts, receipts, err)
			}
			observation["events"] = facts
			observation["matchedReceipts"] = receipts
			observation["replayed"] = again.Replayed
		})
	}
}

// Search in bounded groups. A directory hit alone is not evidence of loading:
// inspect the actual next request from each HTTP entry to a local model double.
func TestCapabilityCoverageModelLoad(t *testing.T) {
	handler, pool, root := iamFixture(t)
	admin := loginTenantIAM(t, handler, "root-admin", "tenant-a")
	created := decodeData[genidentity.AccountRecord](t, admin.invoke(t, "identity.account.create", map[string]any{"username": "load-reader", "fullName": "Coverage reader", "initialStatus": "active", "password": "TestOnly!2026Secure"}, true))
	seedTenantRole(t, pool, "tenant-a", "coverage-reader", root.ID, created.ID, []*genidentity.PermissionGrant{
		{Permission: "example.record.get", Effect: "allow", Scope: "OWN"}, {Permission: "example.record.list", Effect: "allow", Scope: "ALL"}, {Permission: "assistant:use", Effect: "allow", Scope: "ALL"},
	})
	reader := loginTenantIAM(t, handler, created.Username, "tenant-a")
	f := channelExpectations(t, pool)
	var mu sync.Mutex
	var targets []string
	var eligible map[string]bool
	var loaded map[string]bool
	var rounds int
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		var body struct {
			Tools []struct {
				Function struct {
					Name       string
					Parameters struct{ Properties map[string]any }
				}
			}
		}
		if json.NewDecoder(r.Body).Decode(&body) != nil {
			t.Error("invalid completion request")
			w.WriteHeader(400)
			return
		}
		seen := map[string]bool{}
		for _, tool := range body.Tools {
			fn := tool.Function
			if fn.Name != "tool_search" && !eligible[fn.Name] {
				t.Errorf("unexpected model tool %s", fn.Name)
			}
			if seen[fn.Name] {
				t.Error("duplicate model tool", fn.Name)
			}
			seen[fn.Name] = true
			if fn.Name == "mail_mailbox_onboard" && fn.Parameters.Properties["password"] != nil {
				t.Error("secure input leaked")
			}
		}
		rounds++
		w.Header().Set("Content-Type", "application/json")
		if rounds == 1 {
			if !seen["tool_search"] {
				t.Error("search missing")
			}
			var calls []any
			for i, ref := range targets {
				args, _ := json.Marshal(map[string]string{"query": ref})
				calls = append(calls, map[string]any{"id": fmt.Sprintf("find_%d", i), "type": "function", "function": map[string]string{"name": "tool_search", "arguments": string(args)}})
			}
			if err := json.NewEncoder(w).Encode(map[string]any{"id": "find", "choices": []any{map[string]any{"index": 0, "message": map[string]any{"role": "assistant", "content": "", "tool_calls": calls}, "finish_reason": "tool_calls"}}}); err != nil {
				t.Error(err)
			}
			return
		}
		for _, ref := range targets {
			name, _, _ := strings.Cut(ref, "@")
			if !seen[(contracts.Definition{Name: name}).ToolName()] {
				t.Error("not loaded after search", ref)
			} else {
				loaded[ref] = true
			}
		}
		fmt.Fprint(w, `{"id":"done","choices":[{"index":0,"message":{"role":"assistant","content":"ok"},"finish_reason":"stop"}]}`)
	}))
	defer upstream.Close()
	saveAIConfig(t, admin, 0, map[string]any{"assistant.enabled": true, "agent.enabled": true, "aiModels.deepseek.baseUrl": upstream.URL + "/v1", "aiModels.deepseek.token": "test-only-token"})
	for _, role := range []string{"admin", "reader"} {
		client := admin
		if role == "reader" {
			client = reader
		}
		refs := slices.Sorted(maps.Keys(f.Expected(role == "reader", "A")))
		allowed := map[string]bool{}
		for _, ref := range refs {
			name, _, _ := strings.Cut(ref, "@")
			allowed[(contracts.Definition{Name: name}).ToolName()] = true
		}
		for _, entry := range []string{"workbench", "assistant"} {
			t.Run(role+"/"+entry, func(t *testing.T) {
				if len(refs) == 0 {
					t.Fatal("empty model fixture")
				}
				path, status := "/api/ai/runs", 201
				if entry == "assistant" {
					path, status = "/api/assistant/agent", 200
				}
				mu.Lock()
				loaded = map[string]bool{}
				mu.Unlock()
				for start := 0; start < len(refs); start += 12 {
					mu.Lock()
					eligible = allowed
					targets = refs[start:min(start+12, len(refs))]
					rounds = 0
					mu.Unlock()
					response := client.request(t, "POST", path, map[string]any{"question": "Find the requested authorized tools.", "sessionId": fmt.Sprintf("coverage-%s-%s-%d", role, entry, start)}, true)
					if response.Code != status {
						t.Fatalf("%s batch %d HTTP %d", entry, start, response.Code)
					}
					mu.Lock()
					n := rounds
					mu.Unlock()
					if n != 2 {
						t.Fatalf("batch %d: %d model rounds", start, n)
					}
				}
				mu.Lock()
				actual := maps.Clone(loaded)
				mu.Unlock()
				f.record(t, role, entry, "loaded", f.Expected(role == "reader", "A"), actual)
			})
		}
	}
}
