package hr

import ar "horizon/foundation/kernel/applicationruntime"

const (
	capacityPage       = "hr.capacity"
	capacityAdjustment = "hr-capacity-adjustment"
)

func registerCapacityContracts() {
	ar.RegisterUIContracts(ar.UIContract{Name: capacityAdjustment, Version: "1.0", Category: "element",
		Description: "Compare the current allocation and record a departmental job headcount from the selected month.",
		PropsSchema: `{"type":"object","additionalProperties":false}`, Events: []string{"options", "jobOptions", "adjust", "reload"}, Slots: []string{}, Binding: "data",
		ReadOnly: "Show the reporting cut-off without the adjustment form.",
		Example:  `{"type":"component","component":{"id":"adjust","kind":"hr-capacity-adjustment","version":"1.0","props":{}}}`})
}

func addCapacityPage(app *ar.ApplicationV3) {
	app.Providers = append(app.Providers, ar.Provider{ID: capacityPage, Capability: ar.Ref(capacityListName), KeyField: "id", Pagination: "none",
		Input: []ar.Mapping{ar.Bind("month", "query.month")}})
	var body []ar.Node
	for _, name := range []string{"headcount", "occupied", "vacancies", "excess", "unplanned", "unmatched"} {
		tile := region("metric-"+name, "metric-value", "", object{"titleKey": "hr:capacity." + name})
		tile.Layout.Props = ar.LayoutProps{ColumnSpan: new(12), Responsive: map[string]ar.LayoutProps{
			"sm": {ColumnSpan: new(6)}, "md": {ColumnSpan: new(4)}, "xl": {ColumnSpan: new(2)},
		}}
		tile.Layout.Children[0].Component.Bindings = []ar.Mapping{ar.Bind("value", "data.capacity."+name)}
		body = append(body, tile)
	}
	editor := region("adjust", capacityAdjustment, "$capacity", object{},
		action("options", referenceName, false, "source", "search", "ids"),
		action("jobOptions", catalogName("job", "options"), false, "search", "ids"),
		action("adjust", capacityAdjustName, true, "month", "departmentId", "jobId", "headcount", "baseId"),
		ar.EventBinding{Event: "reload", Action: "refresh", Target: "capacity"})
	editor.Layout.Props.ColumnSpan = new(12)
	columns := []object{
		{"name": "department", "labelKey": "hr:roster.department"},
		{"name": "job", "labelKey": "hr:fields.job"},
		{"name": "status", "labelKey": "hr:capacity.status", "display": "enumBadge", "prefixKey": "hr:capacity.states."},
	}
	for _, key := range []string{"headcount", "occupied", "vacancies", "excess", "arrivals", "incoming", "outgoing", "since"} {
		columns = append(columns, object{"name": key, "labelKey": "hr:capacity." + key})
	}
	table := region("positions", "table-panel", "$capacity", object{
		"panelHeading": object{"titleKey": "hr:capacity.breakdown", "icon": "users"},
		"keyField":     "id", "rowsPath": "items", "columns": columns, "search": false,
	})
	table.Layout.Props.ColumnSpan = new(12)
	history := region("adjustments", "table-panel", "$capacity", object{
		"panelHeading": object{"titleKey": "hr:capacity.history", "icon": "file-text"},
		"keyField":     "id", "rowsPath": "history", "search": false, "columns": []object{
			{"name": "department", "labelKey": "hr:roster.department"},
			{"name": "job", "labelKey": "hr:fields.job"},
			{"name": "headcount", "labelKey": "hr:capacity.headcount"},
			{"name": "author", "labelKey": "hr:capacity.author"},
			{"name": "createdAt", "labelKey": "hr:capacity.createdAt", "display": "date"},
		},
	})
	history.Layout.Props.ColumnSpan = new(12)
	app.Pages = append(app.Pages, page(capacityPage, "/hr/capacity", "capacity.title", capacityListName, "capacity",
		[]ar.Node{monthPanel("capacity"), rosterLink("dashboard")}, append(body, editor, table, history)))
}
