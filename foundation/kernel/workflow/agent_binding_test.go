package orchestration

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/cloudwego/eino/components/model"
	"github.com/cloudwego/eino/schema"
	"github.com/jackc/pgx/v5"

	"horizon/foundation/ai/configuration"
	genidentity "horizon/foundation/gen/identity"
	"horizon/foundation/kernel/capability/contracts"
	"horizon/foundation/system/governance"
	"horizon/foundation/system/identity"
	"horizon/internal/repository/dbgen"
)

func TestWorkflowAgentSlotsAndAttribution(t *testing.T) {
	g := neutralGraph()
	s := Step{ID: "assess", Agent: &Agent{Instruction: "node", MaxIterations: 3}}
	read := Step{ID: "lookup", Capability: "fixture.read", Version: "1"}
	graph := Step{ID: "check", Graph: g.Reference()}
	d := Definition{Name: "test-flow", Version: "2.0.0", Steps: []Step{s, read, graph}}
	slots := AgentSlots([]Definition{d}, []GraphDefinition{g})
	if !slices.Equal(slots, []string{"graph:kernel-fixture/1.0.0", "workflow:test-flow/2.0.0/assess"}) {
		t.Fatalf("wrong bindings %v", slots)
	}
	state := execution{ID: 3, Manifest: manifest{Definition: d}}
	inline := state.attribution(s, nil)
	if inline.AgentSource != "workflow" || inline.Agent != "test-flow/assess" || inline.Version != d.Version || inline.Scene != "test-flow/2.0.0/assess" {
		t.Fatalf("wrong inline step attribution %+v", inline)
	}
	direct := state.attribution(graph, nil)
	if direct.AgentSource != "direct" || direct.Origin != "graph" || direct.Agent != "" || direct.Version != "" {
		t.Fatalf("graph was attributed to an Agent %+v", direct)
	}
	for _, step := range []Step{s, graph} {
		bound := state.attribution(step, &configuration.Agent{ID: "reviewer", Version: 7})
		if bound.AgentSource != "binding" || bound.Agent != "reviewer" || bound.Version != "7" || bound.RunRef != "workflow:3" || bound.Purpose != "generation" || bound.Scene != "test-flow/2.0.0/"+step.ID {
			t.Fatalf("wrong bound step attribution %+v", bound)
		}
	}
}

func TestBoundStepCannotWidenToolsOrIterationBudget(t *testing.T) {
	step := Agent{Instruction: "original", Tools: []string{"read@1", "change@2"}, MaxIterations: 3}
	profile := &configuration.Agent{
		Instruction: "agent", Tools: []string{"read@2", "change@2", "other@1"}, MaxIterations: 9,
	}
	got := boundStep(step, profile)
	if got.MaxIterations != 3 || !slices.Equal(got.Tools, []string{"change@2"}) || got.Instruction != "agent\n\noriginal" {
		t.Fatalf("unexpected effective Agent %+v", got)
	}
	profile.AllTools, profile.Tools, profile.MaxIterations = true, nil, 1
	got = boundStep(step, profile)
	if got.MaxIterations != 1 || !slices.Equal(got.Tools, []string{"read@1", "change@2"}) {
		t.Fatalf("definition was changed or expanded %+v", got)
	}
	if got := boundStep(step, nil); got.Instruction != "original" || got.MaxIterations != 3 || !slices.Equal(got.Tools, step.Tools) {
		t.Fatal("unbound step lost its original instruction or tools")
	}
}

type workflowCatalog struct {
	dbgen.DBTX
	data []byte
}

func (c *workflowCatalog) QueryRow(_ context.Context, _ string, args ...any) pgx.Row {
	if len(args) != 1 || args[0] != "tenant" {
		panic("unexpected workflow configuration read")
	}
	return c
}

func (c *workflowCatalog) Scan(dest ...any) error {
	*dest[0].(*int64) = 1
	*dest[1].(*[]byte) = c.data
	return nil
}

func TestWorkflowAndGraphRestoreExactAgentAfterRebind(t *testing.T) {
	ctx := t.Context()
	g := neutralGraph()
	d := Definition{Name: "test-flow", Version: "1.0.0", Steps: []Step{
		{ID: "assess", Agent: &Agent{Instruction: "node", MaxIterations: 4}},
		{ID: "check", Graph: g.Reference()},
	}}
	p := &identity.Principal{TenantID: "tenant", Account: &genidentity.AccountRecord{ID: 3}}
	catalog := &workflowCatalog{data: []byte("{}")}
	e := &Engine{Core: &governance.Core{Q: dbgen.New(catalog)}}
	legacy := manifest{Definition: d, Format: 1, Hash: d.Hash()}
	if err := legacy.pinAgents(ctx, e.Core, p); err != nil || len(legacy.AgentPins) != 0 {
		t.Fatalf("unexpected migration of an inline flow %v", err)
	}
	bind := func(ref string) {
		t.Helper()
		agents := configuration.AgentCatalog{Agents: []configuration.Agent{
			{ID: "reviewer", Version: 1, Instruction: "original-private-instruction", ModelProfile: "deepseek"},
			{ID: "reviewer", Version: 2, Instruction: "updated-private-instruction", ModelProfile: "glm"},
		}, Bindings: map[string]string{}}
		for _, slot := range AgentSlots([]Definition{d}, []GraphDefinition{g}) {
			agents.Bindings[slot] = ref
		}
		raw, err := json.Marshal(map[string]any{"agent.catalog": agents})
		if err != nil {
			t.Fatal(err)
		}
		catalog.data = raw
	}
	bind("reviewer@1")
	m := legacy
	if err := m.pinAgents(ctx, e.Core, p); err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(m)
	if err != nil || strings.Contains(string(raw), "private-instruction") || len(m.AgentPins) != 2 {
		t.Fatalf("expected only references to two pinned steps %v", err)
	}
	bind("reviewer@2")
	restored, err := loadManifest(raw)
	if err != nil {
		t.Fatal(err)
	}
	state := execution{Tenant: p.TenantID, Manifest: restored}
	for _, step := range d.Steps {
		runCtx, agent, err := e.stepAgent(ctx, state, step)
		if err != nil || agent == nil || agent.Ref() != "reviewer@1" {
			t.Fatalf("new binding affected accepted run %v", err)
		}
		if cfg, err := ResolveModel(runCtx, e.Core, p); err != nil || cfg.Profile != "deepseek" {
			t.Fatal("restored model lost its pinned profile or digest")
		}
		before := catalog.data
		catalog.data = []byte(`{"aiModels.deepseek.model":"changed"}`)
		if _, err := ResolveModel(runCtx, e.Core, p); err == nil {
			t.Fatal("a changed model was used to continue an in-flight task")
		}
		catalog.data = before
		if _, agent, err := e.stepAgent(ctx, execution{Manifest: legacy}, step); err != nil || agent != nil {
			t.Fatal("legacy run picked up a newly created binding")
		}
	}
	catalog.data = []byte("{}")
	if _, _, err := e.stepAgent(ctx, state, d.Steps[0]); err == nil {
		t.Fatal("missing pinned version was silently replaced")
	}
	bind("")
	invalid := legacy
	if err := invalid.pinAgents(ctx, e.Core, p); err == nil {
		t.Fatal("a scene explicitly unbound after migration accepted a new run")
	}
}

type correctionModel struct {
	model.ToolCallingChatModel
	calls    int
	hasTools bool
}

func (m *correctionModel) Generate(_ context.Context, _ []*schema.Message, opts ...model.Option) (*schema.Message, error) {
	m.calls++
	initial := &model.Options{Tools: []*schema.ToolInfo{{Name: "write"}}}
	m.hasTools = len(model.GetCommonOptions(initial, opts...).Tools) > 0
	return schema.AssistantMessage(`{"ok":true}`, nil), nil
}

func TestWorkflowCorrectionDisablesToolsAndGeneratesOnce(t *testing.T) {
	chat := &correctionModel{}
	agent := &Agent{Output: contracts.Object(map[string]*contracts.Schema{"ok": contracts.Bool()}, "ok")}
	reply, ok := (&Engine{}).correct(t.Context(), chat, agent, "check", "invalid")
	if !ok || reply != `{"ok":true}` || chat.calls != 1 || chat.hasTools {
		t.Fatalf("unexpected correction %q calls=%d tools=%t", reply, chat.calls, chat.hasTools)
	}
}
