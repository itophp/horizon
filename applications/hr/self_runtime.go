package hr

import ar "horizon/foundation/kernel/applicationruntime"

const (
	selfPage          = "hr.self"
	servicePage       = "hr.services"
	serviceDetailPage = "hr.serviceDetail"
	selfKind          = "hr-self-service"
	deskKind          = "hr-service-desk"
)

func addSelfPages(app *ar.ApplicationV3) {
	app.Providers = append(app.Providers,
		ar.Provider{ID: selfPage, Capability: ar.Ref(selfGetName), KeyField: "id", Pagination: "none"},
		ar.Provider{ID: servicePage, Capability: ar.Ref(serviceListName), KeyField: "requestId", Pagination: "server", PageSize: rosterPageSize, Input: []ar.Mapping{ar.Bind("page", "query.page"), ar.Bind("pageSize", "query.pageSize")}},
		ar.Provider{ID: serviceDetailPage, Capability: ar.Ref(serviceGetName), KeyField: "id", Pagination: "none", Input: []ar.Mapping{ar.Bind("id", "route.id")}})
	requests := region(selfKind, selfKind, "$self", object{},
		action("request", selfRequestName, true, "revision", "kind", "profile", "reason", "effectiveDate"),
		ar.EventBinding{Event: "reload", Action: "refresh", Target: "self"})
	summary := region("my-assignment", "detail-panel", "$self", object{
		"recordPath": "employee", "titleField": "name", "subtitleField": "employeeNo", "statusField": "status", "statusValuePrefix": "hr:roster.states.",
		"sections": []object{assignmentSection(), {"titleKey": "hr:selfService.employment", "fields": []object{
			{"name": "actualDate", "labelKey": "hr:actualDate", "display": "date"},
			{"name": "employment", "labelKey": "hr:fields.employment"},
			{"name": "category", "labelKey": "hr:fields.category", "emptyKey": "hr:roster.empty"},
			{"name": "employer", "labelKey": "hr:fields.employer", "emptyKey": "hr:roster.empty"},
		}}},
	})
	history := region("my-history", "table-panel", "$self", object{
		"keyField": "id", "rowsPath": "history", "search": false, "titleKey": "hr:staff.history",
		"columns": []object{
			{"name": "event", "labelKey": "hr:staff.event", "display": "enumBadge", "prefixKey": "hr:staff.events."},
			{"name": "effectiveDate", "labelKey": "hr:roster.effective", "display": "date"},
			{"name": "department", "labelKey": "hr:roster.department", "emptyKey": "hr:roster.empty"},
			{"name": "job", "labelKey": "hr:roster.job"},
			{"name": "supervisor", "labelKey": "hr:fields.supervisorId", "emptyKey": "hr:roster.empty"},
		},
	})
	pending := region("pending", "metric-value", "", object{"titleKey": "hr:selfService.status.pending"})
	pending.Layout.Children[0].Component.Bindings = []ar.Mapping{ar.Bind("value", "data.queue.pending")}
	list := region("requests", "table-panel", "$queue", object{
		"keyField": "requestId", "rowsPath": "items", "search": false, "serverPage": true, "defaultPageSize": rosterPageSize, "totalPath": "total",
		"columns": []object{
			{"name": "name", "labelKey": "hr:fields.name", "display": "avatar"},
			{"name": "employeeNo", "labelKey": "hr:fields.employeeNo", "display": "mono"},
			{"name": "department", "labelKey": "hr:roster.department", "emptyKey": "hr:roster.empty"},
			{"name": "kind", "labelKey": "hr:selfService.type", "display": "enumBadge", "prefixKey": "hr:selfService.kind."},
			{"name": "status", "labelKey": "hr:selfService.progress", "display": "enumBadge", "prefixKey": "hr:selfService.status."},
			{"name": "createdAt", "labelKey": "hr:selfService.createdAt", "display": "date"},
			{"name": "reviewedAt", "labelKey": "hr:selfService.reviewedAt", "display": "date", "emptyKey": "hr:roster.empty"},
		},
		"rowActions": []object{{"mode": "event", "event": "open", "icon": "eye", "permission": serviceGetName, "labelKey": "hr:selfService.detail"}},
	}, nav("open", serviceDetailPage, ar.Bind("id", "event.requestId")))
	desk := region(deskKind, deskKind, "$desk", object{},
		action("decide", serviceDecideName, true, "id", "revision", "decision", "note", "certificate"),
		nav("staff", staffPage, ar.Bind("id", "event.id")),
		ar.EventBinding{Event: "reload", Action: "refresh", Target: "desk"})
	for _, n := range []ar.Node{requests, summary, history, pending, list, desk} {
		n.Layout.Props.ColumnSpan = new(12)
	}
	app.Pages = append(app.Pages,
		page(selfPage, "/hr/self", "selfService.title", ar.AuthenticatedPermission, "self", []ar.Node{goTo("reviews", "staff.reviews", reviewsPage, ar.AuthenticatedPermission)}, []ar.Node{summary, requests, myAgreementPanel(), history}),
		page(servicePage, "/hr/services", "selfService.desk", serviceListName, "queue", []ar.Node{rosterLink("dashboard")}, []ar.Node{pending, list}),
		page(serviceDetailPage, "/hr/services/:id", "selfService.detail", serviceGetName, "desk", []ar.Node{goTo("back", "selfService.desk", servicePage, serviceListName)}, []ar.Node{desk}))
}
