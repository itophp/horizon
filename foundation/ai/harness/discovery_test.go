package harness

import (
	"context"
	"strings"
	"testing"

	"github.com/cloudwego/eino/components/tool"
	"github.com/cloudwego/eino/schema"
	aicontext "horizon/foundation/ai/context"
	ar "horizon/foundation/kernel/applicationruntime"
	"horizon/foundation/kernel/capability/contracts"
)

type contextTool struct{ d contracts.Definition }

func (c contextTool) Definition() contracts.Definition { return c.d }
func (c contextTool) Info(context.Context) (*schema.ToolInfo, error) {
	return &schema.ToolInfo{Name: c.d.ToolName()}, nil
}

func TestSearchContextUsesAuthorizedActionsAndOneHopOnly(t *testing.T) {
	available := []tool.BaseTool{}
	for _, entity := range []string{"root", "child", "grandchild", "parent"} {
		available = append(available, contextTool{d: contracts.Definition{Name: entity + ".list", Version: "2.0.0", Entity: entity}})
	}
	block := aicontext.Context{
		Permissions: []string{"browser.only", "restricted.delete"},
		Entities: []aicontext.EntityContext{
			{Name: "root", Relations: []contracts.Relation{{Name: "children", Target: "child"}, {Name: "secret", Target: "restricted"}}},
			{Name: "child", Relations: []contracts.Relation{{Name: "links", Target: "grandchild"}}},
			{Name: "parent", Relations: []contracts.Relation{{Name: "root", Target: "root"}}},
			{Name: "restricted"},
		},
		Semantic: &ar.SemanticContext{EntityRef: "root", AvailableActions: []ar.SemanticAction{
			{ID: "valid", Capability: ar.CapabilityRef{Name: "root.list", Version: "2.0.0"}},
			{ID: "wrong-version", Capability: ar.CapabilityRef{Name: "root.list", Version: "1.0.0"}},
			{ID: "no-grant", Capability: ar.CapabilityRef{Name: "restricted.delete", Version: "1.0.0"}},
		}},
	}
	projected := discoveryContext(block, available)
	prompt := projected.Prompt()
	for _, forbidden := range []string{"wrong-version", "no-grant", "browser.only", "secret", "restricted"} {
		if strings.Contains(prompt, forbidden) {
			t.Errorf("unavailable context %s reached model", forbidden)
		}
	}
	if !strings.Contains(prompt, `"id":"valid"`) || !strings.Contains(prompt, "children->child") {
		t.Errorf("lost active metadata: %s", prompt)
	}
	q := discoveryQuery("help", projected)
	if len(q.Related) != 2 || !q.Related["child"] || !q.Related["parent"] {
		t.Errorf("wrong one-hop context: %v", q.Related)
	}
	if len(block.Semantic.AvailableActions) != 3 || len(block.Entities[0].Relations) != 2 || block.Entities[3].Name != "restricted" {
		t.Fatal("mutated source context")
	}
}
