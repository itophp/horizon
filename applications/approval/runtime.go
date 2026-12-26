package approval

import ar "horizon/foundation/kernel/applicationruntime"

const (
	templateListPage = "approval.template-list"
	availablePage    = "approval.available"
	requestListPage  = "approval.request-list"

	// Inline AI verifies these page IDs and records the original component IDs.
	editorPage    = "approval.templates"
	applyPage     = "approval.apply"
	instancesPage = "approval.instances"
	editorKind    = "approval-template-editor"
	cardsKind     = "approval-template-cards"
	applyKind     = "approval-application-form"
	instancesKind = "approval-instance-list"
	detailKind    = "approval-instance-detail"
)

func RegisterUIContract() {
	register := func(kind, description string, events ...string) {
		ar.RegisterUIContracts(ar.UIContract{Name: kind, Version: "1.0", Category: "element", Description: description, PropsSchema: `{"type":"object","additionalProperties":false}`, Events: append([]string{}, events...), Slots: []string{}, Binding: "data", ReadOnly: "Disable mutations and AI suggestions.", Example: `{"type":"component","component":{"id":"` + kind + `","kind":"` + kind + `","version":"1.0","props":{}}}`})
	}
	register(editorKind, "Edit and publish approval templates.", "simulate", "get", "create", "update", "suggest", "refresh", "publish", "describe")
	register(cardsKind, "Choose a published approval template by group.", "open")
	register(applyKind, "Prepare and submit an approval request.", "evaluate", "save", "get", "preview", "submit", "suggest", "explain", "upload", "mine", "another", "reload")
	register(detailKind, "Show the approval route, comments and attachments for one request.", "get", "refresh", "attachment", "summarize", "reload")
	register(navigationKind, "Navigate between authorized approval pages.")
	register(managementKind, "Open approval template management.", "open")
	registerRequestContracts()
	// Published versions before 1.3 still reference the original list.
	register(instancesKind, "View my approval requests and their status.", "get", "refresh", "attachment", "summarize", "reload")
}

func approvalAction(event, target string, fields ...string) ar.EventBinding {
	payload := ar.Expression{Kind: "object"}
	action := ar.EventBinding{Event: event, Action: "invoke", Target: "approval." + target + "@1.0.0"}
	for _, key := range fields {
		payload.Fields = append(payload.Fields, ar.Bind(key, "event."+key))
		if key == "requestId" || event == "update" {
			id := ar.Path("event.requestId")
			action.IdempotencyKey = &id
		}
	}
	action.Payload = payload
	return action
}

type props = map[string]any

func region(id, kind, data string, properties props, events ...ar.EventBinding) ar.Node {
	spec := &ar.ComponentSpec{ID: id, Kind: kind, Version: "1.0", Data: data, Props: properties, Events: events}
	return ar.Node{Type: "layout", Layout: &ar.LayoutSpec{ID: id + "-layout", Kind: "grid", Props: ar.LayoutProps{Columns: "minmax(0, 1fr)"}, Children: []ar.Node{{Type: "component", Component: spec}}}}
}

func page(id, route, label, subtitle, source, grant string, body ar.Node, actions ...ar.Node) ar.PageV3 {
	title := "approval:" + label
	heading := region("heading", "page-heading", "", props{"titleKey": title})
	header := ar.Node{Type: "layout", Layout: &ar.LayoutSpec{
		ID: "header", Kind: "stack",
		Props:    ar.LayoutProps{Direction: "row", Wrap: "wrap", Align: "center", JustifyContent: "space-between", Gap: "12px", ColumnSpan: new(12)},
		Children: []ar.Node{heading},
	}}
	if len(actions) > 0 {
		header.Layout.Children = append(header.Layout.Children, ar.Node{Type: "layout", Layout: &ar.LayoutSpec{ID: "commands", Kind: "stack", Props: ar.LayoutProps{Direction: "row", Wrap: "wrap", Gap: "8px"}, Children: actions}})
	}
	body.Layout.Props.ColumnSpan = new(12)
	root := &ar.LayoutSpec{
		ID: id + "-root", Kind: "grid",
		Props:    ar.LayoutProps{GridColumns: new(12), Gap: "16px", Width: "full"},
		Children: []ar.Node{header, body},
	}
	if source != "" {
		root.Data = []ar.DataSpec{{ID: source, Provider: "approval." + source}}
	}
	return ar.PageV3{LayoutVersion: ar.CurrentLayoutVersion, SchemaVersion: "3.0", ID: id, Route: route, TitleKey: title, SubtitleKey: "approval:" + subtitle, Permission: grant, Root: ar.Node{Type: "layout", Layout: root}}
}

func command(id, label, icon, variant, permission string, event ar.EventBinding) ar.Node {
	event.Event = "action"
	return region(id, "button", "", props{"action": props{"id": id, "labelKey": "approval:" + label, "icon": icon, "variant": variant, "permission": permission}}, event)
}

func navigate(target string, fields ...ar.Mapping) ar.EventBinding {
	return ar.EventBinding{Event: "open", Action: "navigate", Target: target, Payload: ar.Expression{Kind: "object", Fields: fields}}
}

func table(source, key, label, icon, permission string, search []string, columns []props, open ar.EventBinding) ar.Node {
	return region(source+"-table", "table-panel", "$"+source, props{
		"rowsPath": "items", "keyField": key, "searchFields": search, "columns": columns,
		"rowActions": []props{{"mode": "event", "event": "open", "labelKey": "approval:" + label, "icon": icon, "permission": permission}},
	}, open)
}

func RuntimeApplication() ar.ApplicationV2 {
	templates := table("templates", "id", "openTemplate", "file-text", "approval.template.get", []string{"title", "templateCode", "groupName"}, []props{
		{"name": "title", "labelKey": "approval:title", "display": "fallback", "emptyKey": "approval:untitled"},
		{"name": "groupName", "labelKey": "approval:groupName", "display": "fallback", "emptyKey": "approval:ungrouped"},
		{"name": "templateCode", "labelKey": "approval:code", "display": "mono"},
		{"name": "publicationStatus", "labelKey": "approval:publicationStatus", "display": "enumBadge", "prefixKey": "approval:templateStatus."},
		{"name": "publishedVersion", "labelKey": "approval:publishedVersion"},
		{"name": "revision", "labelKey": "approval:revision"},
	}, navigate(editorPage, ar.Bind("templateId", "event.id")))
	create := command("create-template", "create", "plus", "default", "", navigate(editorPage, ar.Const("templateId", `"new"`)))
	// A publisher can publish a new design without first saving a draft.
	permissions := ar.Path("context.permissions")
	canStart := ar.Condition("or",
		ar.Condition("in", ar.Literal(`"approval.template.create"`), permissions),
		ar.Condition("in", ar.Literal(`"approval.template.publish"`), permissions),
	)
	create.Layout.Visible = &canStart

	available := region("available-cards", cardsKind, "$available", props{}, navigate(applyPage, ar.Bind("versionId", "event.id")))
	suggest := command("suggest-request", "suggestApplication", "pencil", "outline", ar.AuthenticatedPermission, navigate(applyPage, ar.Const("versionId", `"suggest"`)))
	assistant := ar.Condition("in", ar.Literal(`"assistant:use"`), permissions)
	suggest.Layout.Visible = &assistant

	editor := region(editorKind, editorKind, "$templates", props{},
		approvalAction("simulate", "template.simulate", "design", "departmentId", "applicantId", "values"),
		approvalAction("get", "template.get", "templateCode"),
		approvalAction("create", "template.create", "design", "requestId"),
		approvalAction("update", "template.update", "design", "expectedRevision"),
		approvalAction("suggest", "template.suggest", "sourceText", "locale", "design", "branchId"),
		approvalAction("publish", "template.publish", "design", "requestId", "expectedRevision"),
		approvalAction("describe", "template.describe", "templateCode", "version", "locale"),
		ar.EventBinding{Event: "refresh", Action: "refresh", Target: "templates"})
	form := region(applyKind, applyKind, "$available", props{},
		approvalAction("evaluate", "draft.evaluate", "templateCode", "version", "departmentId", "values", "approverChoices", "additionalCcAccountIds", "nodeId", "searchCc", "search", "ids"),
		approvalAction("upload", "attachment.upload", "name", "content", "templateCode", "version", "fieldKey", "requestId"),
		approvalAction("save", "draft.save", "templateCode", "version", "values", "departmentId", "approverChoices", "additionalCcAccountIds", "draftId", "expectedRevision", "requestId"),
		approvalAction("get", "draft.get", "draftId"),
		approvalAction("preview", "instance.preview", "draftId", "expectedRevision", "departmentId", "requestId"),
		approvalAction("submit", "instance.submit", "draftId", "expectedRevision", "previewId", "requestId"),
		approvalAction("suggest", "draft.suggest", "sourceText", "locale", "templateCode", "version"),
		approvalAction("explain", "instance.explain", "draftId", "previewId", "locale"),
		ar.EventBinding{Event: "another", Action: "navigate", Target: availablePage}, ar.EventBinding{Event: "reload", Action: "refresh", Target: "available"})
	detail := region(instancesKind, detailKind, "$instance", props{},
		approvalAction("get", "instance.get", "instanceId"),
		approvalAction("refresh", "instance.refresh", "instanceId", "requestId"),
		approvalAction("attachment", "attachment.get", "instanceId", "attachmentId"),
		approvalAction("summarize", "instance.summarize", "instanceId", "locale"),
		ar.EventBinding{Event: "reload", Action: "refresh", Target: "instance"})
	mine := command("mine", "instancesTitle", "file", "outline", ar.AuthenticatedPermission, navigate(requestListPage))
	reload := command("reload", "reloadTemplates", "refresh", "outline", ar.AuthenticatedPermission, refreshSource("available"))
	management := region("management", managementKind, "", props{}, navigate(templateListPage))
	submitted := requestFeed("submitted", "instances", instancesPage)

	protocol := &ar.ApplicationV3{
		SchemaVersion: "3.0", ID: "approval", Version: "1.7.3",
		Source: "builtin:approval", RuntimeCompatibility: "3.0", LabelKey: "approval:heading", Permission: ar.AuthenticatedPermission, Route: "/approval",
		Pages: []ar.PageV3{
			page(homePage, "/approval", "heading", "description", "", ar.AuthenticatedPermission, workspaceNavigation()),
			workspace(page(managementPage, "/approval/management", "workspace.management", "description", "", "approval.template.list", management)),
			workspace(page(templateListPage, "/approval/templates", "editor", "description", "templates", "approval.template.list", templates, create)),
			page(editorPage, "/approval/editor/:templateId", "editTemplate", "description", "templates", "approval.template.list", editor),
			workspace(page(availablePage, "/approval/apply", "applyTitle", "applyDescription", "available", ar.AuthenticatedPermission, available, reload, suggest)),
			page(applyPage, "/approval/apply/:versionId", "fillRequest", "applyDescription", "available", ar.AuthenticatedPermission, form, mine),
			workspace(page(requestListPage, "/approval/instances", "instancesTitle", "instancesDescription", "instances", ar.AuthenticatedPermission, submitted)),
			page(instancesPage, "/approval/instances/:instanceId", "requestDetail", "instancesDescription", "instance", ar.AuthenticatedPermission, detail),
		},
		Providers: []ar.Provider{
			{ID: "approval.templates", Capability: ar.Ref("approval.template.list"), KeyField: "id", Pagination: "none"},
			{ID: "approval.available", Capability: ar.Ref("approval.template.available"), KeyField: "id", Pagination: "none"},
			{ID: "approval.instances", Capability: ar.Ref("approval.instance.list"), KeyField: "instanceId", Pagination: "none"},
			{ID: "approval.instance", Capability: ar.Ref("approval.instance.get"), KeyField: "instanceId", Pagination: "none", Input: []ar.Mapping{ar.Bind("instanceId", "route.instanceId")}},
		},
		Navigation: []ar.Navigation{{PageID: homePage, LabelKey: "approval:heading", Icon: "file-text"}},
	}
	for _, box := range []string{"pending", "processed", "cc"} {
		addInboxPages(protocol, box)
	}
	return ar.ApplicationV2{Protocol: protocol, SchemaVersion: protocol.SchemaVersion, ID: protocol.ID, Version: protocol.Version, MetadataVersion: "1", Source: protocol.Source, RuntimeCompatibility: protocol.RuntimeCompatibility, LabelKey: protocol.LabelKey, Permission: protocol.Permission, Route: protocol.Route}
}
