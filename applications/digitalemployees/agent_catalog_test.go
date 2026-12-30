package digitalemployees

import (
	"context"
	"encoding/json"
	"slices"
	"testing"

	"github.com/jackc/pgx/v5"
	"horizon/foundation/ai/configuration"
	"horizon/foundation/ai/harness"
	genidentity "horizon/foundation/gen/identity"
	"horizon/foundation/kernel/capability/contracts"
	"horizon/foundation/system/governance"
	"horizon/foundation/system/identity"
	"horizon/internal/repository/dbgen"
)

type tenantAgents struct {
	dbgen.DBTX
	tenant string
	raw    []byte
}

func (c *tenantAgents) QueryRow(_ context.Context, _ string, args ...any) pgx.Row {
	if len(args) != 1 || args[0] != c.tenant {
		panic("unscoped agent catalog read")
	}
	return c
}

func (c *tenantAgents) Scan(dest ...any) error {
	*dest[0].(*int64) = 1
	*dest[1].(*[]byte) = c.raw
	return nil
}

func catalogQueries(t *testing.T, agents ...configuration.Agent) *dbgen.Queries {
	t.Helper()
	raw, err := json.Marshal(map[string]any{"agent.catalog": configuration.AgentCatalog{Agents: agents,
		Bindings: map[string]string{configuration.WorkbenchSlot: "default@1"}}})
	if err != nil {
		t.Fatal(err)
	}
	return dbgen.New(&tenantAgents{tenant: "here", raw: raw})
}

func TestAgentCatalogAndPinnedExecution(t *testing.T) {
	q := catalogQueries(t,
		configuration.Agent{ID: "manager", Name: "Aiva", Version: 1},
		configuration.Agent{ID: "manager", Name: "Aiva", Version: 2},
		configuration.Agent{ID: "only", Name: "V1", Version: 1},
		configuration.Agent{ID: "only", Name: "V2", Version: 2},
		configuration.Agent{ID: "scene", Name: "Scene", Version: 1, SceneOnly: true},
		configuration.Agent{ID: "all", Name: "All", Version: 1, AllTools: true},
		configuration.Agent{ID: "tools", Name: "Tools", Version: 1, Tools: []string{"example.read@1.0.0"}},
		configuration.Agent{ID: "context", Name: "Context", Version: 1, ContextSources: []string{"workspace"}},
		configuration.Agent{ID: "team", Name: "Team", Version: 1, Collaboration: "workflow", SubAgents: []configuration.SubAgent{{Ref: "only@1"}}},
	)
	items, aiva, err := agentCatalog(t.Context(), q, "here")
	if err != nil || len(items) != 2 || !slices.Contains(items, AgentRef{"only@2", "V2"}) ||
		!slices.Contains(items, AgentRef{"tools@1", "Tools"}) || aiva == nil || *aiva != (AgentRef{"manager@1", "Aiva"}) {
		t.Fatalf("unexpected employee catalog %v %v %v", items, aiva, err)
	}
	pins, err := resolvePostAgents(t.Context(), q, "here", PostConfig{Agents: []string{"only@1", "tools@1"}})
	if err != nil || !slices.Equal(pins, []AgentRef{{"only@1", "V1"}, {"tools@1", "Tools"}}) {
		t.Fatalf("post reference was moved %v %v", pins, err)
	}
	for _, ref := range []string{"manager@1", "manager@2", "scene@1", "all@1", "context@1", "team@1", "otherTenant@1", ""} {
		if _, err := resolvePostAgents(t.Context(), q, "here", PostConfig{Agents: []string{ref}}); err == nil {
			t.Fatalf("accepted prohibited reference %q", ref)
		}
	}

	s := &harness.Service{Core: &governance.Core{Q: q}}
	p, err := identity.NewPrincipal(&genidentity.AccountRecord{ID: 3}, "here", []*genidentity.PermissionGrant{{Permission: "assistant:use", Effect: "allow"}})
	if err != nil {
		t.Fatal(err)
	}
	ctx := identity.WithPrincipal(t.Context(), p)
	profile, err := pinnedAgent(ctx, s, pins[0], false)
	if err != nil || profile.Selection != "pinned" || profile.Ref() != "only@1" {
		t.Fatalf("runtime did not resolve pinned profile %v %v", profile, err)
	}
	if _, err := pinnedAgent(ctx, s, *aiva, true); err != nil {
		t.Fatal(err)
	}
	withTools, err := pinnedAgent(ctx, s, pins[1], false)
	if err != nil || !slices.Equal(withTools.Tools, []string{"example.read@1.0.0"}) {
		t.Fatalf("lost published tools: %+v, %v", withTools, err)
	}
	for _, pin := range []AgentRef{*aiva, {"context@1", "Context"}, {"only@1", "Wrong"}} {
		if _, err := pinnedAgent(ctx, s, pin, false); err == nil {
			t.Fatal("an unavailable profile was permitted during execution")
		}
	}
	revoked := identity.WithPrincipal(ctx, &identity.Principal{TenantID: "here", Account: p.Account})
	if _, err := pinnedAgent(revoked, s, pins[0], false); governance.Code(err) != "forbidden" {
		t.Fatalf("removed model permission not respected %v", err)
	}
}

func TestAivaNeedsUniqueTenantVersion(t *testing.T) {
	first := configuration.Agent{ID: "a", Name: "Aiva", Version: 1}
	other := configuration.Agent{ID: "b", Name: "Aiva", Version: 1}
	if _, _, err := agentCatalog(t.Context(), catalogQueries(t, first, other), "here"); contracts.Code(err) != "conflict" {
		t.Fatal("ambiguous Aiva selected")
	}
	for _, q := range []*dbgen.Queries{
		catalogQueries(t),
		catalogQueries(t, configuration.Agent{ID: "a", Name: "Aiva", Version: 1, AllTools: true}),
		catalogQueries(t, configuration.Agent{ID: "a", Name: "Aiva", Version: 1, Tools: []string{"example.read@1.0.0"}}),
	} {
		if _, aiva, err := agentCatalog(t.Context(), q, "here"); err != nil || aiva != nil {
			t.Fatal("missing or privileged manager replaced by a default")
		}
	}
}

func TestAivaSuggestionContract(t *testing.T) {
	aiva := AgentRef{"management@1", "Aiva"}
	items := []AgentRef{{"one@1", "First"}, {"two@1", "Second"}}
	ok := `{"answer":"Draft","suggestion":{"role":"Review","mode":"multi","agents":["one@1","two@1"],"instruction":"Prepare a draft."}}`
	for _, text := range []string{ok, "```json\n" + ok + "\n```", `{"answer":"Explanation"}`} {
		result, err := parseAivaAnswer(text, aiva, items)
		if err != nil || result["agent"].(map[string]any)["ref"] != aiva.Ref {
			t.Fatalf("actual manager missing %v %v", result, err)
		}
		for _, d := range postDefinitions() {
			if d.Name == prefix+"aiva.ask" {
				if err := d.Output.ValidateValue(result); err != nil {
					t.Fatalf("Gateway output rejected %v", err)
				}
			}
		}
	}
	for _, text := range []string{
		`{"answer":" ","suggestion":{}}`, `{"answer":"<think>hidden</think>"}`,
		`{"answer":"x","agent":{"ref":"impersonator@1"}}`,
		`{"answer":"x","suggestion":{"enabled":true}}`,
		`{"answer":"x","suggestion":{"agents":["another-tenant@1"]}}`,
		`{"answer":"x","suggestion":{"agents":["management@1"]}}`,
		`{"answer":"x","suggestion":{"agents":["one@1","one@1"]}}`,
		`{"answer":"x","suggestion":{"mode":"multi","agents":["one@1"]}}`,
		`{"answer":"x","suggestion":{"source":"rawMailbox"}}`,
		`{"answer":"x","suggestion":{"instruction":"<think>hidden</think>"}}`,
		`{"answer":"x"}{"answer":"extra"}`,
	} {
		if got, err := parseAivaAnswer(text, aiva, items); err == nil || got != nil {
			t.Fatalf("unsafe suggestion accepted %v", got)
		}
	}
}
