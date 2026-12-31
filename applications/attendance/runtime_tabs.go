package attendance

import (
	"strconv"

	ar "horizon/foundation/kernel/applicationruntime"
)

func RuntimeApplication() ar.ApplicationV2 {
	return tabbedApplication("1.1.0", policyTab())
}

func tabbedApplication(release string, rules attendanceTab) ar.ApplicationV2 {
	app := &ar.ApplicationV3{
		SchemaVersion: "3.0", RuntimeCompatibility: "3.0", ID: "attendance", Version: release,
		Source: "builtin:attendance", LabelKey: "attendance:heading", Permission: ar.AuthenticatedPermission, Route: "/attendance",
	}
	addAttendancePage(app, "self", "", "users", ar.AuthenticatedPermission, dayTab(true), reportTab(true))
	addAttendancePage(app, "workbench", "/workbench", "dashboard", "attendance.workbench.open", dayTab(false), reportTab(false))
	addAttendancePage(app, "settings", "/settings", "settings", "attendance.settings.open", rules, syncTab())
	return ar.ApplicationV2{Protocol: app, SchemaVersion: app.SchemaVersion, ID: app.ID, Version: app.Version, MetadataVersion: "1", Source: app.Source, RuntimeCompatibility: app.RuntimeCompatibility, LabelKey: app.LabelKey, Permission: app.Permission, Route: app.Route}
}

type attendanceTab struct {
	id, permission string
	hintKey        string
	data           []ar.DataSpec
	providers      []ar.Provider
	body           []ar.Node
}

func hasGrant(permission string) ar.Expression {
	if permission == ar.AuthenticatedPermission {
		return ar.Literal("true")
	}
	return ar.Condition("in", ar.Literal(strconv.Quote(permission)), ar.Path("context.permissions"))
}

func matches(path, value string) ar.Expression {
	return ar.Condition("eq", ar.Path(path), ar.Literal(strconv.Quote(value)))
}

func (tab *attendanceTab) read(id string, provider ar.Provider, when ...ar.Expression) *ar.DataSpec {
	provider.ID = "attendance." + tab.id + "." + id
	tab.providers = append(tab.providers, provider)
	// An unavailable optional provider must not remove the other tab.
	spec := ar.DataSpec{ID: "_" + id, Provider: provider.ID, NonBlocking: true}
	if len(when) > 0 {
		spec.EnabledWhen = &when[0]
	}
	tab.data = append(tab.data, spec)
	return &tab.data[len(tab.data)-1]
}

func (tab *attendanceTab) local(id string) {
	tab.data = append(tab.data, ar.DataSpec{ID: "_" + id})
}

func gridContent(id string, children ...ar.Node) *ar.LayoutSpec {
	return &ar.LayoutSpec{ID: id, Kind: "grid", Props: ar.LayoutProps{GridColumns: new(12), Gap: "16px", Align: "start", Width: "full"}, Children: children}
}

func addAttendancePage(app *ar.ApplicationV3, name, path, icon, permission string, first, second attendanceTab) {
	id, title := "attendance."+name, "attendance:pages."+name
	head := runtimeBlock("heading", "page-heading", "", object{"titleKey": title})
	options := []object{}
	panels := gridContent("panels")
	var data []ar.DataSpec
	// Match layout-tabs' first permitted tab for a missing or denied deep link.
	chooseSecond := ar.Condition("and", hasGrant(second.permission), ar.Condition("or", matches("query.tab", second.id), ar.Condition("not", hasGrant(first.permission))))
	for i, tab := range []attendanceTab{first, second} {
		active := chooseSecond
		if i == 0 {
			active = ar.Condition("and", hasGrant(first.permission), ar.Condition("not", chooseSecond))
		}
		for _, d := range tab.data {
			if d.Provider != "" {
				enabled := active
				if d.EnabledWhen != nil {
					enabled = ar.Condition("and", active, *d.EnabledWhen)
				}
				d.EnabledWhen = &enabled
			}
			data = append(data, d)
		}
		app.Providers = append(app.Providers, tab.providers...)
		options = append(options, object{"id": tab.id, "labelKey": "attendance:tabs." + tab.id, "permission": tab.permission})
		panel := runtimeBlock("panel-"+tab.id, "layout-tab-panel", "", object{"tab": tab.id})
		permit := hasGrant(tab.permission)
		panel.Layout.Visible = &permit
		hint := tab.hintKey
		if hint == "" {
			hint = "attendance:helpTabs." + tab.id
		}
		info := runtimeBlock("hint-"+tab.id, "text", "", object{"textKey": hint, "className": "muted-text"})
		panel.Layout.Children[0].Component.Content = gridContent("content-"+tab.id, append([]ar.Node{info}, tab.body...)...)
		panels.Children = append(panels.Children, panel)
	}
	tabs := runtimeBlock("tabs", "layout-tabs", "", object{"tabs": options, "param": "tab", "labelKey": title, "resetParams": []string{"dialog", "id"}})
	tabs.Layout.Children[0].Component.Content = panels
	root := gridContent("attendance-root", head, tabs)
	root.Data = data
	app.Pages = append(app.Pages, ar.PageV3{ID: id, Route: app.Route + path, Permission: permission, SchemaVersion: "3.0", LayoutVersion: ar.CurrentLayoutVersion, TitleKey: title, Root: ar.Node{Type: "layout", Layout: root}})
	app.Navigation = append(app.Navigation, ar.Navigation{PageID: id, LabelKey: title, Icon: icon})
}

func visibleBlock(node ar.Node, condition ar.Expression) ar.Node {
	node.Layout.Visible = &condition
	return node
}

func rowEvent(name, label, grant, icon string) object {
	return object{"mode": "event", "event": name, "labelKey": "attendance:actions." + label, "permission": grant, "icon": icon}
}

func linkColumn(props object, name string) {
	for _, column := range props["columns"].([]object) {
		if column["name"] == name {
			column["display"] = "entity-link"
		}
	}
	props["openEvent"] = "open"
}

func showRow(id string) ar.EventBinding {
	return ar.EventBinding{Event: "open", Action: "setData", Target: "_" + id}
}

func presentationLabel(name string) string {
	switch name {
	case "target":
		return "saturdayTarget"
	case "saturdays":
		return "saturdayActual"
	case "windows":
		return "workWindows"
	case "reason":
		return "feedbackReason"
	case "label":
		return "calendarLabel"
	}
	return name
}

func resultTable(paged bool, names ...string) object {
	props := tableProps(paged, names...)
	for _, col := range props["columns"].([]object) {
		key := col["name"].(string)
		col["labelKey"] = "attendance:fields." + presentationLabel(key)
		if key == "issue" {
			col["prefixKey"] = "attendance:dayIssue."
		}
		if key == "difference" || key == "balances" {
			col["className"] = "whitespace-normal break-words min-w-40"
		}
	}
	return props
}

// The selected row stays in page-local state, never in a shareable URL.
func resultDialog(id, title string, body ...ar.Node) ar.Node {
	closeEvent := ar.EventBinding{Event: "close", Action: "setData", Target: "_" + id, Payload: ar.Literal("null")}
	dialog := runtimeBlock(id+"-dialog", "dialog", "", object{"titleKey": "attendance:sections." + title, "wide": true}, closeEvent)
	component := dialog.Layout.Children[0].Component
	component.Bindings = []ar.Mapping{{Target: "open", Value: ar.Condition("exists", ar.Path("data._"+id+".id"))}}
	component.Content = gridContent(id+"-content", body...)
	return dialog
}

func resultDetails(id, title string, fields ...string) ar.Node {
	var sections []object
	for _, key := range fields {
		f := object{"name": key, "labelKey": "attendance:fields." + presentationLabel(key), "emptyKey": "runtime:protocol.empty"}
		switch key {
		case "issue":
			f["display"], f["valueLabelPrefix"] = "enumBadge", "attendance:dayIssue."
		case "payType", "confirmation", "fullAttendance", "source", "mode", "weekend":
			f["display"], f["valueLabelPrefix"] = "enumBadge", "attendance:"+key+"."
		}
		sections = append(sections, f)
	}
	return runtimeBlock(id+"-values", "detail-panel", "$_"+id, object{"titleField": title, "sections": []object{{"fields": sections}}})
}

func tableTitle(props object, label string) {
	props["panelHeading"] = object{"titleKey": "attendance:" + label, "icon": "file-text"}
	props["totalKey"] = "attendance:rowCount"
}

func tableCreate(props object, name, label string, fields ...ar.FieldV2) {
	createDialog(props, name, label, fields...)
	props["createKey"], props["createPermission"] = "attendance:actions."+label, "attendance."+name
}
