package attendance

import (
	"strconv"

	ar "horizon/foundation/kernel/applicationruntime"
)

// LegacyRuntimeApplication is retained for installations pinned to 1.0.0.
func LegacyRuntimeApplication() ar.ApplicationV2 {
	app := &ar.ApplicationV3{
		SchemaVersion: "3.0", RuntimeCompatibility: "3.0", ID: "attendance", Version: version,
		Source: "builtin:attendance", LabelKey: "attendance:heading", Permission: ar.AuthenticatedPermission, Route: "/attendance",
	}
	addPersonalPages(app)
	addIntakePages(app)
	addReviewPage(app, "monthly")
	addReviewPage(app, "hourly")
	addPeriodPage(app, false)
	addPolicyPages(app)
	return ar.ApplicationV2{Protocol: app, SchemaVersion: app.SchemaVersion, ID: app.ID, Version: app.Version, MetadataVersion: "1", Source: app.Source, RuntimeCompatibility: app.RuntimeCompatibility, LabelKey: app.LabelKey, Permission: app.Permission, Route: app.Route}
}

func runtimeBlock(id, kind, source string, props object, events ...ar.EventBinding) ar.Node {
	component := &ar.ComponentSpec{ID: id, Kind: kind, Version: "1.0", Props: props, Data: source, Events: events}
	return ar.Node{Type: "layout", Layout: &ar.LayoutSpec{
		ID: id + "-layout", Kind: "grid", Props: ar.LayoutProps{Columns: "minmax(0, 1fr)", ColumnSpan: new(12)},
		Children: []ar.Node{{Type: "component", Component: component}},
	}}
}

func runtimePage(app *ar.ApplicationV3, name, route, icon string, provider ar.Provider, actions []object, body ...ar.Node) *ar.LayoutSpec {
	id := "attendance." + name
	title, hint := "attendance:pages."+name, "attendance:help."+name
	permission := provider.Capability.Name
	if name == "self" || name == "requests" || name == "mine" {
		permission = ar.AuthenticatedPermission
	}
	provider.ID = id
	head := runtimeBlock("heading", "page-heading", "", object{"titleKey": title, "actions": actions})
	info := runtimeBlock("help", "text", "", object{"textKey": hint, "className": "muted-text"})
	root := &ar.LayoutSpec{
		ID: "root", Kind: "grid", Props: ar.LayoutProps{GridColumns: new(12), Gap: "16px", Width: "full", Align: "start"},
		Data: []ar.DataSpec{{ID: "rows", Provider: id}}, Children: append([]ar.Node{head, info}, body...),
	}
	app.Providers = append(app.Providers, provider)
	app.Pages = append(app.Pages, ar.PageV3{
		ID: id, Route: app.Route + route, Permission: permission, SchemaVersion: "3.0", LayoutVersion: ar.CurrentLayoutVersion,
		TitleKey: title, SubtitleKey: hint, Root: ar.Node{Type: "layout", Layout: root},
	})
	if icon != "" {
		app.Navigation = append(app.Navigation, ar.Navigation{PageID: id, LabelKey: title, Icon: icon})
	}
	return root
}

func runtimeProvider(name string, input ...ar.Mapping) ar.Provider {
	return ar.Provider{Capability: ar.Ref("attendance." + name), KeyField: "id", Pagination: "none", Input: input}
}

func dateProvider(name string, keyword bool) ar.Provider {
	p := runtimeProvider(name, ar.Bind("page", "query.page"), ar.Bind("pageSize", "query.pageSize"))
	p.Pagination, p.PageSize = "server", 20
	p.Filters = []ar.ListFilterField{
		{Key: "date", LabelKey: "attendance:fields.date", ValueType: "date", Conditions: []string{"eq", "gte", "lte"}, DefaultCondition: "eq", DefaultVisible: true},
	}
	if keyword {
		p.Filters = append(p.Filters, ar.ListFilterField{Key: "keyword", LabelKey: "attendance:fields.keyword", ValueType: "string", Conditions: []string{"contains"}, DefaultCondition: "contains", DefaultVisible: true})
	}
	return p
}

func tableProps(paged bool, names ...string) object {
	cols := make([]object, 0, len(names))
	for _, name := range names {
		col := object{"name": name, "labelKey": "attendance:fields." + name}
		switch name {
		case "displayName":
			col["display"], col["titleField"], col["subtitleField"] = "avatar", "displayName", "employeeNo"
		case "remind", "ready", "exempt", "disabled", "paidOvertime", "sharedLimit":
			col["display"] = "yesno"
		case "payType", "direction", "source", "issue", "kind", "stage", "state", "status", "confirmation", "fullAttendance", "mode", "weekend", "detail":
			col["display"], col["prefixKey"] = "enumBadge", "attendance:"+name+"."
		case "holidayDays":
			col["name"] = "holidayWork"
		case "period", "holiday", "attendance", "holidayWork":
			col["display"], col["prefixKey"] = "enumBadge", "attendance:period."
		case "punches", "route", "reason", "description", "devices", "workIntervals", "leave", "reply", "difference", "windows":
			col["className"] = "whitespace-normal break-words min-w-40"
		}
		cols = append(cols, col)
	}
	props := object{"rowsPath": "items", "keyField": "id", "columns": cols, "search": false}
	if paged {
		props["serverPage"], props["defaultPageSize"], props["totalPath"] = true, 20, "total"
	}
	return props
}

func runtimeField(name, component string, required bool) ar.FieldV2 {
	f := ar.FieldV2{Name: name, LabelKey: "attendance:fields." + name, Type: component, Component: component, ComponentVersion: "2.0", Required: required}
	if component == "textarea" {
		f.Type = "string"
	}
	return f
}

func choiceField(name, key string, values ...string) ar.FieldV2 {
	f := runtimeField(name, "enum", true)
	f.Enum, f.ValueLabelPrefix = values, "attendance:"+key+"."
	return f
}

func contextField(name string) ar.FieldV2 {
	f := runtimeField(name, "string", false)
	f.ReadOnly = true
	return f
}

// Bind identity, revision and evidence from the row, never from editable inputs.
func runtimeForm(name, label, mode string, fields []ar.FieldV2, bindings ...ar.Mapping) ar.FormV2 {
	cmd := ar.Command{ActionType: "capability", Capability: ar.Ref("attendance." + name), Fields: fields, Input: bindings}
	for _, f := range fields {
		if !f.ReadOnly {
			binding := ar.Bind(f.Name, "form."+f.Name)
			// Reset values for inapplicable fields if the user switches request type.
			if f.VisibleWhen.Kind != "" {
				empty := ar.Literal(`""`)
				if f.Type == "boolean" {
					empty = ar.Literal("false")
				}
				binding.Value = ar.Condition("if", f.VisibleWhen, binding.Value, empty)
			}
			cmd.Input = append(cmd.Input, binding)
		}
	}
	form := ar.FormV2{ID: cmd.Capability.Name + "." + mode, LabelKey: "attendance:actions." + label}
	if mode == "create" {
		form.Create = cmd
	} else {
		form.Edit = cmd
	}
	return form
}

func addDialog(props object, mode, label, permission string, form ar.FormV2) object {
	if props["forms"] == nil {
		props["forms"], props["dialogTitles"] = map[string]ar.FormV2{}, object{}
	}
	props["forms"].(map[string]ar.FormV2)[mode] = ar.Canonical(form)
	props["dialogTitles"].(object)[mode] = object{
		"titleKey": form.LabelKey, "descriptionKey": "attendance:dialogs." + label, "submitKey": form.LabelKey, "reloadOnConflict": true,
	}
	return object{"labelKey": form.LabelKey, "permission": permission, "mode": mode, "icon": "pencil"}
}

func createDialog(props object, name, label string, fields ...ar.FieldV2) object {
	form := runtimeForm(name, label, "create", fields)
	permission := form.Create.Capability.Name
	if name == "request.preview" {
		permission = ar.AuthenticatedPermission
	}
	addDialog(props, "create", label, permission, form)
	return object{"dialog": "create", "labelKey": form.LabelKey, "permission": permission, "icon": "plus"}
}

func editDialog(props object, name, label string, fields []ar.FieldV2, bindings ...ar.Mapping) object {
	form := runtimeForm(name, label, "edit", fields, bindings...)
	return addDialog(props, "edit", label, form.Edit.Capability.Name, form)
}

func invokeEvent(event, name string, keys ...string) ar.EventBinding {
	binding := ar.EventBinding{Event: event, Action: "invoke", Target: "attendance." + name + "@" + version, Payload: ar.Expression{Kind: "object"}}
	for _, key := range keys {
		binding.Payload.Fields = append(binding.Payload.Fields, ar.Bind(key, "event."+key))
	}
	return binding
}

func recordIs(field, value string) ar.Expression {
	return ar.Condition("eq", ar.Path("record."+field), ar.Literal(strconv.Quote(value)))
}
