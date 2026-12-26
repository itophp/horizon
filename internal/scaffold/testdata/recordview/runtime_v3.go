package recordview

import ar "horizon/foundation/kernel/applicationruntime"

func RuntimeApplication() ar.ApplicationV2 {
	p := &ar.ApplicationV3{ID: "recordview", Source: "com.horizon.recordview", Version: "1.0.0", SchemaVersion: "3.0", RuntimeCompatibility: "3.0", Route: "/recordview", LabelKey: "recordview:title"}

	p.Permission = "example.record.list"
	p.Providers = []ar.Provider{{ID: "records", Capability: ar.CapabilityRef{Name: "example.record.list", Version: "1.0.0"}, KeyField: "id", ResultPath: "records"}}
	table := &ar.ComponentSpec{ID: "records-table", Kind: "content-table", Version: "1.0", Data: "$_records", Props: map[string]any{
		"emptyKey": "recordview:empty", "columns": []any{
			map[string]any{"labelKey": "recordview:columns.title", "fields": []any{map[string]any{"path": "title"}}},
			map[string]any{"labelKey": "recordview:columns.status", "fields": []any{map[string]any{"path": "status"}}},
		}}}
	root := &ar.LayoutSpec{ID: "records-root", Kind: "stack", Props: ar.LayoutProps{Direction: "column", Width: "full"},
		Data: []ar.DataSpec{{ID: "_records", Provider: "records"}}, Children: []ar.Node{{Type: "component", Component: table}}}
	page := ar.PageV3{SchemaVersion: "3.0", LayoutVersion: "1.1", ID: "recordview.list", TitleKey: p.LabelKey, Route: p.Route, Permission: p.Permission, Root: ar.Node{Type: "layout", Layout: root}}
	p.Pages = []ar.PageV3{page}
	p.Navigation = []ar.Navigation{{PageID: page.ID, LabelKey: p.LabelKey, Icon: "list"}}

	return ar.ApplicationV2{ID: p.ID, Version: p.Version, Source: p.Source, Permission: p.Permission, Route: p.Route, LabelKey: p.LabelKey, Protocol: p, SchemaVersion: p.SchemaVersion, RuntimeCompatibility: p.RuntimeCompatibility}
}
