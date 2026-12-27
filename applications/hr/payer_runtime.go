package hr

import ar "horizon/foundation/kernel/applicationruntime"

const (
	payerPage        = "hr.payers"
	payerDetailPage  = "hr.payerDetail"
	payerActionsKind = "hr-payer-actions"
)

func registerPayerContracts() {
	ar.RegisterUIContracts(ar.UIContract{
		Name: payerActionsKind, Version: "1.0", Category: "element",
		Description: "Register a payroll entity, grant an account access to it, or confirm the selected operator's removal.",
		PropsSchema: `{"type":"object","additionalProperties":false}`,
		Events:      []string{"create", "options", "authorize", "assign", "dismiss", "reload"}, Slots: []string{}, Binding: "data",
		ReadOnly: "Show the payroll entity and current grants without authorization controls.",
		Example:  `{"type":"component","component":{"id":"payer-actions","kind":"hr-payer-actions","version":"1.0","props":{}}}`,
	})
}

func addPayerPages(app *ar.ApplicationV3) {
	app.Providers = append(app.Providers,
		ar.Provider{ID: payerPage, Capability: ar.Ref(payerListName), KeyField: "id", Pagination: "none"},
		ar.Provider{ID: payerDetailPage, Capability: ar.Ref(payerGetName), KeyField: "id", Pagination: "none", Input: []ar.Mapping{ar.Bind("id", "route.id")}},
	)
	reload := ar.EventBinding{Event: "reload", Action: "refresh", Target: "payer"}
	add := region("new-payer", payerActionsKind, "$payer", object{}, action("create", payerCreateName, true, "code", "name"), reload)
	panel := region("payers", "table-panel", "$payer", object{
		"keyField": "id", "rowsPath": "items", "search": true, "searchFields": []string{"code", "name"},
		"columns": []object{
			{"name": "code", "labelKey": "hr:payer.code", "display": "mono"},
			{"name": "name", "labelKey": "hr:payer.name"},
			{"name": "operators", "labelKey": "hr:payer.count"},
		},
		"rowActions": []object{{"mode": "event", "event": "open", "permission": payerGetName, "icon": "eye", "labelKey": "hr:payer.detail"}},
	}, nav("open", payerDetailPage, ar.Bind("id", "event.id")))
	panel.Layout.Props.ColumnSpan = new(12)
	list := page(payerPage, "/hr/payers", "payer.title", payerListName, "payer", []ar.Node{rosterLink("dashboard"), add}, []ar.Node{panel, payerStaff("unassigned")})

	actions := region("operators", payerActionsKind, "$payer", object{},
		action("options", referenceName, false, "source", "search", "ids"),
		action("authorize", payerGrantName, true, "payerId", "accountId", "granted"),
		action("assign", payerAssignName, true, "payerId", "day", "employeeNos"),
		ar.EventBinding{Event: "dismiss", Action: "setData", Target: "_revocation"}, reload)
	summary := region("payer-record", "detail-panel", "$payer", object{
		"titleField": "name", "subtitleField": "code",
		"sections": []object{{"titleKey": "hr:payer.detail", "fields": []object{
			{"name": "code", "labelKey": "hr:payer.code"},
			{"name": "name", "labelKey": "hr:payer.name"},
		}}},
	})
	summary.Layout.Props.ColumnSpan = new(12)
	grants := region("grants", "table-panel", "$payer", object{
		"totalKey": "hr:performance.rowTotal", "panelHeading": object{"titleKey": "hr:payer.operators", "icon": "users"},
		"keyField": "id", "rowsPath": "grants", "search": true, "searchFields": []string{"name", "code"},
		"columns": []object{
			{"name": "name", "labelKey": "hr:payer.operator", "display": "avatar"},
			{"name": "code", "labelKey": "hr:payer.account", "display": "mono"},
			{"name": "changedAt", "labelKey": "hr:payer.changedAt", "display": "date"},
		},
		"rowActions": []object{{"mode": "event", "event": "revoke", "permission": payerGrantName, "icon": "shield", "labelKey": "hr:payer.revoke"}},
	}, ar.EventBinding{Event: "revoke", Action: "setData", Target: "_revocation",
		Payload: ar.Expression{Kind: "object", Fields: []ar.Mapping{ar.Bind("payer", "data.payer.id"), ar.Bind("account", "event.id"), ar.Bind("changedAt", "event.changedAt")}}})
	grants.Layout.Props.ColumnSpan = new(12)
	detail := page(payerDetailPage, "/hr/payers/:id", "payer.detail", payerGetName, "payer", []ar.Node{goTo("payers", "payer.title", payerPage, payerListName), actions}, []ar.Node{summary, grants, payerStaff("assignments")})
	detail.Root.Layout.Data = append(detail.Root.Layout.Data, ar.DataSpec{ID: "_revocation"})
	app.Pages = append(app.Pages, list, detail)
}

func payerStaff(path string) ar.Node {
	day := "hr:payer.arrival"
	if path == "assignments" {
		day = "hr:payer.since"
	}
	columns := []object{
		{"name": "name", "labelKey": "hr:fields.name", "display": "avatar"},
		{"name": "employeeNo", "labelKey": "hr:fields.employeeNo", "display": "mono"},
		{"name": "day", "labelKey": day, "display": "date"},
	}
	if path == "assignments" {
		columns = append(columns, object{"name": "until", "labelKey": "hr:payer.until", "display": "date", "emptyKey": "hr:payer.unbounded"})
	}
	panel := region(path, "table-panel", "$payer", object{
		"totalKey": "hr:performance.rowTotal", "panelHeading": object{"titleKey": "hr:payer." + path, "icon": "users"}, "keyField": "id", "rowsPath": path,
		"search": true, "searchParam": "employeeSearch", "searchFields": []string{"name", "employeeNo"}, "columns": columns,
	})
	panel.Layout.Props.ColumnSpan = new(12)
	allowed := ar.Condition("and", ar.Condition("in", ar.Literal(`"hr.payer.assign"`), ar.Path("context.permissions")), ar.Condition("exists", ar.Path("data.payer."+path)))
	panel.Layout.Visible = &allowed
	return panel
}
