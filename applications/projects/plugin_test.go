package projects

import (
	"reflect"
	"testing"

	ar "horizon/foundation/kernel/applicationruntime"
	"horizon/foundation/kernel/plugin/plugintest"
)

func TestStoryLibraryProjectTabs(t *testing.T) {
	p := Plugin{Module: New(nil)}
	manager := plugintest.Contract(t, p)
	if p.Manifest().Version != "2.0.11" || RuntimeApplication().Version != p.Manifest().Version {
		t.Fatal("project plugin and latest application must both expose the stories tab")
	}
	detail := func(version string) *ar.ComponentSpec {
		t.Helper()
		for _, app := range manager.Catalog.Applications {
			if app.Version != version || app.PluginVersion != version {
				continue
			}
			for _, page := range app.Protocol.Pages {
				if page.ID == "project.detail" {
					return page.Root.Layout.Children[0].Layout.Children[0].Component
				}
			}
		}
		t.Fatalf("project detail not registered for %s", version)
		return nil
	}
	var original []ar.EventBinding
	for _, tc := range []struct {
		version string
		order   []string
		views   map[string]map[string]any
	}{
		{"2.0.10", []string{"overview", "requirements", "plans", "tasks", "members", "scope"},
			map[string]map[string]any{"requirements": {}}},
		{"2.0.11", []string{"overview", "stories", "requirements", "plans", "tasks", "members", "scope"},
			map[string]map[string]any{"stories": {"view": "stories"}, "requirements": {"view": "flows"}}},
	} {
		tabs := detail(tc.version)
		items := tabs.Props["tabs"].([]map[string]any)
		if len(items) != len(tc.order) || len(tabs.Content.Children) != len(tc.order) {
			t.Fatalf("%s: mismatched tab count %v", tc.version, items)
		}
		for i, id := range tc.order {
			item := items[i]
			panel := tabs.Content.Children[i].Layout.Children[0].Component
			if item["id"] != id || item["labelKey"] != "projects:tabs."+id || panel.Props["tab"] != id {
				t.Fatalf("%s: expected %s at %d, got %v / %v", tc.version, id, i, item, panel.Props)
			}
			props, library := tc.views[id]
			if !library {
				continue
			}
			layout := panel.Content.Children[0].Layout
			component := layout.Children[0].Component
			wantID := map[string]string{"stories": "story-directory", "requirements": "story-library"}[id]
			if item["permission"] != libraryRead || layout.ID != wantID+"-panel" || component.ID != wantID ||
				component.Kind != "project-story-library" || component.Version != "1.0" || component.Data != "$project" || !reflect.DeepEqual(component.Props, props) {
				t.Fatalf("%s: wrong library on %s: %v / %s / %s / %v", tc.version, id, item, layout.ID, component.ID, component.Props)
			}
			if tc.version == "2.0.10" {
				original = component.Events
				if len(original) != 2 || original[0].Event != "load" || original[0].Target != libraryRead+"@1.0.0" ||
					original[1].Event != "save" || original[1].Target != librarySave+"@1.0.0" || original[1].IdempotencyKey == nil {
					t.Fatal("unexpected library events")
				}
			} else if !reflect.DeepEqual(component.Events, original) {
				t.Fatalf("library bindings changed for %s", id)
			}
		}
	}
}

func TestPluginContractPreservesModuleDeclarations(t *testing.T) {
	module := New(nil)
	manager := plugintest.Contract(t, Plugin{Module: module})
	direct := module.Entries()
	if len(manager.Catalog.Entries) != len(direct) {
		t.Fatalf("entry count: got %d want %d", len(manager.Catalog.Entries), len(direct))
	}
	for i, entry := range direct {
		// The plugin manager derives the runtime installation and application
		// keys from the manifest; the deployment no longer rewrites entries.
		want := entry.Definition
		want.Installation = "com.horizon.projects"
		want.Application = "projects"
		if want.Name == "project.create" && want.Version == projectCreateVersion {
			want.WorkflowHash = createWorkflow().Hash()
		}
		got := manager.Catalog.Entries[i]
		if !reflect.DeepEqual(got.Definition, want) || (got.Handler.Execute == nil) != (entry.Handler.Execute == nil) || (got.Handler.ExecuteTx == nil) != (entry.Handler.ExecuteTx == nil) {
			t.Fatalf("entry %d changed", i)
		}
	}
	if !reflect.DeepEqual(manager.Catalog.Entities, Entities()) {
		t.Fatal("entity declarations changed")
	}
	counts := map[string]int{}
	for _, extension := range manager.Catalog.Extensions {
		counts[extension.Type]++
	}
	for _, kind := range []string{"capability", "entity", "permission", "event"} {
		if counts[kind] == 0 {
			t.Errorf("missing %s extensions", kind)
		}
	}
}
