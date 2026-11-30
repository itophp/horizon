package app

import ar "horizon/foundation/kernel/applicationruntime"

const (
	outboundCursor       = "_outboundCursor"
	outboundData         = "_outboundConnections"
	outboundSelection    = "_outboundSelection"
	outboundProvider     = "outboundConnections"
	outboundGrantees     = "outboundGrantees"
	outboundPrefix       = "mcp:outbound."
	connectionCapability = "mcp.connection."
)

func outboundProviders() []ar.Provider {
	return []ar.Provider{
		{ID: outboundProvider, Capability: ar.Ref(connectionCapability + "list"), KeyField: "id", Pagination: "none"},
		{ID: outboundGrantees, Capability: ar.Ref(connectionCapability + "accountOptions"), ResultPath: "items", KeyField: "id", LabelField: "name", Pagination: "none",
			Input: []ar.Mapping{mapping("keyword", fieldPath("event.keyword"))}},
	}
}

func outboundPanel(active ar.Expression, integratedToolbar bool) ar.Node {
	allowed := permits(connectionCapability + "list")
	enabled := operation("and", active, allowed)
	table := componentNode("outbound-connection-table", "table-panel", "$"+outboundData, viewProps{
		"columns": []viewProps{
			platformColumn("name", outboundPrefix+"name", ""),
			platformColumn("scope", outboundPrefix+"scope", ""), platformColumn("version", outboundPrefix+"version", "mono"),
			platformColumn("session", outboundPrefix+"session", ""), platformColumn("publishedRevision", outboundPrefix+"publishedRevision", ""),
			platformColumn("enabled", outboundPrefix+"enabled", ""),
		}, "search": false,
	})
	toolbarEvent := "click"
	if integratedToolbar {
		toolbarEvent = "action"
	}
	buttonProps := func(id, label, icon, variant string) viewProps {
		if integratedToolbar {
			return viewProps{"action": viewProps{"id": id, "labelKey": label, "icon": icon, "variant": variant}}
		}
		props := viewProps{"labelKey": label}
		if variant == "outline" {
			props["variant"] = variant
		}
		return props
	}
	createAction := outboundOpen(toolbarEvent, "create", false)
	createAllowed := permits(connectionCapability + "create")
	add := componentNode("create-outbound-connection", "button", "", buttonProps("create", outboundPrefix+"create", "plus", "default"), createAction)
	componentOf(add).Visible = &createAllowed
	paging := componentNode("outbound-next-page", "button", "", buttonProps("next", outboundPrefix+"next", "chevron-right", "outline"), ar.EventBinding{
		Event: toolbarEvent, Action: "setData", Target: outboundCursor,
		Payload: fieldPath("data." + outboundData + ".nextAfterId"),
	})
	pagingVisible := operation("not", same("data."+outboundData+".nextAfterId", 0))
	componentOf(paging).Visible = &pagingVisible
	refresh := componentNode("outbound-refresh", "button", "", buttonProps("refresh", "mcp:refresh", "refresh", "outline"),
		ar.EventBinding{Event: toolbarEvent, Action: "setData", Target: outboundCursor, Payload: constant(0)},
		ar.EventBinding{Event: toolbarEvent, Action: "refresh", Target: outboundData})
	toolbar := layoutNode("outbound-toolbar", ar.LayoutProps{Columns: "repeat(3, max-content)", Gap: "8px"}, add, refresh, paging)
	nodes := []ar.Node{toolbar, table}
	if integratedToolbar {
		componentOf(table).Content = toolbar.Layout
		nodes = []ar.Node{table}
	}
	rowActions := []viewProps{}
	for _, action := range []string{"create", "instantiate", "update", "probe", "publish", "rollback", "disable", "setCredential", "grant", "revoke"} {
		permission := connectionCapability + action
		if action == "instantiate" {
			permission = connectionCapability + "create"
		}
		if action != "create" {
			canEdit := same("record.editable", true)
			switch action {
			case "instantiate":
				canEdit = operation("and", same("record.scope", "template"), same("record.enabled", true))
			case "grant", "revoke":
				canEdit = operation("and", canEdit, permits(connectionCapability+"accountOptions"), operation("in", fieldPath("record.scope"), constant([]string{"organization", "global"})))
			case "publish":
				canEdit = operation("and", canEdit, operation("not", same("record.digest", "")))
			}
			rowActions = append(rowActions, viewProps{"id": action, "labelKey": outboundPrefix + action, "permission": permission, "visible": canEdit})
			componentOf(table).Events = append(componentOf(table).Events, outboundOpen("action", action, true))
		}
		if action == "grant" || action == "revoke" {
			nodes = append(nodes, outboundGranteeDialog(action))
		} else {
			nodes = append(nodes, outboundDialog(action))
		}
	}
	componentOf(table).Props["eventActions"] = rowActions
	root := layoutNode("outbound-mcp-management", ar.LayoutProps{}, nodes...)
	if !integratedToolbar {
		root = panel("outbound-mcp-management", "webmcp-section", nodes...)
	}
	root.Layout.Visible = &allowed
	root.Layout.Data = []ar.DataSpec{{ID: outboundSelection}, {ID: outboundCursor, Initial: 0},
		{ID: outboundData, Provider: outboundProvider, EnabledWhen: &enabled, NonBlocking: true, Input: []ar.Mapping{mapping("afterId", fieldPath("data."+outboundCursor))}}}
	return root
}

func outboundOpen(event, action string, row bool) ar.EventBinding {
	binding := ar.EventBinding{Event: event, Action: "setData", Target: outboundSelection, Payload: objectValue(mapping("action", constant(action)))}
	if row {
		when := same("event.action", action)
		binding.When = &when
		binding.Payload = objectValue(mapping("action", constant(action)), mapping("item", fieldPath("event.item")))
	}
	return binding
}

func outboundDialog(action string) ar.Node {
	item := "data." + outboundSelection + ".item."
	close := func(event string) ar.EventBinding {
		return ar.EventBinding{Event: event, Action: "setData", Target: outboundSelection, Payload: constant(nil)}
	}
	field := func(name, kind string, required bool) viewProps {
		return viewProps{"name": name, "type": kind, "labelKey": outboundPrefix + name, "required": required}
	}
	selectField := func(name, defaultValue string, values ...string) viewProps {
		f := field(name, "select", true)
		options := make([]viewProps, 0, len(values))
		for _, value := range values {
			options = append(options, viewProps{"value": value, "labelKey": outboundPrefix + value})
		}
		f["options"], f["defaultValue"] = options, defaultValue
		return f
	}

	fields := []viewProps{}
	payload := []ar.Mapping{}
	if action != "create" && action != "instantiate" {
		payload = append(payload, mapping("id", fieldPath(item+"id")), mapping("generation", fieldPath(item+"generation")))
	}
	switch action {
	case "create", "update":
		if action == "create" {
			fields = append(fields, field("name", "text", true), selectField("scope", "personal", "personal", "organization", "template"))
		}
		settings := []viewProps{field("endpoint", "text", true), selectField("transport", "streamable_http", "streamable_http", "sse"), selectField("protocol", "auto", "auto", "modern", "legacy")}
		fields = append(fields, settings...)
	case "instantiate":
		fields = append(fields, field("name", "text", true))
		payload = append(payload, mapping("scope", constant("global")), mapping("templateId", fieldPath(item+"id")))
	case "setCredential":
		fields = append(fields, field("secret", "password", false))
		value := operation("coalesce", fieldPath("event.values.secret"), constant(""))
		payload = append(payload, mapping("secret", value))
	case "rollback":
		fields = append(fields, field("revision", "integer", true))
	case "publish":
		toolName := field("name", "text", true)
		toolName["lockStable"] = true
		schema := field("schema", "text", false)
		schema["lockStable"] = true
		allowed := field("approved", "boolean", false)
		tools := field("tools", "records", true)
		tools["rowTitlePath"], tools["rowSubtitlePath"], tools["rowStablePath"] = "name", "description", "name"
		tools["allowAdd"], tools["rowFields"] = false, []viewProps{toolName, schema, allowed}
		fields = append(fields, tools)
		payload = append(payload, mapping("digest", fieldPath(item+"digest")))
	}
	for _, f := range fields {
		name := f["name"].(string)
		if name != "secret" {
			payload = append(payload, mapping(name, fieldPath("event.values."+name)))
		}
	}
	key := fieldPath("event.operationKey")
	capability := action
	if action == "instantiate" {
		capability = "create"
	}
	submit := ar.EventBinding{Event: "submit", Action: "invoke", Target: connectionCapability + capability + "@1.0.0", Payload: objectValue(payload...), IdempotencyKey: &key}
	props := viewProps{"fields": fields, "submitKey": outboundPrefix + action, "cancelKey": "mcp:cancel", "errorPrefix": "mcp:outbound.error"}
	form := componentNode("outbound-"+action+"-form", "action-form", "", props, submit,
		ar.EventBinding{Event: "success", Action: "refresh", Target: outboundData}, close("success"), close("cancel"))
	if action != "create" {
		componentOf(form).Bindings = []ar.Mapping{
			mapping("initialValues", fieldPath("data."+outboundSelection+".item")),
			mapping("instanceKey", operation("concat", fieldPath(item+"id"), constant(":"), fieldPath(item+"generation"))),
		}
	}
	dialog := componentNode("outbound-"+action+"-dialog", "dialog", "", viewProps{"titleKey": outboundPrefix + action, "descriptionKey": outboundPrefix + action + "Help", "wide": action == "publish"}, close("close"))
	componentOf(dialog).Content = layoutNode("outbound-"+action+"-content", ar.LayoutProps{}, form).Layout
	componentOf(dialog).Bindings = []ar.Mapping{mapping("open", same("data."+outboundSelection+".action", action))}
	allowed := permits(connectionCapability + capability)
	componentOf(dialog).Visible = &allowed
	return dialog
}

func outboundGranteeDialog(action string) ar.Node {
	item := "data." + outboundSelection + ".item."
	invoke := ar.EventBinding{
		Event: "submit", Action: "invoke", Target: connectionCapability + action + "@1.0.0",
		Payload: objectValue(mapping("id", fieldPath(item+"id")), mapping("generation", fieldPath(item+"generation")), mapping("accountId", fieldPath("event.id"))),
	}
	close := ar.EventBinding{Event: "close", Action: "setData", Target: outboundSelection, Payload: constant(nil)}
	picker := componentNode("outbound-"+action+"-picker", "search-picker-panel", "", viewProps{
		"provider": outboundGrantees, "searchInput": []ar.Mapping{mapping("keyword", fieldPath("event.keyword"))},
		"resultTitleField": "name", "resultSubtitleField": "email", "descriptionKey": outboundPrefix + action + "Help",
		"searchLabelKey": outboundPrefix + "accountSearch", "searchButtonKey": outboundPrefix + "search", "emptyKey": outboundPrefix + "accountEmpty",
		"addPermission": connectionCapability + action, "addLabelKey": outboundPrefix + "chooseAccount", "addEvent": "submit",
		"table": viewProps{"hideEmptyState": true},
	}, invoke)
	dialog := componentNode("outbound-"+action+"-dialog", "dialog", "", viewProps{
		"titleKey": outboundPrefix + action, "descriptionKey": outboundPrefix + action + "Help",
	}, close)
	componentOf(dialog).Content = layoutNode("outbound-"+action+"-content", ar.LayoutProps{}, picker).Layout
	componentOf(dialog).Bindings = []ar.Mapping{mapping("open", same("data."+outboundSelection+".action", action))}
	return dialog
}
