package configuration

import (
	"testing"

	"horizon/foundation/kernel/capability/contracts"
)

func TestSceneSelectionsKeepPinnedDefaultOutOfPersonalColumns(t *testing.T) {
	c := AgentCatalog{Agents: []Agent{
		{ID: "review", Version: 1, Name: "A", Collaboration: "workflow"},
		{ID: "review", Version: 2, Name: "B"},
		{ID: "report", Version: 1, SceneOnly: true},
	}, Bindings: map[string]string{}}
	if err := c.bind(WorkbenchSlot, "report@1"); contracts.Code(err) != "forbidden" {
		t.Fatalf("scene-only default accepted: %v", err)
	}
	if err := c.bind(WorkbenchSlot, "review@1"); err != nil {
		t.Fatal(err)
	}
	work := c.options(c.Bindings[WorkbenchSlot])
	if len(work) != 2 || work[0].Ref != "review@1" || !work[0].IsDefault || work[0].Collaboration != "workflow" || work[1].IsDefault || work[1].Collaboration != "" {
		t.Fatalf("workbench versions: %+v", work)
	}
	if personal := c.options(""); len(personal) != 1 || personal[0].Ref != "review@2" || personal[0].IsDefault {
		t.Fatalf("personal column versions: %+v", personal)
	}
}

func TestSceneInventoryDistinguishesExplicitRemovalAndUnmigrated(t *testing.T) {
	c := AgentCatalog{Agents: []Agent{{ID: "review", Version: 1}}, Bindings: map[string]string{}}
	for _, ref := range []string{"review@1", ""} {
		if err := c.bind(BrowserSlot, ref); err != nil {
			t.Fatal(err)
		}
	}
	if err := c.bind(ChatSlot, ""); err != nil {
		t.Fatal(err)
	}
	rows := c.scenes([]string{"workflow:review/1/check", "graph:analyze/1"}, map[string]string{"component:custom": "/analysis"})
	got := map[string]bool{}
	for _, row := range rows {
		slot := row["slot"].(string)
		if _, exists := got[slot]; exists || row["ref"] != nil {
			t.Fatalf("duplicate scene or stale binding: %v", row)
		}
		got[slot] = row["required"].(bool)
	}
	for slot, required := range map[string]bool{BrowserSlot: true, ChatSlot: false, "component:custom": true, "workflow:review/1/check": false, "graph:analyze/1": false} {
		if value, ok := got[slot]; !ok || value != required || !validScene(slot) {
			t.Fatalf("unexpected %s: %v", slot, got)
		}
	}
	for _, slot := range []string{"workflow:review//check", "graph:/1", "fixed:example", "assistant:other"} {
		if validScene(slot) {
			t.Errorf("accepted malformed or immutable slot %q", slot)
		}
	}
}
