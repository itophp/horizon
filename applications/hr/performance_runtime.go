package hr

import ar "horizon/foundation/kernel/applicationruntime"

const (
	performancePage         = "hr.performance"
	performanceTemplatePage = "hr.performanceTemplates"
	performanceEditorKind   = "hr-performance-editor"
)

func registerPerformanceContracts() {
	ar.RegisterUIContracts(ar.UIContract{
		Name: performanceEditorKind, Version: "1.0", Category: "element",
		Description: "Select a historical version, maintain a performance indicator, or weight and activate a performance template.",
		PropsSchema: `{"type":"object","additionalProperties":false}`,
		Events:      []string{"create", "update", "activate", "options", "indicatorOptions", "reload"}, Slots: []string{}, Binding: "data",
		ReadOnly: "Show version information without editing or activating a version.",
		Example:  `{"type":"component","component":{"id":"performance-editor","kind":"hr-performance-editor","version":"1.0","props":{}}}`,
	})
}

func addPerformancePages(app *ar.ApplicationV3) {
	indicators := goTo("to-indicators", "performance.indicators", performancePage, "hr.indicator.list")
	templates := goTo("to-templates", "performance.templates", performanceTemplatePage, "hr.performanceTemplate.list")
	for _, kind := range []string{indicatorKind, templateKind} {
		id, route, title, link := performancePage, "/hr/performance", "performance.indicators", templates
		lookup := action("options", referenceName, false, "source", "search", "ids")
		category := object{"name": "direction", "labelKey": "hr:performance.direction", "display": "enumBadge", "prefixKey": "hr:performance.directions."}
		if kind == templateKind {
			id, route, title, link = performanceTemplatePage, "/hr/performance-templates", "performance.templates", indicators
			lookup = action("indicatorOptions", "hr.indicator.options", false, "search", "ids")
			category = object{"name": "cycle", "labelKey": "hr:performance.cycle", "display": "enumBadge", "prefixKey": "hr:performance.cycles."}
		}
		prefix := "hr." + kind + "."
		detail := id + "Detail"
		filters := []ar.ListFilterField{{Key: "keyword", LabelKey: "hr:performance.search", ValueType: "string", Conditions: []string{"contains"}, DefaultCondition: "contains", DefaultVisible: true}}
		app.Providers = append(app.Providers,
			ar.Provider{ID: id, Capability: ar.Ref(prefix + "list"), KeyField: "id", Pagination: "server", PageSize: rosterPageSize, Filters: filters, Input: []ar.Mapping{ar.Bind("page", "query.page"), ar.Bind("pageSize", "query.pageSize")}},
			ar.Provider{ID: detail, Capability: ar.Ref(prefix + "get"), KeyField: "id", Pagination: "none", Input: []ar.Mapping{ar.Bind("id", "route.id"), ar.Bind("viewRevision", "query.performanceRevision")}},
		)
		reload := ar.EventBinding{Event: "reload", Action: "refresh", Target: "performance"}
		add := region("create-record", performanceEditorKind, "$performance", object{"listFilters": false}, lookup, action("create", prefix+"create", true, "definition"), reload)
		columns := []object{
			{"name": "name", "labelKey": "hr:performance.name"},
			category, {"name": "scope", "labelKey": "hr:performance.scope"},
			{"name": "revision", "labelKey": "hr:performance.revision"},
		}
		if kind == templateKind {
			columns = append(columns, object{"name": "status", "labelKey": "hr:performance.status", "display": "enumBadge", "prefixKey": "hr:performance.states."})
		}
		columns = append(columns, object{"name": "updatedAt", "labelKey": "hr:catalog.updated", "display": "date"})
		panel := region("records", "table-panel", "$performance", object{
			"keyField": "id", "rowsPath": "items", "columns": columns, "search": false,
			"serverPage": true, "defaultPageSize": rosterPageSize, "totalPath": "total",
			"rowActions": []object{{"mode": "event", "event": "open", "permission": prefix + "get", "icon": "eye", "labelKey": "hr:performance.detail"}},
		}, nav("open", detail, ar.Bind("id", "event.id")))
		panel.Layout.Props.ColumnSpan = new(12)
		app.Pages = append(app.Pages, page(id, route, title, prefix+"list", "performance", []ar.Node{rosterLink("dashboard"), link, add}, []ar.Node{panel}))

		events := []ar.EventBinding{lookup, action("update", prefix+"update", true, "id", "revision", "definition"), reload}
		fields := []object{
			{"name": "revision", "labelKey": "hr:performance.revision"},
			{"name": "author", "labelKey": "hr:capacity.author"},
			{"name": "updatedAt", "labelKey": "hr:catalog.updated", "display": "date"},
			{"name": "scope", "labelKey": "hr:performance.scope"},
		}
		if kind == indicatorKind {
			fields = append(fields, object{"name": "direction", "labelKey": "hr:performance.direction", "display": "enumBadge", "valueLabelPrefix": "hr:performance.directions."})
			for _, key := range []string{"owner", "source", "window", "unit", "target", "weight", "lowerLimit", "upperLimit", "scoring", "evidence"} {
				fields = append(fields, object{"name": key, "labelKey": "hr:performance." + key})
			}
		} else {
			fields = append(fields, object{"name": "cycle", "labelKey": "hr:performance.cycle", "display": "enumBadge", "valueLabelPrefix": "hr:performance.cycles."},
				object{"name": "totalWeight", "labelKey": "hr:performance.totalWeight"})
			events = append(events, action("activate", prefix+"activate", true, "id", "revision"))
		}
		editor := region("edit-record", performanceEditorKind, "$performance", object{}, events...)
		summary := region("definition", "detail-panel", "$performance", object{
			"titleField": "name", "statusField": "status", "statusValuePrefix": "hr:performance.states.",
			"sections": []object{{"titleKey": "hr:performance.detail", "fields": fields}},
		})
		summary.Layout.Props.ColumnSpan = new(12)
		body := []ar.Node{summary}
		if kind == templateKind {
			items := region("weights", "table-panel", "$performance", object{
				"totalKey": "hr:performance.rowTotal", "panelHeading": object{"titleKey": "hr:performance.weights", "icon": "file-text"},
				"keyField": "versionId", "rowsPath": "indicators", "search": false, "columns": []object{
					{"name": "name", "labelKey": "hr:performance.indicator"},
					{"name": "revision", "labelKey": "hr:performance.revision"},
					{"name": "weight", "labelKey": "hr:performance.weight"},
				},
			})
			items.Layout.Props.ColumnSpan = new(12)
			body = append(body, items)
		}
		app.Pages = append(app.Pages, page(detail, route+"/:id", title, prefix+"get", "performance", []ar.Node{indicators, templates, editor}, body))
	}
}
