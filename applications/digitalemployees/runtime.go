package digitalemployees

import ar "horizon/foundation/kernel/applicationruntime"

const (
	runtimePath   = "/digital-employees"
	runtimeKey    = "digitalEmployees:"
	runtimeAction = prefix
)

// trialApplication preserves the original deployment for tenants pinned to 1.0.0.
func trialApplication() ar.ApplicationV2 {
	profile := ar.Provider{ID: "profile", Capability: ar.Ref(runtimeAction + "employee.get"), KeyField: "id",
		Input: []ar.Mapping{ar.Bind("id", "route.id")}, Tags: []string{"employees"}}
	employees := listProvider("employee", "employees")
	duties := listProvider("duty", "duties", ar.Bind("employeeId", "route.id"))
	items := listProvider("item", "items")
	records := listProvider("record", "records")
	tasks := listProvider("task", "tasks", ar.Bind("state", "query.state"))
	receipts := listProvider("receipt", "receipts")
	targets := ar.Provider{ID: "targets", Capability: ar.Ref(runtimeAction + "task.targets"), KeyField: "id",
		Pagination: "server", PageSize: 20, Tags: []string{"duties", "tasks"},
		Input: []ar.Mapping{ar.Bind("taskId", "route.id"), ar.Bind("keyword", "query.keyword"), ar.Bind("page", "query.page"), ar.Bind("pageSize", "query.pageSize")}}
	protocol := &ar.ApplicationV3{
		SchemaVersion: "3.0", RuntimeCompatibility: "3.0", ID: "digitalemployees", Version: "1.0.0",
		Source: "com.horizon.digitalemployees", LabelKey: runtimeKey + "title", Permission: employees.Capability.Name, Route: runtimePath,
		Providers: []ar.Provider{employees, profile, duties, items, records, tasks, targets, receipts},
		Pages: []ar.PageV3{
			listPage("employee", runtimePath, employees, employeeTable()),
			dutyPage(profile, duties),
			listPage("item", runtimePath+"/items", items, findingTable("item")),
			listPage("task", runtimePath+"/tasks", tasks, taskTable()),
			listPage("targets", runtimePath+"/tasks/:id/forward/:revision", targets, targetTable()),
			listPage("receipt", runtimePath+"/receipts", receipts, receiptTable()),
			listPage("record", runtimePath+"/records", records, findingTable("record")),
		},
		Navigation: []ar.Navigation{
			{PageID: "employee.list", LabelKey: runtimeKey + "employee.title", Icon: "users"},
			{PageID: "item.list", LabelKey: runtimeKey + "item.title", Icon: "list"},
			{PageID: "task.list", LabelKey: runtimeKey + "task.title", Icon: "users"},
			{PageID: "receipt.list", LabelKey: runtimeKey + "receipt.title", Icon: "file"},
			{PageID: "record.list", LabelKey: runtimeKey + "record.title", Icon: "file"},
		},
	}
	return applicationVersion(protocol)
}

func applicationVersion(protocol *ar.ApplicationV3) ar.ApplicationV2 {
	return ar.ApplicationV2{Protocol: protocol, SchemaVersion: protocol.SchemaVersion, ID: protocol.ID, Version: protocol.Version,
		PluginVersion: protocol.Version, MetadataVersion: "1", Source: protocol.Source, RuntimeCompatibility: protocol.RuntimeCompatibility,
		LabelKey: protocol.LabelKey, Permission: protocol.Permission, Route: protocol.Route}
}

func listProvider(kind, tag string, scope ...ar.Mapping) ar.Provider {
	return ar.Provider{
		ID: kind, Capability: ar.Ref(runtimeAction + kind + ".list"), KeyField: "id", Pagination: "server", PageSize: 20,
		Tags: []string{tag}, Input: append(scope, ar.Bind("page", "query.page"), ar.Bind("pageSize", "query.pageSize")),
	}
}

func region(component ar.ComponentSpec) ar.Node {
	return ar.Node{Type: "layout", Layout: &ar.LayoutSpec{
		ID: component.ID + "-region", Kind: "stack", Props: ar.LayoutProps{ColumnSpan: new(12), Direction: "column"},
		Children: []ar.Node{{Type: "component", Component: &component}},
	}}
}

func listPage(kind, route string, provider ar.Provider, table ar.ComponentSpec) ar.PageV3 {
	title, description := runtimeKey+kind+".title", runtimeKey+kind+".description"
	heading := ar.ComponentSpec{ID: kind + "-heading", Kind: "page-heading", Version: "1.0",
		Props: map[string]any{"titleKey": title, "subtitleKey": description}}
	table.ID, table.Kind, table.Version, table.Data = kind+"-table", "table-panel", "1.0", "$"+provider.ID
	table.Props["rowsPath"] = "items"
	table.Props["keyField"] = "id"
	table.Props["totalPath"] = "total"
	table.Props["totalKey"] = runtimeKey + "total"
	table.Props["serverPage"] = true
	table.Props["search"] = table.Props["serverSearch"] == true
	return ar.PageV3{
		SchemaVersion: "3.0", LayoutVersion: ar.CurrentLayoutVersion, ID: kind + ".list", Route: route,
		TitleKey: title, SubtitleKey: description, Permission: provider.Capability.Name,
		Root: ar.Node{Type: "layout", Layout: &ar.LayoutSpec{
			ID: kind + "-root", Kind: "grid", Props: ar.LayoutProps{GridColumns: new(12), Gap: "16px", Width: "full"},
			Data:     []ar.DataSpec{{ID: provider.ID, Provider: provider.ID}},
			Children: []ar.Node{region(heading), region(table)},
		}},
	}
}

func column(name, display string) map[string]any {
	c := map[string]any{"name": name, "labelKey": runtimeKey + "field." + name}
	if display != "" {
		c["display"] = display
	}
	if display == "enumBadge" {
		c["valueLabelPrefix"] = runtimeKey + name + "Labels."
	}
	return c
}

func employeeTable() ar.ComponentSpec {
	form := employeeForm()
	return ar.ComponentSpec{
		Props: map[string]any{
			"columns": []map[string]any{
				{"name": "name", "labelKey": runtimeKey + "field.name", "display": "avatar", "titleField": "name", "subtitleField": "role"},
				{"name": "id", "labelKey": runtimeKey + "field.employeeId", "display": "mono"},
				column("owner", ""), column("scope", ""), column("revision", ""), column("createdAt", "date"),
			},
			"createKey": runtimeKey + "employee.create", "createIcon": "plus", "createPermission": runtimeAction + "employee.create",
			"forms": map[string]any{"create": form, "edit": form},
			"dialogTitles": map[string]any{
				"create": map[string]any{"titleKey": runtimeKey + "employee.create", "descriptionKey": runtimeKey + "employee.hint", "submitKey": runtimeKey + "employee.create"},
				"edit":   map[string]any{"titleKey": runtimeKey + "employee.edit", "descriptionKey": runtimeKey + "employee.hint"},
			},
			"rowActions": []map[string]any{
				{"labelKey": runtimeKey + "duty.title", "icon": "list", "permission": runtimeAction + "duty.list", "requirePermissions": []string{runtimeAction + "employee.get"}, "mode": "event", "event": "duties"},
				{"labelKey": runtimeKey + "employee.edit", "icon": "pencil", "permission": runtimeAction + "employee.update", "mode": "edit"},
			},
		},
		Events: []ar.EventBinding{{Event: "duties", Action: "navigate", Target: "duty.list", Payload: ar.Expression{Kind: "object", Fields: []ar.Mapping{ar.Bind("id", "event.id")}}}},
	}
}

func dutyPage(profile, duties ar.Provider) ar.PageV3 {
	page := listPage("duty", runtimePath+"/:id/duties", duties, dutyTable())
	summary := ar.ComponentSpec{
		ID: "employee-summary", Kind: "detail-panel", Version: "1.0", Data: "$" + profile.ID,
		Props: map[string]any{
			"titleField": "name", "subtitleField": "role",
			"sections": []map[string]any{{"titleKey": runtimeKey + "employee.title", "fields": []map[string]any{
				{"name": "id", "labelKey": runtimeKey + "field.employeeId", "display": "mono"},
				column("owner", ""), column("scope", ""),
			}}},
			"actions": []map[string]any{
				{"labelKey": runtimeKey + "duty.publish", "icon": "plus", "mode": "dialog", "dialog": "create", "variant": "default", "permission": runtimeAction + "duty.publish"},
				{"labelKey": runtimeKey + "employee.back", "icon": "users", "event": "back", "permission": runtimeAction + "employee.list"},
			},
			"forms": map[string]any{"create": dutyForm()},
			"dialogTitles": map[string]any{
				"create": map[string]any{"titleKey": runtimeKey + "duty.publish", "descriptionKey": runtimeKey + "duty.hint", "submitKey": runtimeKey + "duty.publish"},
			},
		},
		Events: []ar.EventBinding{{Event: "back", Action: "navigate", Target: "employee.list"}},
	}
	root := page.Root.Layout
	root.Data = append(root.Data, ar.DataSpec{ID: profile.ID, Provider: profile.ID})
	root.Children = []ar.Node{root.Children[0], region(summary), root.Children[1]}
	return page
}

func dutyTable() ar.ComponentSpec {
	enabled := ar.Condition("eq", ar.Path("record.enabled"), ar.Literal("true"))
	automatic := ar.Path("record.autoEnabled")
	canApprove := ar.Condition("and", enabled, ar.Condition("eq", ar.Path("record.source"), ar.Literal(`"mail"`)), ar.Condition("not", automatic))
	switchEvent := func(action string) ar.EventBinding {
		return ar.EventBinding{Event: action, Action: "invoke", Target: runtimeAction + "duty." + action + "@1.0.0",
			Payload: ar.Expression{Kind: "object", Fields: []ar.Mapping{ar.Bind("id", "event.id")}}}
	}
	return ar.ComponentSpec{
		Props: map[string]any{
			"columns": []map[string]any{
				{"name": "id", "labelKey": runtimeKey + "field.dutyId", "display": "mono"},
				column("source", "enumBadge"), column("version", ""), column("enabled", "yesno"), column("autoEnabled", "yesno"),
				column("goal", ""), column("criteria", ""),
				column("agentLinked", "yesno"), column("createdAt", "date"),
			},
			"forms": map[string]any{"edit": signalForm(), "access": approvalForm()},
			"dialogTitles": map[string]any{
				"edit":   map[string]any{"titleKey": runtimeKey + "signal.title", "descriptionKey": runtimeKey + "signal.hint", "submitKey": runtimeKey + "signal.submit"},
				"access": map[string]any{"titleKey": runtimeKey + "automation.approve", "descriptionKey": runtimeKey + "automation.hint", "submitKey": runtimeKey + "automation.confirm"},
			},
			"rowActions": []map[string]any{
				{"labelKey": runtimeKey + "duty.enable", "icon": "play", "permission": runtimeAction + "duty.enable", "mode": "event", "event": "enable", "when": ar.Condition("not", enabled)},
				{"labelKey": runtimeKey + "signal.title", "icon": "file", "permission": runtimeAction + "signal.receive", "mode": "edit", "when": enabled},
				{"labelKey": runtimeKey + "automation.approve", "icon": "shield", "permission": runtimeAction + "automation.approve", "mode": "access", "when": canApprove},
				{"labelKey": runtimeKey + "automation.revoke", "icon": "reject", "permission": runtimeAction + "automation.revoke", "mode": "event", "event": "revoke", "when": automatic},
				{"labelKey": runtimeKey + "duty.pause", "icon": "reject", "permission": runtimeAction + "duty.pause", "mode": "event", "event": "pause", "when": enabled},
			},
		},
		Events: []ar.EventBinding{switchEvent("enable"), switchEvent("pause"),
			{Event: "revoke", Action: "invoke", Target: runtimeAction + "automation.revoke@1.0.0",
				Payload: ar.Expression{Kind: "object", Fields: []ar.Mapping{ar.Bind("id", "event.id"), ar.Bind("approvalId", "event.approvalId")}}}},
	}
}

func findingTable(kind string) ar.ComponentSpec {
	itemKey := "itemId"
	if kind == "item" {
		itemKey = "id"
	}
	columns := []map[string]any{
		{"name": itemKey, "labelKey": runtimeKey + "field.itemId", "display": "mono"},
		column("objectRef", "mono"), column("action", "enumBadge"), column("gap", ""), column("reason", "enumBadge"),
		column("employeeName", ""), column("dutyId", "mono"), column("source", "enumBadge"), column("version", ""), column("sample", "mono"), column("observedAt", "date"),
	}
	if kind == "item" {
		columns = append(columns, column("reviewAt", "date"), column("reviewed", "yesno"))
	} else {
		columns = append(columns, column("eventKey", "mono"), column("createdAt", "date"))
	}
	return ar.ComponentSpec{Props: map[string]any{"columns": columns}}
}
