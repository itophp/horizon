package hr

import (
	ar "horizon/foundation/kernel/applicationruntime"
	c "horizon/foundation/kernel/capability/contracts"
)

const (
	jobPage           = "hr.jobs"
	gradePage         = "hr.grades"
	catalogEditorKind = "hr-catalog-editor"
	monthKind         = "hr-workforce-month"
)

func monthPanel(source string) ar.Node {
	return region("month-control", monthKind, "$"+source, object{})
}

func catalogFilters() (*c.Schema, []ar.ListFilterField) {
	fields := []ar.ListFilterField{
		{Key: "keyword", LabelKey: "hr:catalog.search", ValueType: "string", Conditions: []string{"contains"}, DefaultCondition: "contains", DefaultVisible: true},
		{Key: "status", LabelKey: "hr:catalog.status", ValueType: "enum", Conditions: []string{"eq"}, DefaultCondition: "eq", DefaultVisible: true,
			Options: []ar.ListFilterOption{{Value: "active", LabelKey: "hr:catalog.states.active"}, {Value: "disabled", LabelKey: "hr:catalog.states.disabled"}}},
	}
	return c.ListFilters(map[string]c.ListFilterRule{"keyword": {Value: c.Str(1, 255), Conditions: fields[0].Conditions}, "status": {Value: c.Enum("active", "disabled"), Conditions: fields[1].Conditions}}), fields
}

func catalogLink(kind string) ar.Node {
	return goTo("go-"+kind, "catalog."+kind, "hr."+kind+"s", catalogName(kind, "list"))
}

func addCatalogPages(app *ar.ApplicationV3) {
	_, filters := catalogFilters()
	for _, kind := range []string{"job", "grade"} {
		id := "hr." + kind + "s"
		catalogDetailPage := "hr." + kind + "Detail"
		other := "grade"
		if kind == "grade" {
			other = "job"
		}
		app.Providers = append(app.Providers, ar.Provider{ID: id, Capability: ar.Ref(catalogName(kind, "list")), KeyField: "id", Pagination: "server", PageSize: rosterPageSize, Filters: filters, Input: []ar.Mapping{ar.Bind("page", "query.page"), ar.Bind("pageSize", "query.pageSize")}})
		editor := region("add-entry", catalogEditorKind, "$catalog", object{"listFilters": false},
			action("create", catalogName(kind, "create"), true, "code", "name"), ar.EventBinding{Event: "reload", Action: "refresh", Target: "catalog"})
		commands := []ar.Node{rosterLink("dashboard"), catalogLink(other), editor}
		counts := metricStrip("catalog", "catalog-", "catalog.metrics.",
			[]string{"total", "active", "disabled"}, ar.LayoutProps{ColumnSpan: new(8)})
		panel := region("catalog-list", "table-panel", "$catalog", object{
			"keyField": "id", "rowsPath": "items", "columns": []object{
				{"name": "code", "labelKey": "hr:catalog.code", "display": "mono"},
				{"name": "name", "labelKey": "hr:catalog.name"},
				{"name": "status", "labelKey": "hr:catalog.status", "display": "enumBadge", "prefixKey": "hr:catalog.states."},
				{"name": "updatedAt", "labelKey": "hr:catalog.updated", "display": "date"}},
			"search": false, "serverPage": true, "defaultPageSize": rosterPageSize, "totalPath": "total",
			"rowActions": []object{{"mode": "event", "event": "open", "permission": catalogName(kind, "get"), "icon": "eye", "labelKey": "hr:catalog.detail"}},
		}, nav("open", catalogDetailPage, ar.Bind("id", "event.id")))
		panel.Layout.Props.ColumnSpan = new(12)
		app.Pages = append(app.Pages, page(id, "/hr/"+kind+"s", "catalog."+kind, catalogName(kind, "list"), "catalog", commands, []ar.Node{counts, panel}))
		app.Providers = append(app.Providers, ar.Provider{ID: catalogDetailPage, Capability: ar.Ref(catalogName(kind, "get")), KeyField: "id", Pagination: "none", Input: []ar.Mapping{ar.Bind("id", "route.id")}})
		edit := region("edit-entry", catalogEditorKind, "$catalog", object{},
			action("update", catalogName(kind, "update"), true, "id", "revision", "code", "name"),
			action("setActive", catalogName(kind, "setActive"), true, "id", "revision", "active"), ar.EventBinding{Event: "reload", Action: "refresh", Target: "catalog"})
		summary := region("catalog-record", "detail-panel", "$catalog", object{
			"titleField": "name", "subtitleField": "code", "statusField": "status", "statusValuePrefix": "hr:catalog.states.",
			"sections": []object{{"titleKey": "hr:catalog.detail", "fields": []object{
				{"name": "kind", "labelKey": "hr:catalog.kind", "display": "enumBadge", "valueLabelPrefix": "hr:catalog.types."},
				{"name": "code", "labelKey": "hr:catalog.code"},
				{"name": "updatedAt", "labelKey": "hr:catalog.updated", "display": "date"},
			}}}})
		summary.Layout.Props.ColumnSpan = new(12)
		app.Pages = append(app.Pages, page(catalogDetailPage, "/hr/"+kind+"s/:id", "catalog.detail", catalogName(kind, "get"), "catalog", []ar.Node{catalogLink("job"), catalogLink("grade"), edit}, []ar.Node{summary}))
	}
}
