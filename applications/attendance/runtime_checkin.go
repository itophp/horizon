package attendance

import (
	"fmt"
	ar "horizon/foundation/kernel/applicationruntime"
)

const (
	ruleBase    = "attendance.checkinRule."
	rulePage    = "attendance.checkinRules"
	rulePath    = "/attendance/settings/checkin"
	editorKind  = "attendance-rule-draft"
	sectionKind = "attendance-rule-section"
)

func registerRuleUI() {
	ar.RegisterUIContracts(
		ar.UIContract{Name: editorKind, Version: "1.0", Category: "element",
			Description: "Share one local check-in rule draft between the configured sections and submit its revision.",
			PropsSchema: `{"type":"object","properties":{"mode":{"type":"string","enum":["create","edit","view","history"]}},"required":["mode"],"additionalProperties":false}`,
			Events:      []string{"save", "back"}, Slots: []string{"content"}, Binding: "data", ReadOnly: "Do not submit or load private directory data during preview.",
			Example: `{"type":"component","component":{"id":"rule-editor","kind":"attendance-rule-draft","version":"1.0","props":{"mode":"create"}}}`},
		ar.UIContract{Name: sectionKind, Version: "1.0", Category: "element",
			Description: "Edit one section of an attendance rule in the enclosing draft.",
			PropsSchema: `{"type":"object","properties":{"section":{"type":"string","enum":["time","method","overtime","correction","more"]}},"required":["section"],"additionalProperties":false}`,
			Events:      []string{}, Slots: []string{}, Binding: "data", ReadOnly: "Keep section controls read only.",
			Example: `{"type":"component","component":{"id":"rule-time","kind":"attendance-rule-section","version":"1.0","props":{"section":"time"}}}`})
}

func ruleNav(event, target string, fields ...ar.Mapping) ar.EventBinding {
	return ar.EventBinding{Event: event, Action: "navigate", Target: target, Payload: ar.Expression{Kind: "object", Fields: fields}}
}

func ruleLink(id, label, permission, target, icon string) ar.Node {
	return runtimeBlock(id, "button", "", object{"action": object{"id": id, "labelKey": "attendanceEditor:" + label, "icon": icon, "permission": permission, "variant": "outline"}}, ruleNav("action", target))
}

func RuleRuntimeApplication() ar.ApplicationV2 {
	app := tabbedApplication("1.2.1", checkinRulesTab())
	addRuleDetails(app.Protocol, "attendance.settings")
	return app
}

func checkinRulesTab() attendanceTab {
	t := attendanceTab{id: "rules", permission: ruleBase + "list", hintKey: "attendanceEditor:ruleHint"}
	t.local("calendarView")
	calendar := ar.Condition("eq", ar.Path("data._calendarView"), ar.Literal("true"))
	rules := ar.Condition("not", calendar)
	t.read("checkins", ar.Provider{
		Capability: ar.Ref(t.permission), KeyField: "id", Pagination: "server", PageSize: 20,
		Input: []ar.Mapping{ar.Bind("page", "query.rulePage"), ar.Bind("pageSize", "query.rulePageSize"), ar.Bind("keyword", "query.keyword")},
	}, rules)
	t.read("holidays", dateProvider("calendar.entries", false), calendar)

	table, events := ruleTable(false)
	tableTitle(table, "rules")
	table["serverSearch"], table["pageParam"], table["pageSizeParam"] = true, "rulePage", "rulePageSize"
	rows := runtimeBlock("rule-list", "table-panel", "$_checkins", table, events...)
	create := runtimeBlock("new-rule", "button", "", object{"action": object{
		"id": "new-rule", "labelKey": "attendanceEditor:create", "icon": "plus", "permission": ruleBase + "save",
	}}, ruleNav("action", rulePage+".create"))
	rows.Layout.Children[0].Component.Content = ruleToolbar(
		viewSwitch("calendar-link", "showCalendar", "attendance.calendar.entries", "calendarView", true),
		visibleBlock(create, hasGrant(ruleBase+"save")),
	)
	t.body = []ar.Node{
		visibleBlock(rows, rules),
		visibleBlock(viewSwitch("rules-link", "showRules", t.permission, "calendarView", false), calendar),
		visibleBlock(runtimeBlock("calendar", "table-panel", "$_holidays", workCalendarTable()), calendar),
	}
	return t
}

// Keep the published 1.2.0 graph intact for installations pinned to that release.
func splitRuleRuntimeApplication() ar.ApplicationV2 {
	app := tabbedApplication("1.2.0", policyTab())
	a := app.Protocol
	for _, p := range a.Pages {
		if p.ID == "attendance.settings" {
			root := p.Root.Layout
			link := visibleBlock(ruleLink("local-rules", "list", ruleBase+"list", rulePage, "arrow-right"), hasGrant(ruleBase+"list"))
			root.Children = append([]ar.Node{root.Children[0], link}, root.Children[1:]...)
		}
	}
	addRuleList(a, false, rulePage)
	addRuleDetails(a, rulePage)
	return app
}

func addRuleDetails(a *ar.ApplicationV3, listTarget string) {
	addRuleList(a, true, listTarget)
	for _, mode := range []string{"create", "edit", "view", "history"} {
		addRuleEditor(a, mode, listTarget)
	}
}

func appendRulePage(a *ar.ApplicationV3, id, path, title, permission string, root *ar.LayoutSpec) {
	a.Pages = append(a.Pages, ar.PageV3{ID: id, Route: rulePath + path, Permission: permission, SchemaVersion: "3.0", LayoutVersion: ar.CurrentLayoutVersion, TitleKey: "attendanceEditor:" + title, Root: ar.Node{Type: "layout", Layout: root}})
}

func ruleTable(history bool) (object, []ar.EventBinding) {
	keys := []string{"name", "grouptype", "scopeName", "timeSummary", "revision", "updatedAt"}
	if history {
		keys = []string{"revision", "updatedAt", "author"}
	}
	table := tableProps(true, keys...)
	for _, col := range table["columns"].([]object) {
		key := col["name"].(string)
		col["labelKey"] = "attendanceEditor:columns." + key
		if key == "grouptype" {
			col["display"] = "enumBadge"
			col["prefixKey"] = "attendanceEditor:types."
		}
		if key == "updatedAt" {
			col["display"] = "dateTime"
		}
	}
	var events []ar.EventBinding
	if history {
		table["keyField"] = "revision"
		table["rowActions"] = []object{ruleRowAction("history", "view", "get", "eye")}
		events = []ar.EventBinding{ruleNav("history", rulePage+".history", ar.Bind("id", "route.id"), ar.Bind("revision", "event.revision"))}
	} else {
		table["search"], table["searchParam"] = true, "keyword"
		linkColumn(table, "name")
		table["rowActions"] = []object{ruleRowAction("edit", "edit", "save", "pencil"), ruleRowAction("revisions", "revisions", "revisions", "history")}
		for _, ev := range []string{"open", "edit", "revisions"} {
			dest := ev
			if ev == "open" {
				dest = "view"
			}
			events = append(events, ruleNav(ev, rulePage+"."+dest, ar.Bind("id", "event.id")))
		}
	}
	return table, events
}

func ruleToolbar(commands ...ar.Node) *ar.LayoutSpec {
	for _, command := range commands {
		command.Layout.Props.ColumnSpan = nil
	}
	return &ar.LayoutSpec{ID: "rule-tools", Kind: "stack", Props: ar.LayoutProps{Direction: "row", Align: "center", Gap: "12px", Wrap: "wrap"}, Children: commands}
}

func addRuleList(a *ar.ApplicationV3, history bool, listTarget string) {
	id, capability, title, path := rulePage, ruleBase+"list", "list", ""
	inputs := []ar.Mapping{ar.Bind("page", "query.page"), ar.Bind("pageSize", "query.pageSize")}
	var tools *ar.LayoutSpec
	if history {
		id, capability, title, path = rulePage+".revisions", ruleBase+"revisions", "revisions", "/:id/revisions"
		inputs = append(inputs, ar.Bind("id", "route.id"))
		back := ruleLink("back", "list", ruleBase+"list", listTarget, "arrow-left")
		if listTarget == "attendance.settings" {
			back = runtimeBlock("back", "button", "", object{"action": object{
				"id": "back", "labelKey": "attendance:actions.showRules", "icon": "arrow-left", "permission": ruleBase + "list", "variant": "outline",
			}}, ruleNav("action", listTarget))
		}
		tools = ruleToolbar(back)
	} else {
		inputs = append(inputs, ar.Bind("keyword", "query.keyword"))
		tools = ruleToolbar(
			ruleLink("settings", "settings", "attendance.settings.open", "attendance.settings", "arrow-left"),
			visibleBlock(ruleLink("new-rule", "create", ruleBase+"save", rulePage+".create", "plus"), hasGrant(ruleBase+"save")),
		)
	}
	table, events := ruleTable(history)
	a.Providers = append(a.Providers, ar.Provider{ID: id, Capability: ar.Ref(capability), KeyField: table["keyField"].(string), Pagination: "server", PageSize: 20, Input: inputs})
	head := runtimeBlock("heading", "page-heading", "", object{"titleKey": "attendanceEditor:" + title})
	tools.Props.ColumnSpan = new(12)
	toolbar := ar.Node{Type: "layout", Layout: tools}
	rows := runtimeBlock("rule-list", "table-panel", "$rows", table, events...)
	root := gridContent("local-rules-root", head, toolbar, runtimeBlock("local-status", "text", "", object{"textKey": "attendanceEditor:status", "className": "muted-text"}), rows)
	root.Data = []ar.DataSpec{{ID: "rows", Provider: id}}
	appendRulePage(a, id, path, title, capability, root)
}

func ruleRowAction(event, label, grant, icon string) object {
	return object{"mode": "event", "event": event, "permission": ruleBase + grant, "icon": icon, "labelKey": "attendanceEditor:" + label}
}

func addRuleEditor(a *ar.ApplicationV3, mode, listTarget string) {
	id := rulePage + "." + mode
	path := map[string]string{"create": "/new", "edit": "/:id/edit", "view": "/:id/view", "history": "/:id/revisions/:revision"}[mode]
	source, permission := "", ruleBase+"get"
	events := []ar.EventBinding{ruleNav("back", listTarget)}
	var data []ar.DataSpec
	if mode != "create" {
		input := []ar.Mapping{ar.Bind("id", "route.id")}
		if mode == "history" {
			input = append(input, ar.Bind("revision", "route.revision"))
			events = []ar.EventBinding{ruleNav("back", rulePage+".revisions", ar.Bind("id", "route.id"))}
		}
		a.Providers = append(a.Providers, ar.Provider{ID: id, Capability: ar.Ref(ruleBase + "get"), KeyField: "id", Pagination: "none", Input: input})
		data = []ar.DataSpec{{ID: "record", Provider: id}}
		source = "$record"
	}
	if mode == "create" || mode == "edit" {
		permission = ruleBase + "save"
		fields := []ar.Mapping{ar.Bind("config", "event.config")}
		if mode == "edit" {
			fields = append(fields, ar.Bind("id", "event.id"), ar.Bind("expectedRevision", "event.expectedRevision"))
		}
		key := ar.Path("event.requestId")
		events = append(events, ar.EventBinding{Event: "save", Action: "invoke", Target: ruleBase + "save@" + version, Payload: ar.Expression{Kind: "object", Fields: fields}, IdempotencyKey: &key})
	}
	draft := runtimeBlock("rule-editor", editorKind, source, object{"mode": mode}, events...)
	sections := gridContent("rule-sections")
	for _, key := range []string{"time", "method", "overtime", "correction", "more"} {
		sections.Children = append(sections.Children, runtimeBlock(fmt.Sprintf("rule-%s", key), sectionKind, "", object{"section": key}))
	}
	draft.Layout.Children[0].Component.Content = sections
	root := gridContent("rule-form", draft)
	root.Data = data
	appendRulePage(a, id, path, mode, permission, root)
}
