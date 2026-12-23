package approval

import ar "horizon/foundation/kernel/applicationruntime"

const editorPage = "approval.templates"
const editorKind = "approval-template-editor"

const applyPage = "approval.apply"
const instancesPage = "approval.instances"
const applyKind = "approval-application-form"
const instancesKind = "approval-instance-list"

func RegisterUIContract() {
	register := func(kind, description string, events ...string) {
		ar.RegisterUIContracts(ar.UIContract{Name: kind, Version: "1.0", Category: "element", Description: description, PropsSchema: `{"type":"object","additionalProperties":false}`, Events: events, Slots: []string{}, Binding: "data", ReadOnly: "Disable mutations and AI suggestions.", Example: `{"type":"component","component":{"id":"` + kind + `","kind":"` + kind + `","version":"1.0","props":{}}}`})
	}
	register(editorKind, "Edit and publish approval templates.", "simulate", "get", "create", "update", "suggest", "refresh", "publish", "describe")
	register(applyKind, "Prepare and submit an approval request.", "evaluate", "save", "get", "preview", "submit", "suggest", "explain", "upload", "mine", "reload")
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

func RuntimeApplication() ar.ApplicationV2 {
	protocol := &ar.ApplicationV3{SchemaVersion: "3.0", ID: "approval", Version: "1.2.1", Source: "builtin:approval", RuntimeCompatibility: "3.0", LabelKey: "approval:heading", Permission: ar.AuthenticatedPermission, Route: "/approval"}
	page := func(id, route, label, subtitle, kind, data, provider, key string, events ...ar.EventBinding) {
		component := ar.Node{Type: "component", Component: &ar.ComponentSpec{ID: kind, Kind: kind, Version: "1.0", Data: "$" + data, Props: map[string]any{}, Events: events}}
		grid := ar.Node{Type: "layout", Layout: &ar.LayoutSpec{ID: kind + "-layout", Kind: "grid", Props: ar.LayoutProps{Columns: "minmax(0, 1fr)"}, Children: []ar.Node{component}}}
		source := "approval." + data
		protocol.Pages = append(protocol.Pages, ar.PageV3{LayoutVersion: ar.CurrentLayoutVersion, SchemaVersion: "3.0", ID: id, Route: route, TitleKey: "approval:" + label, SubtitleKey: "approval:" + subtitle, Permission: provider, Root: ar.Node{Type: "layout", Layout: &ar.LayoutSpec{ID: kind + "-root", Kind: "stack", Props: ar.LayoutProps{Gap: "16px", Width: "full"}, Data: []ar.DataSpec{{ID: data, Provider: source}}, Children: []ar.Node{grid}}}})
		protocol.Providers = append(protocol.Providers, ar.Provider{ID: source, Capability: ar.Ref(provider), KeyField: key, Pagination: "none"})
		protocol.Navigation = append(protocol.Navigation, ar.Navigation{PageID: id, LabelKey: "approval:" + label, Icon: "file-text"})
	}
	page(editorPage, "/approval", "editor", "description", editorKind, "templates", "approval.template.list", "id",
		approvalAction("simulate", "template.simulate", "design", "departmentId", "applicantId", "values"), approvalAction("get", "template.get", "templateCode"), approvalAction("create", "template.create", "design", "requestId"),
		approvalAction("update", "template.update", "design", "expectedRevision"), approvalAction("suggest", "template.suggest", "sourceText", "locale", "design", "branchId"),
		approvalAction("publish", "template.publish", "design", "requestId", "expectedRevision"), approvalAction("describe", "template.describe", "templateCode", "version", "locale"),
		ar.EventBinding{Event: "refresh", Action: "refresh", Target: "templates"})
	page(applyPage, "/approval/apply", "applyTitle", "applyDescription", applyKind, "available", "approval.template.available", "id",
		approvalAction("evaluate", "draft.evaluate", "templateCode", "version", "departmentId", "values"), approvalAction("upload", "attachment.upload", "name", "content", "templateCode", "version", "fieldKey", "requestId"), approvalAction("save", "draft.save", "templateCode", "version", "values", "draftId", "expectedRevision", "requestId"), approvalAction("get", "draft.get", "draftId"),
		approvalAction("preview", "instance.preview", "draftId", "expectedRevision", "departmentId", "requestId"), approvalAction("submit", "instance.submit", "draftId", "expectedRevision", "previewId", "requestId"),
		approvalAction("suggest", "draft.suggest", "sourceText", "locale", "templateCode", "version"), approvalAction("explain", "instance.explain", "draftId", "previewId", "locale"),
		ar.EventBinding{Event: "mine", Action: "navigate", Target: instancesPage}, ar.EventBinding{Event: "reload", Action: "refresh", Target: "available"})
	page(instancesPage, "/approval/instances", "instancesTitle", "instancesDescription", instancesKind, "instances", "approval.instance.list", "instanceId",
		approvalAction("get", "instance.get", "instanceId"), approvalAction("refresh", "instance.refresh", "instanceId", "requestId"),
		approvalAction("attachment", "attachment.get", "instanceId", "attachmentId"), approvalAction("summarize", "instance.summarize", "instanceId", "locale"),
		ar.EventBinding{Event: "reload", Action: "refresh", Target: "instances"})
	return ar.ApplicationV2{Protocol: protocol, SchemaVersion: protocol.SchemaVersion, ID: protocol.ID, Version: protocol.Version, MetadataVersion: "1", Source: protocol.Source, RuntimeCompatibility: protocol.RuntimeCompatibility, LabelKey: protocol.LabelKey, Permission: protocol.Permission, Route: protocol.Route}
}
