package sample

import ar "horizon/foundation/kernel/applicationruntime"

func RuntimeApplication() ar.ApplicationV2 {
	const permission = "scaffoldsample.record.list"
	const title = "capability:records.title"
	p := &ar.ApplicationV3{ID: "scaffoldsample", Source: "com.horizon.scaffoldsample", Version: "1.0.0", SchemaVersion: "3.0", RuntimeCompatibility: "3.0", Route: "/scaffoldsample", LabelKey: title, Permission: permission}
	p.Providers = []ar.Provider{{ID: "rows", Capability: ar.Ref(permission), KeyField: "id", ResultPath: "items", Input: []ar.Mapping{{Target: "limit", Value: ar.Expression{Kind: "literal", Literal: "20"}}}}}
	block := func(c ar.ComponentSpec) ar.Node {
		return ar.Node{Type: "layout", Layout: &ar.LayoutSpec{ID: c.ID + "-layout", Kind: "stack", Props: ar.LayoutProps{Direction: "column"}, Children: []ar.Node{{Type: "component", Component: &c}}}}
	}
	create := block(ar.ComponentSpec{ID: "create", Kind: "inline-input", Version: "1.0", Props: map[string]any{
		"inputId": "record-title", "labelKey": "capability:records.titleLabel", "placeholderKey": "capability:records.titlePlaceholder", "submitKey": "capability:records.create", "pendingKey": "capability:records.creating",
	}, Events: []ar.EventBinding{{Event: "submit", Action: "invoke", Target: "scaffoldsample.record.create@1.0.0", Payload: ar.Expression{Kind: "object", Fields: []ar.Mapping{{Target: "title", Value: ar.Expression{Kind: "path", Path: "event.value"}}}}}}})
	table := block(ar.ComponentSpec{ID: "records", Kind: "content-table", Version: "1.0", Data: "$_rows", Props: map[string]any{"emptyKey": "capability:records.empty", "columns": []any{map[string]any{"labelKey": "capability:records.columns.title", "fields": []any{map[string]any{"path": "title"}}}}}})
	root := &ar.LayoutSpec{ID: "records-root", Kind: "stack", Props: ar.LayoutProps{Direction: "column", Gap: "16px"}, Data: []ar.DataSpec{{ID: "_rows", Provider: "rows"}}, Children: []ar.Node{create, table}}
	p.Pages = []ar.PageV3{{SchemaVersion: "3.0", LayoutVersion: "1.1", ID: "scaffoldsample.list", Route: p.Route, Permission: permission, TitleKey: title, Root: ar.Node{Type: "layout", Layout: root}}}
	return ar.ApplicationV2{ID: p.ID, Version: p.Version, Source: p.Source, Permission: p.Permission, Route: p.Route, LabelKey: p.LabelKey, Protocol: p, SchemaVersion: p.SchemaVersion, RuntimeCompatibility: p.RuntimeCompatibility}
}
