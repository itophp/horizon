//go:build integration

package tests

import (
	"reflect"
	"slices"
	"testing"

	"github.com/cloudwego/eino/components/tool"

	"horizon/applications/projects"
	"horizon/deployment"
	"horizon/foundation/ai/tools"
	"horizon/foundation/kernel/approval"
	c "horizon/foundation/kernel/capability/contracts"
	"horizon/foundation/kernel/capability/gateway"
	"horizon/foundation/system/identity"
	"horizon/internal/accessreview"
)

// Compare the effective directories independently of the declarations. A new
// private tag is not itself evidence that a missing tool was approved.
func TestAIAccessEffectiveDirectory(t *testing.T) {
	gaps := effectiveAccessGaps(t)
	accessreview.Check(t, "../..", "runtime", gaps)
}

func effectiveAccessGaps(t *testing.T) map[string]string {
	handler, pool, root := iamFixture(t)
	h := projectHarnessForPool(t, pool, root)
	login := loginTenantIAM(t, handler, root.Username, "tenant-a")
	installDigitalEmployees(t, login)
	// Use the deployed packages in dependency order, only in the isolated
	// tenant. A disabled application would conceal both sides of the diff.
	packages := deployment.Register(nil).Plugins.Plugins()
	for _, id := range []string{"builtin:wecom", "builtin:approval", "builtin:hr", "builtin:attendance"} {
		for _, pkg := range packages {
			m := pkg.Manifest()
			if m.Installation != id {
				continue
			}
			h.ok(t, h.root, "application.runtime.installation.install", map[string]any{"pluginId": id, "version": m.Version})
			h.ok(t, h.root, "application.runtime.installation.enable", map[string]any{"pluginId": id, "revision": 1})
		}
	}
	p, err := h.iam.Authenticate(t.Context(), login.cookie.Value)
	if err != nil {
		t.Fatal(err)
	}
	ctx := identity.WithPrincipal(t.Context(), p)
	task := gateway.TaskReference{RunID: 101, TenantID: p.TenantID, AccountID: p.Account.ID, IdentityBindingID: p.IdentityBindingID}
	active := gateway.WithTaskReference(ctx, task)
	human, err := h.gw.Definitions(ctx)
	if err != nil {
		t.Fatal(err)
	}
	agent, err := h.gw.AgentDefinitions(active)
	if err != nil {
		t.Fatal(err)
	}
	gaps := compareBusinessDirectories(t, human, agent)
	index := channelAgentTools(t, ctx, h.gw, task)
	if len(index) != len(agent) {
		t.Fatalf("Agent definitions %d tools %d", len(agent), len(index))
	}
	for _, d := range agent {
		if index[d.ToolName()] == nil {
			t.Fatalf("%s dropped by Agent adapter", d.Key())
		}
		checkToolInput(t, ctx, d, index[d.ToolName()], nil)
	}
	// A default-only comparison misses pinned historic versions. Start with
	// every registered ref, including private and unauthorized controls.
	refs := make([]string, 0, len(h.entries))
	for _, entry := range h.entries {
		refs = append(refs, entry.Definition.Key())
	}
	webPins, err := h.gw.DefinitionsFor(ctx, refs)
	if err != nil {
		t.Fatal(err)
	}
	agentPins, err := h.gw.AgentDefinitionsFor(active, refs)
	if err != nil {
		t.Fatal(err)
	}
	compareBusinessDirectories(t, webPins, agentPins)
	versions, _, err := h.gw.AgentVersions(active)
	if err != nil {
		t.Fatal(err)
	}
	all := exactDirectory(t, versions)
	if len(all) != len(agentPins) {
		t.Fatalf("version directory %d, exact pins %d", len(all), len(agentPins))
	}
	for _, d := range append(agentPins, agent...) {
		if !reflect.DeepEqual(all[d.Key()], d) {
			t.Errorf("exact or default version differs from published catalog: %s", d.Key())
		}
	}
	for _, ref := range []string{"project.create@1.0.0", "project.create@2.0.0", "identity.account.create@1.0.0", "mcp.token.create@1.0.0", "identity.mfa.enroll@1.0.0"} {
		if _, ok := all[ref]; !ok {
			t.Errorf("authorized version absent from both channels: %s", ref)
		}
	}
	pinned, err := (&tools.Adapter{Gateway: h.gw, Task: task, Refs: refs}).Tools(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, item := range pinned {
		d := item.(interface{ Definition() c.Definition }).Definition()
		if !reflect.DeepEqual(all[d.Key()], d) {
			t.Fatalf("missing, duplicate or changed tool reference %s", d.Key())
		}
		checkToolInput(t, ctx, d, item.(tool.InvokableTool), nil)
		delete(all, d.Key())
	}
	for key := range all {
		t.Errorf("authorized pin lost by tool adapter: %s", key)
	}
	t.Logf("human %d Agent %d pinned human %d Agent %d protocol controls %d", len(human), len(agent), len(webPins), len(agentPins), len(gaps))
	return gaps
}

func exactDirectory(t *testing.T, defs []c.Definition) map[string]c.Definition {
	t.Helper()
	index := make(map[string]c.Definition, len(defs))
	for _, d := range defs {
		if _, found := index[d.Key()]; found {
			t.Fatalf("duplicate capability %s", d.Key())
		}
		index[d.Key()] = d
	}
	return index
}

// Match complete definitions, including field grants, row filters, permission,
// activation, approval, credential exchange and the authorized input/output.
func compareBusinessDirectories(t *testing.T, human, agent []c.Definition) map[string]string {
	t.Helper()
	ui := exactDirectory(t, human)
	ai := exactDirectory(t, agent)
	protocols := map[string]string{}
	check := func(d c.Definition, origin c.Origin, other map[string]c.Definition) {
		t.Helper()
		expected := accessreview.InteractionOrigin(d.Key())
		if !d.AllowsOrigin(origin) || d.IsInteractionProtocol() != (expected != "") || slices.Contains(d.Tags, c.TagRemoteMCPRequired) {
			t.Errorf("wrong local control or caller for %s via %s", d.Key(), origin)
		}
		pair, found := other[d.Key()]
		if expected != "" {
			if found || origin != expected {
				t.Errorf("interaction protocol reached wrong caller: %s", d.Key())
			}
			if origin == c.OriginAgent {
				protocols[d.Key()] = "agent-only"
			} else {
				protocols[d.Key()] = "human-only"
			}
			return
		}
		if !found {
			t.Errorf("business capability %s available only through %s", d.Key(), origin)
		} else if origin == c.OriginHumanUI && !reflect.DeepEqual(d, pair) {
			t.Errorf("different authorized capability definitions for %s", d.Key())
		}
	}
	for _, d := range human {
		check(d, c.OriginHumanUI, ai)
	}
	for _, d := range agent {
		check(d, c.OriginAgent, ui)
	}
	return protocols
}

func TestAIAccessResourceScope(t *testing.T) {
	h := newProjectHarness(t)
	member := h.account(t, "access-member", projects.ReadPermission, "project.task.create", "assistant:use")
	denied := h.account(t, "access-denied", "assistant:use")
	task := func(a projectActor) gateway.TaskReference {
		p, err := identity.Current(a.ctx)
		if err != nil {
			t.Fatal(err)
		}
		return gateway.TaskReference{TenantID: p.TenantID, AccountID: a.id, IdentityBindingID: p.IdentityBindingID, RunID: a.id}
	}
	create := func(code string) int64 {
		return rowID(t, h.ok(t, h.root, "project.create", map[string]any{"code": code, "name": code}))
	}
	id, other := create("SCOPE-A"), create("SCOPE-B")
	membership := map[string]any{"projectId": id, "accountId": member.id}
	h.ok(t, h.root, "project.member.add", membership)
	index := channelAgentTools(t, member.ctx, h.gw, task(member))
	compare := func(name string, input c.Input) any {
		t.Helper()
		ui := h.ok(t, member, "project."+name, input)
		model := agentCall(t, member.ctx, index, "project_"+name, input)
		if model.Status != c.StatusSucceeded || !reflect.DeepEqual(decodePayload[any](t, ui.Data), model.Data) {
			t.Fatalf("different %s results or field projection, Agent status %s %s", name, model.Status, model.ErrorCode)
		}
		return model.Data
	}
	page := decodePayload[struct {
		Total int
		Items []struct{ ID int64 }
	}](t, compare("list", c.Input{}))
	if page.Total != 1 || len(page.Items) != 1 || page.Items[0].ID != id {
		t.Fatal("list violated membership scope")
	}
	compare("get", c.Input{"id": id})
	createTask := func(projectID int64) c.Input {
		return c.Input{"projectId": projectID, "title": "Handover", "description": "Stage the signed drawings"}
	}
	input := createTask(id)
	webTask := h.ok(t, member, "project.task.create", input)
	agentTask := agentCall(t, member.ctx, index, "project_task_create", input)
	if webTask.ApprovalID != 0 || agentTask.ApprovalID != 0 || agentTask.Status != c.StatusSucceeded ||
		rowID(t, webTask) == rowID(t, &agentTask) {
		t.Fatal("expected two independent authorized task writes without approval")
	}
	for _, result := range []*c.Result{webTask, &agentTask} {
		key := c.Input{"id": rowID(t, result)}
		web := h.ok(t, member, "project.task.get", key)
		ai := agentCall(t, member.ctx, index, "project_task_get", key)
		row := decodePayload[c.Input](t, web.Data)
		if ai.Status != c.StatusSucceeded || !reflect.DeepEqual(decodePayload[any](t, web.Data), ai.Data) ||
			row["title"] != input["title"] || row["description"] != input["description"] || row["projectId"] != float64(id) {
			t.Fatal("task fields failed to round-trip through both channels")
		}
	}
	outside := func(key int64) {
		t.Helper()
		input := c.Input{"id": key}
		res, err := h.call(t, member, "project.get", input)
		rejected(t, res, err, "not_found")
		if result := agentCall(t, member.ctx, index, "project_get", input); result.ErrorCode != "not_found" || result.Data != nil {
			t.Fatal("outside project visible through Agent")
		}
		write := createTask(key)
		write["title"] = "Outside current project scope"
		res, err = h.call(t, member, "project.task.create", write)
		rejected(t, res, err, "not_found")
		if result := agentCall(t, member.ctx, index, "project_task_create", write); result.ErrorCode != "not_found" || result.Data != nil || result.ApprovalID != 0 {
			t.Fatal("Agent could write an out-of-scope project")
		}
	}
	outside(other)
	h.ok(t, h.root, "project.member.remove", membership)
	outside(id)
	if decodePayload[struct{ Total int }](t, compare("list", c.Input{})).Total != 0 {
		t.Fatal("stale scope after membership removal")
	}
	for _, key := range []int64{id, other} {
		if count := decodePayload[struct{ TaskCount int }](t, h.ok(t, h.root, "project.get", c.Input{"id": key}).Data).TaskCount; (key == id && count != 2) || (key == other && count != 0) {
			t.Fatalf("unexpected writes to project %d: %d", key, count)
		}
	}
	noTools := channelAgentTools(t, denied.ctx, h.gw, task(denied))
	if noTools["project_get"] != nil || noTools["project_list"] != nil {
		t.Fatal("assistant:use granted business access")
	}
	for _, origin := range []c.Origin{c.OriginHumanUI, c.OriginAgent} {
		res, err := h.callWith(t, denied, "project.get", map[string]any{"id": id}, "", origin)
		rejected(t, res, err, "forbidden")
	}
}

func TestAIAccessRequiredFieldGrant(t *testing.T) {
	h := newProjectHarness(t)
	const ref = "knowledge.update@1.0.0"
	for _, canRead := range []bool{false, true} {
		name, grants := "field-writer", []string{"knowledge.update"}
		if canRead {
			name = "field-editor"
			grants = append(grants, "knowledge.read")
		}
		actor := h.account(t, name, grants...)
		p, err := identity.Current(actor.ctx)
		if err != nil || !p.Can("knowledge.update") || p.Can("knowledge.read") != canRead {
			t.Fatal("incorrect field grant fixture")
		}
		human, err := h.gw.DefinitionsFor(actor.ctx, []string{ref})
		if err != nil {
			t.Fatal(err)
		}
		agent, err := h.gw.AgentDefinitionsFor(actor.ctx, []string{ref})
		if err != nil {
			t.Fatal(err)
		}
		compareBusinessDirectories(t, human, agent)
		index := channelAgentTools(t, actor.ctx, h.gw, gateway.TaskReference{TenantID: p.TenantID, AccountID: actor.id, RunID: actor.id, IdentityBindingID: p.IdentityBindingID})
		if (index["knowledge_update"] != nil) != canRead || (len(human) == 1) != canRead {
			t.Fatal("missing required field permission must prevent discovery")
		}
		if canRead {
			if human[0].Input.Properties["id"] == nil || !slices.Contains(human[0].Input.Required, "id") {
				t.Fatal("editor lost the granted required id")
			}
			continue
		}
		for _, origin := range []c.Origin{c.OriginHumanUI, c.OriginAgent} {
			request := c.Input{"id": 1, "expectedVersion": "1", "title": "unauthorized"}
			result, err := h.callWith(t, actor, "knowledge.update", request, "forbidden-field-"+string(origin), origin)
			rejected(t, result, err, "forbidden")
		}
	}
}

// Request a real audit export permit through both entry points. It is a
// four-eyes action, independently of any exchange of credentials.
func TestAIAccessSeparateApprover(t *testing.T) {
	h := newProjectHarness(t)
	reviewer := h.account(t, "access-reviewer", "capability:approve")
	ctx := h.root.ctx
	p, err := identity.Current(ctx)
	if err != nil {
		t.Fatal(err)
	}
	index := channelAgentTools(t, ctx, h.gw, gateway.TaskReference{TenantID: p.TenantID, AccountID: h.root.id, RunID: h.root.id, IdentityBindingID: p.IdentityBindingID})
	for _, origin := range []c.Origin{c.OriginHumanUI, c.OriginAgent} {
		for _, approve := range []bool{false, true} {
			var id string
			if err := h.pool.QueryRow(ctx, "SELECT gen_random_uuid()::text").Scan(&id); err != nil {
				t.Fatal(err)
			}
			input := c.Input{
				"requestId": id, "reason": "Audit approved scope",
				"filter": map[string]any{"beforeId": 1000, "afterId": 0, "limit": 10, "workspace": true},
			}
			const name = "identity.audit.requestExport"
			var pending c.Result
			if origin == c.OriginAgent {
				pending = agentCall(t, ctx, index, "identity_audit_requestExport", input)
			} else {
				r, err := h.gw.Invoke(ctx, gateway.Request{Name: name, Version: "1.0.0", Origin: origin, Input: input, IdempotencyKey: id})
				if err != nil {
					t.Fatal(err)
				}
				pending = *r
			}
			if pending.Status != c.StatusAwaitingApproval || pending.ApprovalID == 0 || pending.Data != nil {
				t.Fatalf("%s did not wait for approval: %s %s", origin, pending.Status, pending.ErrorCode)
			}
			card, err := approval.NewStore(h.pool).Get(ctx, p.TenantID, pending.ApprovalID)
			if err != nil || card.Kind != string(c.ApprovalFourEyes) || card.AccountID != h.root.id ||
				card.Status != approval.Pending || card.Capability != name || card.InvocationID != pending.InvocationID {
				t.Fatalf("wrong approval for %s: %v", origin, err)
			}
			assertEffects := func(want int) {
				t.Helper()
				// This fixture runs the Gateway without the asynchronous event
				// relay. The permit and its outbox fact must commit atomically.
				var permits, events int
				err := h.pool.QueryRow(ctx, `SELECT
					(SELECT count(*) FROM iam_audit_export_permits WHERE tenant_id=$1 AND account_id=$2 AND request_id=$3),
					(SELECT count(*) FROM cap_outbox WHERE tenant_id=$1 AND account_id=$2 AND event_type='identity.audit.export.authorized'
						AND aggregate_id=$3 AND invocation_id=$4)`,
					p.TenantID, h.root.id, id, pending.InvocationID).Scan(&permits, &events)
				if err != nil || permits != want || events != want {
					t.Fatalf("%s approval=%t permits=%d events=%d want=%d: %v", origin, approve, permits, events, want, err)
				}
			}
			assertEffects(0)
			if _, err := h.gw.Decide(ctx, card.ID, true, "self"); c.Code(err) != "forbidden" {
				t.Fatalf("self-approval via %s: %v", origin, err)
			}
			assertEffects(0)
			decision, err := h.gw.Decide(reviewer.ctx, card.ID, approve, "Reviewed request")
			if err != nil || decision.InvocationID != pending.InvocationID {
				t.Fatalf("decision changed requester invocation via %s: %v", origin, err)
			}
			want := 0
			if approve {
				want = 1
				if decision.Status != c.StatusSucceeded || decodePayload[c.Input](t, decision.Data)["id"] != id {
					t.Fatalf("wrong permitted export via %s: %s %s", origin, decision.Status, decision.ErrorCode)
				}
			} else if decision.Status != c.StatusCancelled || decision.ErrorCode != "rejected" {
				t.Fatalf("unexpected refusal via %s: %s %s", origin, decision.Status, decision.ErrorCode)
			}
			assertEffects(want)
			if _, err := h.gw.Decide(reviewer.ctx, card.ID, true, "replay"); c.Code(err) != "conflict" {
				t.Fatalf("approval was replayed via %s: %v", origin, err)
			}
			assertEffects(want)
		}
	}
}
