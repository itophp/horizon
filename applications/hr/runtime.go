package hr

import (
	"strconv"

	ar "horizon/foundation/kernel/applicationruntime"
	c "horizon/foundation/kernel/capability/contracts"
)

const (
	dossierPage = "hr.dossier"
	accessPage  = "hr.access"
	accessKind  = "hr-provisioning-actions"
	homePage    = "hr.workspace"
	editorKind  = "hr-dossier-editor"
	launchKind  = "hr-onboarding-actions"
)

func registerContracts() {
	for _, spec := range []struct {
		name, description string
		events            []string
	}{
		{launchKind, "Create a pre-employment case or prepare a tenant-specific template draft.", []string{"create", "template", "options", "open", "reload"}},
		{editorKind, "Review private resume evidence, edit personnel information and handle the current arrival.", []string{"options", "save", "upload", "download", "inspect", "prepare", "extract", "review", "preview", "submit", "reschedule", "cancel", "confirm", "provision", "reload"}},
		{accessKind, "Check and recover access for a confirmed employee without opening the personnel dossier.", []string{"provision", "reload"}},
	} {
		ar.RegisterUIContracts(ar.UIContract{Name: spec.name, Version: "1.0", Category: "element", Description: spec.description,
			PropsSchema: `{"type":"object","additionalProperties":false}`, Events: spec.events, Slots: []string{}, Binding: "data", ReadOnly: "Disable mutations, document access and suggestions.",
			Example: `{"type":"component","component":{"id":"` + spec.name + `","kind":"` + spec.name + `","version":"1.0","props":{}}}`})
	}
}
func region(id, kind, source string, props object, events ...ar.EventBinding) ar.Node {
	v := &ar.ComponentSpec{ID: id, Kind: kind, Version: "1.0", Props: props, Data: source, Events: events}
	return ar.Node{Type: "layout", Layout: &ar.LayoutSpec{ID: id + "-layout", Kind: "grid", Props: ar.LayoutProps{Columns: "minmax(0, 1fr)"}, Children: []ar.Node{{Type: "component", Component: v}}}}
}
func nav(event, target string, fields ...ar.Mapping) ar.EventBinding {
	return ar.EventBinding{Event: event, Action: "navigate", Target: target, Payload: ar.Expression{Kind: "object", Fields: fields}}
}
func action(event, target string, write bool, keys ...string) ar.EventBinding {
	binding := ar.EventBinding{Event: event, Action: "invoke", Target: target + "@" + version, Payload: ar.Expression{Kind: "object"}}
	for _, key := range keys {
		binding.Payload.Fields = append(binding.Payload.Fields, ar.Bind(key, "event."+key))
	}
	if write {
		k := ar.Path("event.requestId")
		binding.IdempotencyKey = &k
	}
	return binding
}
func goTo(id, label, target, permission string) ar.Node {
	return region(id, "button", "", object{"action": object{"id": id, "labelKey": "hr:" + label, "permission": permission, "variant": "outline", "icon": "arrow-right"}}, nav("action", target))
}
func page(id, route, label, permission, source string, commands, body []ar.Node) ar.PageV3 {
	heading := region("title", "page-heading", "", object{"titleKey": "hr:" + label})
	header := ar.Node{Type: "layout", Layout: &ar.LayoutSpec{ID: "header", Kind: "stack", Props: ar.LayoutProps{Direction: "row", Align: "center", JustifyContent: "space-between", Wrap: "wrap", Gap: "12px", ColumnSpan: new(12)},
		Children: []ar.Node{heading, {Type: "layout", Layout: &ar.LayoutSpec{ID: "actions", Kind: "stack", Props: ar.LayoutProps{Direction: "row", Wrap: "wrap", Gap: "8px"}, Children: commands}}}}}
	root := &ar.LayoutSpec{ID: "root", Kind: "grid", Props: ar.LayoutProps{GridColumns: new(12), Gap: "16px", Width: "full", Align: "start"}, Children: append([]ar.Node{header}, body...), Data: []ar.DataSpec{{ID: source, Provider: id}}}
	return ar.PageV3{ID: id, Route: route, Permission: permission, SchemaVersion: "3.0", LayoutVersion: ar.CurrentLayoutVersion, TitleKey: "hr:" + label, SubtitleKey: "hr:description", Root: ar.Node{Type: "layout", Layout: root}}
}

var statuses = []string{"draft", "preview", "unknown", "approval", "unverified", "ready", "failed", "returned", "cancelled", "confirmed"}

func listFilters() (*c.Schema, []ar.ListFilterField) {
	opts := []ar.ListFilterOption{}
	for _, s := range statuses {
		opts = append(opts, ar.ListFilterOption{Value: s, LabelKey: "hr:status." + s})
	}
	fields := []ar.ListFilterField{
		{Key: "keyword", LabelKey: "hr:search", ValueType: "string", Conditions: []string{"contains"}, DefaultCondition: "contains", DefaultVisible: true},
		{Key: "status", LabelKey: "hr:progress", ValueType: "enum", Conditions: []string{"eq"}, DefaultCondition: "eq", Options: opts, DefaultVisible: true},
		{Key: "arrivalDate", LabelKey: "hr:arrivalDate", ValueType: "date", Conditions: []string{"eq", "gte", "lte"}, DefaultCondition: "eq", DefaultVisible: true},
	}
	values := map[string]*c.Schema{"keyword": c.Str(1, 160), "status": c.Enum(statuses...), "arrivalDate": dateSchema()}
	rules := map[string]c.ListFilterRule{}
	for _, f := range fields {
		rules[f.Key] = c.ListFilterRule{Value: values[f.Key], Conditions: f.Conditions}
	}
	return c.ListFilters(rules), fields
}
func table(view string) ar.Node {
	cols := []object{{"name": "name", "labelKey": "hr:fields.name", "display": "fallback", "emptyKey": "hr:unnamed"}, {"name": "department", "labelKey": "hr:fields.departmentId"}, {"name": "job", "labelKey": "hr:fields.job"}}
	if view == "employees" || view == "exceptions" {
		cols = append(cols, object{"name": "employeeNo", "labelKey": "hr:fields.employeeNo", "display": "mono"}, object{"name": "actualDate", "labelKey": "hr:actualDate"})
	} else {
		cols = append(cols, object{"name": "arrivalDate", "labelKey": "hr:arrivalDate"}, object{"name": "status", "labelKey": "hr:progress", "display": "enumBadge", "prefixKey": "hr:status."})
	}
	cols = append(cols, object{"name": "provision", "labelKey": "hr:access", "display": "enumBadge", "prefixKey": "hr:provision."})
	if view == "exceptions" {
		cols = append(cols, object{"name": "issue", "labelKey": "hr:reason", "display": "enumBadge", "prefixKey": "hr:issue."})
	}
	cols = append(cols, object{"name": "owner", "labelKey": "hr:owner"})
	actions := []object{{"mode": "event", "event": "open", "icon": "eye", "permission": getName, "labelKey": "hr:open"}}
	events := []ar.EventBinding{nav("open", dossierPage, ar.Bind("id", "event.caseNo"))}
	if view == "employees" || view == "exceptions" {
		actions = append(actions, object{"mode": "event", "event": "access", "icon": "users", "permission": provisionGetName, "labelKey": "hr:accountSetup"})
		events = append(events, nav("access", accessPage, ar.Bind("id", "event.caseNo")))
	}
	panel := region("cases-table", "table-panel", "$cases", object{"keyField": "caseNo", "rowsPath": "items", "columns": cols, "search": false, "rowActions": actions}, events...)
	panel.Layout.Props.ColumnSpan = new(12)
	return panel
}
func metric(view string) ar.Node {
	tile := region("metric-"+view, "metric-value", "", object{"titleKey": "hr:views." + view})
	tile.Layout.Children[0].Component.Bindings = []ar.Mapping{ar.Bind("value", "data.cases."+view)}
	link := goTo("show-"+view, "viewList", "hr."+view, listName)
	return ar.Node{Type: "layout", Layout: &ar.LayoutSpec{ID: "tile-" + view, Kind: "stack", Props: ar.LayoutProps{Direction: "column", Gap: "8px", Padding: "12px", ColumnSpan: new(2), Responsive: map[string]ar.LayoutProps{"sm": {ColumnSpan: new(6)}, "md": {ColumnSpan: new(4)}, "lg": {ColumnSpan: new(2)}}}, Children: []ar.Node{tile, link}}}
}
func dossier() ar.Node {
	edit := region(editorKind, editorKind, "$dossier", object{},
		action("options", referenceName, false, "source", "search", "ids"),
		action("save", saveName, true, "id", "revision", "profile"),
		action("upload", uploadName, true, "id", "revision", "category", "name", "content"),
		action("download", downloadName, false, "id", "fileId"),
		action("inspect", inspectName, true, "id", "revision", "fileId", "verification"),
		action("prepare", prepareName, false, "id", "revision", "fileId"),
		action("extract", extractName, false, "id", "revision", "fileId", "lines"),
		action("review", reviewName, false, "id", "revision", "locale"),
		action("preview", previewName, true, "id", "revision", "applicantDepartmentId"),
		action("submit", submitName, true, "id", "revision", "previewId"),
		action("reschedule", rescheduleName, true, "id", "revision", "arrivalDate", "reason"),
		action("cancel", cancelName, true, "id", "revision", "reason"),
		action("confirm", confirmName, true, "id", "revision", "actualDate"),
		action("provision", provisionName, true, "id", "revision", "verifiedOwnership"),
		ar.EventBinding{Event: "reload", Action: "refresh", Target: "dossier"},
	)
	edit.Layout.Props.ColumnSpan = new(12)
	return edit
}
func RuntimeApplication() ar.ApplicationV2 {
	app := &ar.ApplicationV3{SchemaVersion: "3.0", ID: "hr", Version: version, Source: "builtin:hr", RuntimeCompatibility: "3.0", LabelKey: "hr:heading", Permission: listName, Route: "/hr",
		Navigation: []ar.Navigation{{PageID: homePage, LabelKey: "hr:heading", Icon: "users"}}}
	_, filters := listFilters()
	for _, view := range []string{"all", "today", "overdue", "draft", "approval", "ready", "exceptions", "employees", "returned", "cancelled"} {
		id, route := "hr."+view, "/hr/"+view
		body := []ar.Node{}
		commands := []ar.Node{}
		if view == "all" {
			id, route = homePage, "/hr"
			for _, kind := range []string{"today", "overdue", "draft", "approval", "ready", "exceptions"} {
				body = append(body, metric(kind))
			}
			commands = append(commands, goTo("roster", "views.employees", "hr.employees", listName), goTo("returns", "views.returned", "hr.returned", listName), goTo("closed", "views.cancelled", "hr.cancelled", listName))
		} else {
			commands = append(commands, goTo("back", "views.all", homePage, listName))
		}
		commands = append(commands, region(launchKind, launchKind, "", object{}, action("create", createName, true, "profile"), action("template", templateName, true, "hrManagerId"), action("options", referenceName, false, "source", "search", "ids"), nav("open", dossierPage, ar.Bind("id", "event.id")), ar.EventBinding{Event: "reload", Action: "refresh", Target: "cases"}))
		app.Providers = append(app.Providers, ar.Provider{ID: id, Capability: ar.Ref(listName), KeyField: "caseNo", Pagination: "none", Input: []ar.Mapping{ar.Const("view", strconv.Quote(view))}, Filters: filters})
		app.Pages = append(app.Pages, page(id, route, "views."+view, listName, "cases", commands, append(body, table(view))))
	}
	app.Providers = append(app.Providers, ar.Provider{ID: dossierPage, Capability: ar.Ref(getName), KeyField: "id", Pagination: "none", Input: []ar.Mapping{ar.Bind("id", "route.id")}})
	app.Pages = append(app.Pages, page(dossierPage, "/hr/onboarding/:id", "dossier", getName, "dossier", []ar.Node{goTo("back", "views.all", homePage, listName)}, []ar.Node{dossier()}))
	access := region(accessKind, accessKind, "$employee", object{}, action("provision", provisionName, true, "id", "revision", "verifiedOwnership"), ar.EventBinding{Event: "reload", Action: "refresh", Target: "employee"})
	access.Layout.Props.ColumnSpan = new(12)
	app.Providers = append(app.Providers, ar.Provider{ID: accessPage, Capability: ar.Ref(provisionGetName), KeyField: "id", Pagination: "none", Input: []ar.Mapping{ar.Bind("id", "route.id")}})
	app.Pages = append(app.Pages, page(accessPage, "/hr/access/:id", "accountSetup", provisionGetName, "employee", []ar.Node{goTo("back", "views.exceptions", "hr.exceptions", listName), goTo("employees", "views.employees", "hr.employees", listName)}, []ar.Node{access}))
	return ar.ApplicationV2{Protocol: app, SchemaVersion: app.SchemaVersion, ID: app.ID, Version: app.Version, MetadataVersion: "1", Source: app.Source, RuntimeCompatibility: app.RuntimeCompatibility, LabelKey: app.LabelKey, Permission: app.Permission, Route: app.Route}
}
