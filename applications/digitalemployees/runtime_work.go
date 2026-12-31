package digitalemployees

import (
	"sync"

	ar "horizon/foundation/kernel/applicationruntime"
)

const workspaceKind = "digital-employee-workspace"

var registerWorkspace = sync.OnceFunc(func() {
	ar.RegisterUIContracts(ar.UIContract{
		Name: workspaceKind, Version: "1.0", Category: "element",
		Description: "Configure digital employees, inspect agent executions and review their drafts.",
		PropsSchema: `{"type":"object","properties":{"view":{"type":"string","enum":["employees","runs","detail","review"]}},"required":["view"],"additionalProperties":false}`,
		Events:      []string{}, Slots: []string{},
		ReadOnly: "Disable consultation, configuration changes, execution, publishing and draft review.",
		Example:  `{"type":"component","component":{"id":"employees-workspace","kind":"digital-employee-workspace","version":"1.0","props":{"view":"employees"}}}`,
	})
})

func RuntimeApplication() ar.ApplicationV2 {
	manifest := Plugin{}.Manifest()
	employees := workspacePage("post.list", "", "employees", "post.list")
	runs := workspacePage("run.list", "/runs", "runs", "run.list")
	return applicationVersion(&ar.ApplicationV3{
		SchemaVersion: "3.0", RuntimeCompatibility: "3.0", ID: "digitalemployees", Version: manifest.Version,
		Source: manifest.ID, LabelKey: runtimeKey + "title", Permission: employees.Permission, Route: runtimePath,
		Pages: []ar.PageV3{
			employees, runs,
			workspacePage("run.detail", "/runs/:id", "detail", "run.get"),
			workspacePage("draft.review", "/drafts/:id", "review", "draft.get"),
		},
		Navigation: []ar.Navigation{
			{PageID: employees.ID, LabelKey: employees.TitleKey, Icon: "users"},
			{PageID: runs.ID, LabelKey: runs.TitleKey, Icon: "list"},
		},
	})
}

func workspacePage(id, suffix, view, permission string) ar.PageV3 {
	component := ar.ComponentSpec{
		ID: view + "-workspace", Kind: workspaceKind, Version: "1.0",
		Props: map[string]any{"view": view},
	}
	return ar.PageV3{
		SchemaVersion: "3.0", LayoutVersion: ar.CurrentLayoutVersion, ID: id, Route: runtimePath + suffix,
		TitleKey: runtimeKey + "work." + view, SubtitleKey: runtimeKey + "work.description." + view,
		Permission: runtimeAction + permission,
		Root: ar.Node{Type: "layout", Layout: &ar.LayoutSpec{
			ID: view + "-root", Kind: "grid", Props: ar.LayoutProps{GridColumns: new(12), Width: "full"},
			Children: []ar.Node{region(component)},
		}},
	}
}
