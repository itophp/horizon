//go:build integration

package tests

import (
	"reflect"
	"testing"

	"horizon/applications/projects"
	"horizon/deployment"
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
	index := channelAgentTools(t, ctx, h.gw, task)
	refs := []string{}
	byKey := map[string]c.Definition{}
	for _, d := range human {
		refs = append(refs, d.Key())
		byKey[d.Key()] = d
	}
	gaps := map[string]string{}
	tools := map[string]c.Definition{}
	for _, d := range agent {
		if index[d.ToolName()] == nil {
			t.Fatalf("%s dropped by Agent adapter", d.Key())
		}
		tools[d.Key()] = d
		ui, ok := byKey[d.Key()]
		if !ok {
			gaps[d.Key()] = "agent-only"
			refs = append(refs, d.Key())
			continue
		}
		if ui.Authority() != d.Authority() || ui.AuthorizationMode() != d.AuthorizationMode() || ui.Approval != d.Approval || !reflect.DeepEqual(ui.Input, d.Input) || !reflect.DeepEqual(ui.Output, d.Output) {
			t.Errorf("%s authority, approval or authorized schema differs", d.Key())
		}
		delete(byKey, d.Key())
	}
	for key := range byKey {
		gaps[key] = "human-only"
	}
	pinned, err := h.gw.AgentDefinitionsFor(active, refs)
	if err != nil {
		t.Fatal(err)
	}
	if len(tools) == 0 || len(index) != len(tools) || len(pinned) != len(tools) {
		t.Fatalf("Agent %d tools %d pinned %d", len(tools), len(index), len(pinned))
	}
	for _, d := range pinned {
		original, ok := tools[d.Key()]
		if !ok || !reflect.DeepEqual(original.Input, d.Input) || !reflect.DeepEqual(original.Output, d.Output) {
			t.Fatalf("pinned definition diverged %s", d.Key())
		}
		delete(tools, d.Key())
	}
	t.Logf("human %d Agent %d gaps by exact version %d", len(human), len(agent), len(gaps))
	return gaps
}

func TestAIAccessResourceScope(t *testing.T) {
	h := newProjectHarness(t)
	member := h.account(t, "access-member", projects.ReadPermission, "assistant:use")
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
	outside := func(key int64) {
		t.Helper()
		input := c.Input{"id": key}
		res, err := h.call(t, member, "project.get", input)
		rejected(t, res, err, "not_found")
		if result := agentCall(t, member.ctx, index, "project_get", input); result.ErrorCode != "not_found" || result.Data != nil {
			t.Fatal("outside project visible through Agent")
		}
	}
	outside(other)
	h.ok(t, h.root, "project.member.remove", membership)
	outside(id)
	if decodePayload[struct{ Total int }](t, compare("list", c.Input{})).Total != 0 {
		t.Fatal("stale scope after membership removal")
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
