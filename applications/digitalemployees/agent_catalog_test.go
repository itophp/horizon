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
		configuration.Agent{ID: "manager", Name: "Coordinator", Version: 1},
		configuration.Agent{ID: "manager", Name: "Coordinator", Version: 2},
		configuration.Agent{ID: "only", Name: "V1", Version: 1},
		configuration.Agent{ID: "only", Name: "V2", Version: 2},
		configuration.Agent{ID: "scene", Name: "Scene", Version: 1, SceneOnly: true},
		configuration.Agent{ID: "all", Name: "All", Version: 1, AllTools: true},
		configuration.Agent{ID: "tools", Name: "Tools", Version: 1, Tools: []string{"example.read@1.0.0"}},
		configuration.Agent{ID: "context", Name: "Context", Version: 1, ContextSources: []string{"workspace"}},
		configuration.Agent{ID: "memory", Name: "Memory", Version: 1, ContextSources: []string{"memory"}},
		configuration.Agent{ID: "team", Name: "Team", Version: 1, Collaboration: "workflow", SubAgents: []configuration.SubAgent{{Ref: "only@1"}}},
	)
	items, err := agentCatalog(t.Context(), q, "here")
	if err != nil || len(items) != 5 || !slices.Contains(items, AgentRef{"only@2", "V2"}) ||
		!slices.Contains(items, AgentRef{"all@1", "All"}) || !slices.Contains(items, AgentRef{"context@1", "Context"}) ||
		!slices.Contains(items, AgentRef{"tools@1", "Tools"}) || !slices.Contains(items, AgentRef{"manager@2", "Coordinator"}) {
		t.Fatalf("unexpected employee catalog %v %v", items, err)
	}
	pins, err := resolvePostAgents(t.Context(), q, "here", PostConfig{Agents: []string{"only@1", "tools@1"}})
	if err != nil || !slices.Equal(pins, []AgentRef{{"only@1", "V1"}, {"tools@1", "Tools"}}) {
		t.Fatalf("post reference was moved %v %v", pins, err)
	}
	for _, ref := range []string{"scene@1", "memory@1", "team@1", "otherTenant@1", ""} {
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
	profile, err := pinnedAgent(ctx, s, pins[0])
	if err != nil || profile.Selection != "pinned" || profile.Ref() != "only@1" {
		t.Fatalf("runtime did not resolve pinned profile %v %v", profile, err)
	}
	withTools, err := pinnedAgent(ctx, s, pins[1])
	if err != nil || !slices.Equal(withTools.Tools, []string{"example.read@1.0.0"}) {
		t.Fatalf("lost published tools: %+v, %v", withTools, err)
	}
	for _, pin := range []AgentRef{{"scene@1", "Scene"}, {"memory@1", "Memory"}, {"only@1", "Wrong"}} {
		if _, err := pinnedAgent(ctx, s, pin); err == nil {
			t.Fatal("an unavailable profile was permitted during execution")
		}
	}
	revoked := identity.WithPrincipal(ctx, &identity.Principal{TenantID: "here", Account: p.Account})
	if _, err := pinnedAgent(revoked, s, pins[0]); governance.Code(err) != "forbidden" {
		t.Fatalf("removed model permission not respected %v", err)
	}
}
