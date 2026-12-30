package digitalemployees

import (
	"slices"
	"testing"

	ar "horizon/foundation/kernel/applicationruntime"
	"horizon/foundation/kernel/capability/contracts"
	"horizon/foundation/kernel/plugin/plugintest"
)

func TestRuntimeWorkspaceDeployment(t *testing.T) {
	catalog := plugintest.Contract(t, Plugin{Module: New(nil)}).Catalog
	defs := make([]contracts.Definition, len(catalog.Entries))
	for i, entry := range catalog.Entries {
		defs[i] = entry.Definition
	}
	active, snapshots, err := ar.AssembleDeployment(catalog.Applications, Entities(), defs)
	if err != nil {
		t.Fatal(err)
	}
	if len(active) != 1 || active[0].PluginVersion != "1.2.0" || len(snapshots) != 2 {
		t.Fatalf("expected workspace and retained 1.1 workspace, got %d active and %d snapshots", len(active), len(snapshots))
	}
	assertWorkspace(t, active[0].Protocol)
	for _, snapshot := range catalog.Applications {
		if snapshot.Protocol == nil || snapshot.Protocol.Version != snapshot.Version {
			t.Fatalf("missing or mismatched workspace protocol for %s", snapshot.Version)
		}
		assertWorkspace(t, snapshot.Protocol)
	}
}

func assertWorkspace(t *testing.T, app *ar.ApplicationV3) {
	t.Helper()
	if app.Permission != "digitalEmployee.post.list" || len(app.Pages) != 4 || len(app.Navigation) != 2 ||
		app.Navigation[0].PageID != "post.list" || app.Navigation[1].PageID != "run.list" {
		t.Fatalf("unexpected workspace navigation %+v", app.Navigation)
	}
	for _, want := range []struct{ id, route, permission, view string }{
		{"post.list", "/digital-employees", "post.list", "employees"},
		{"run.list", "/digital-employees/runs", "run.list", "runs"},
		{"run.detail", "/digital-employees/runs/:id", "run.get", "detail"},
		{"draft.review", "/digital-employees/drafts/:id", "draft.get", "review"},
	} {
		i := slices.IndexFunc(app.Pages, func(page ar.PageV3) bool { return page.ID == want.id })
		if i < 0 {
			t.Fatalf("missing workspace page %s", want.id)
		}
		page := app.Pages[i]
		if page.Route != want.route || page.Permission != prefix+want.permission || page.LayoutVersion != ar.CurrentLayoutVersion ||
			page.TitleKey != runtimeKey+"work."+want.view || page.SubtitleKey != runtimeKey+"work.description."+want.view {
			t.Errorf("unexpected route, permission or caption for %s", want.id)
		}
		root := page.Root.Layout
		if root == nil || root.Kind != "grid" || root.Props.GridColumns == nil || *root.Props.GridColumns != 12 ||
			len(root.Children) != 1 || root.Children[0].Layout == nil || len(root.Children[0].Layout.Children) != 1 {
			t.Fatalf("expected one workspace region on %s", want.id)
		}
		c := root.Children[0].Layout.Children[0].Component
		if c == nil || c.Kind != "digital-employee-workspace" || c.Version != "1.0" || len(c.Props) != 1 || c.Props["view"] != want.view {
			t.Errorf("workspace view mismatch on %s", want.id)
		}
	}
}
