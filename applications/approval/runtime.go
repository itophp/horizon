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
	applyKind     = "approval-application-form"
	instancesKind = "approval-instance-list"
	detailKind    = "approval-instance-detail"
)

func RegisterUIContract() {
	register := func(kind, description string, events ...string) {
		ar.RegisterUIContracts(ar.UIContract{Name: kind, Version: "1.0", Category: "element", Description: description, PropsSchema: `{"type":"object","additionalProperties":false}`, Events: events, Slots: []string{}, Binding: "data", ReadOnly: "Disable mutations and AI suggestions.", Example: `{"type":"component","component":{"id":"` + kind + `","kind":"` + kind + `","version":"1.0","props":{}}}`})
	}
	register(editorKind, "Edit and publish approval templates.", "simulate", "get", "create", "update", "suggest", "refresh", "publish", "describe")
	register(applyKind, "Prepare and submit an approval request.", "evaluate", "save", "get", "preview", "submit", "suggest", "explain", "upload", "mine", "another", "reload")
	register(detailKind, "Show the approval route, comments and attachments for one request.", "get", "refresh", "attachment", "summarize", "reload")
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
		Data:     []ar.DataSpec{{ID: source, Provider: "approval." + source}},
		Children: []ar.Node{header, body},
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
	templates := table("templates", "id", "open", "pencil", "approval.template.get", []string{"title", "templateCode"}, []props{
		{"name": "title", "labelKey": "approval:title", "display": "fallback", "emptyKey": "approval:untitled"},
		{"name": "templateCode", "labelKey": "approval:code", "display": "mono"},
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

	available := table("available", "id", "fillRequest", "pencil", "approval.template.available", []string{"title", "templateCode"}, []props{
		{"name": "title", "labelKey": "approval:template", "display": "entity-link"},
		{"name": "templateCode", "labelKey": "approval:code", "display": "mono"},
		{"name": "version", "labelKey": "approval:publishedVersion"},
		{"name": "departments", "labelKey": "approval:department", "display": "badges", "itemTextField": "label"},
	}, navigate(applyPage, ar.Bind("versionId", "event.id")))
	available.Layout.Children[0].Component.Props["openEvent"] = "open"
	suggest := command("suggest-request", "suggestApplication", "pencil", "outline", "approval.draft.suggest", navigate(applyPage, ar.Const("versionId", `"suggest"`)))
	assistant := ar.Condition("in", ar.Literal(`"assistant:use"`), permissions)
	suggest.Layout.Visible = &assistant

	accepted := ar.Condition("eq", ar.Path("record.submissionStatus"), ar.Literal(`"accepted"`))
	instances := table("instances", "instanceId", "detail", "eye", "approval.instance.get", []string{"title", "externalNo"}, []props{
		{"name": "title", "labelKey": "approval:template", "display": "fallback", "emptyKey": "approval:untitled"},
		{"name": "businessStatus", "labelKey": "approval:requestStatus", "fields": []props{
			{"when": accepted, "path": "businessStatus", "labelPrefix": "approval:business."},
			{"when": ar.Condition("not", accepted), "path": "submissionStatus", "labelPrefix": "approval:submission."},
		}},
		{"name": "externalNo", "labelKey": "approval:externalNo", "display": "mono"},
		{"name": "submittedAt", "labelKey": "approval:submittedAt", "display": "date"},
		{"name": "syncStatus", "labelKey": "approval:syncTitle", "display": "enumBadge", "prefixKey": "approval:sync."},
	}, navigate(instancesPage, ar.Bind("instanceId", "event.instanceId")))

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
		approvalAction("evaluate", "draft.evaluate", "templateCode", "version", "departmentId", "values"),
		approvalAction("upload", "attachment.upload", "name", "content", "templateCode", "version", "fieldKey", "requestId"),
		approvalAction("save", "draft.save", "templateCode", "version", "values", "draftId", "expectedRevision", "requestId"),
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
	mine := command("mine", "instancesTitle", "file", "outline", "approval.instance.list", navigate(requestListPage))
	start := command("start", "applyTitle", "plus", "default", "approval.template.available", navigate(availablePage))
	reload := func(source, label, grant string) ar.Node {
		return command("reload", label, "refresh", "outline", grant, ar.EventBinding{Action: "refresh", Target: source})
	}

	protocol := &ar.ApplicationV3{
		SchemaVersion: "3.0", ID: "approval", Version: "1.3.0",
		Source: "builtin:approval", RuntimeCompatibility: "3.0", LabelKey: "approval:heading", Permission: ar.AuthenticatedPermission, Route: "/approval",
		Pages: []ar.PageV3{
			page(templateListPage, "/approval", "editor", "description", "templates", "approval.template.list", templates, create),
			page(editorPage, "/approval/editor/:templateId", "editTemplate", "description", "templates", "approval.template.list", editor),
			page(availablePage, "/approval/apply", "applyTitle", "applyDescription", "available", "approval.template.available", available, reload("available", "reloadTemplates", "approval.template.available"), mine, suggest),
			page(applyPage, "/approval/apply/:versionId", "fillRequest", "applyDescription", "available", "approval.template.available", form, mine),
			page(requestListPage, "/approval/instances", "instancesTitle", "instancesDescription", "instances", "approval.instance.list", instances, reload("instances", "reloadList", "approval.instance.list"), start),
			page(instancesPage, "/approval/instances/:instanceId", "requestDetail", "instancesDescription", "instance", "approval.instance.get", detail),
		},
		Providers: []ar.Provider{
			{ID: "approval.templates", Capability: ar.Ref("approval.template.list"), KeyField: "id", Pagination: "none"},
			{ID: "approval.available", Capability: ar.Ref("approval.template.available"), KeyField: "id", Pagination: "none"},
			{ID: "approval.instances", Capability: ar.Ref("approval.instance.list"), KeyField: "instanceId", Pagination: "none"},
			{ID: "approval.instance", Capability: ar.Ref("approval.instance.get"), KeyField: "instanceId", Pagination: "none", Input: []ar.Mapping{ar.Bind("instanceId", "route.instanceId")}},
		},
		Navigation: []ar.Navigation{
			{PageID: templateListPage, LabelKey: "approval:editor", Icon: "file-text"},
			{PageID: availablePage, LabelKey: "approval:applyTitle", Icon: "file-text"},
			{PageID: requestListPage, LabelKey: "approval:instancesTitle", Icon: "file-text"},
		}}
	return ar.ApplicationV2{Protocol: protocol, SchemaVersion: protocol.SchemaVersion, ID: protocol.ID, Version: protocol.Version, MetadataVersion: "1", Source: protocol.Source, RuntimeCompatibility: protocol.RuntimeCompatibility, LabelKey: protocol.LabelKey, Permission: protocol.Permission, Route: protocol.Route}
}
