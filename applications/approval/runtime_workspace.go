package approval

import (
	"strconv"

	ar "horizon/foundation/kernel/applicationruntime"
)

const (
	homePage        = "approval.home"
	managementPage  = "approval.management"
	navigationKind  = "approval-workspace-navigation"
	managementKind  = "approval-management"
	feedKind        = "approval-request-feed"
	inboxDetailKind = "approval-inbox-detail"
)

func registerRequestContracts() {
	register := func(kind, description, boxes string, events ...string) {
		ar.RegisterUIContracts(ar.UIContract{
			Name: kind, Version: "1.0", Category: "element", Description: description,
			PropsSchema: `{"type":"object","properties":{"box":{"type":"string","enum":[` + boxes + `]}},"required":["box"],"additionalProperties":false}`,
			Events:      events, Slots: []string{}, Binding: "data", ReadOnly: "Disable navigation and refresh.",
			Example: `{"type":"component","component":{"id":"` + kind + `","kind":"` + kind + `","version":"1.0","props":{"box":"pending"}}}`,
		})
	}
	const inboxBoxes = `"pending","processed","cc"`
	register(feedKind, "Filter submitted or received requests and open a request.", inboxBoxes+`,"submitted"`, "open", "reload", "applicants")
	register(inboxDetailKind, "View a received request in the authorized inbox.", inboxBoxes, "reload")
}

func workspaceNavigation() ar.Node {
	return region("workspace-navigation", navigationKind, "", props{})
}

// Each view owns its data. A permission on one view must never gate the others.
func workspace(view ar.PageV3) ar.PageV3 {
	root := view.Root.Layout
	nav := workspaceNavigation()
	body := root.Children[1]
	nav.Layout.Props.ColumnSpan = new(3)
	body.Layout.Props.ColumnSpan = new(9)
	nav.Layout.Props.Responsive = map[string]ar.LayoutProps{"sm": {ColumnSpan: new(12)}, "lg": {ColumnSpan: new(2)}}
	body.Layout.Props.Responsive = map[string]ar.LayoutProps{"sm": {ColumnSpan: new(12)}, "lg": {ColumnSpan: new(10)}}
	// The navigation column spans the entire row so its sticky contents follow scrolling.
	root.Props.Align = "stretch"
	body.Layout.Props.Align = "start"
	root.Children = []ar.Node{root.Children[0], nav, body}
	return view
}

func refreshSource(source string) ar.EventBinding {
	return ar.EventBinding{Event: "reload", Action: "refresh", Target: source}
}

func requestFeed(box, source, target string) ar.Node {
	events := []ar.EventBinding{navigate(target, ar.Bind("instanceId", "event.instanceId")), refreshSource(source)}
	if box != "submitted" {
		events = append(events, approvalAction("applicants", "inbox.list", "box", "applicantSearch", "applicantId"))
	}
	return region("request-feed", feedKind, "$"+source, props{"box": box}, events...)
}

func addInboxPages(protocol *ar.ApplicationV3, box string) {
	source := "inbox-" + box
	id, route := "approval."+source, "/approval/inbox/"+box
	detailID, detailSource := id+"-detail", source+"-detail"
	filter := ar.Const("box", strconv.Quote(box))
	protocol.Providers = append(protocol.Providers,
		ar.Provider{ID: id, Capability: ar.Ref("approval.inbox.list"), KeyField: "instanceId", Pagination: "none", Input: []ar.Mapping{filter}},
		ar.Provider{ID: detailID, Capability: ar.Ref("approval.inbox.get"), KeyField: "instanceId", Pagination: "none", Input: []ar.Mapping{filter, ar.Bind("instanceId", "route.instanceId")}},
	)
	feed := requestFeed(box, source, detailID)
	detail := region("inbox-detail", inboxDetailKind, "$"+detailSource, props{"box": box}, refreshSource(detailSource))
	protocol.Pages = append(protocol.Pages,
		workspace(page(id, route, "workspace."+box, "workspace.received", source, ar.AuthenticatedPermission, feed)),
		page(detailID, route+"/:instanceId", "requestDetail", "workspace.received", detailSource, ar.AuthenticatedPermission, detail),
	)
}
