package hr

import ar "horizon/foundation/kernel/applicationruntime"

const (
	agreementPage   = "hr.agreements"
	agreementKind   = "hr-employee-agreements"
	myAgreementKind = "hr-my-agreements"
)

func registerAgreementContracts() {
	for _, spec := range []struct {
		name, description string
		events            []string
	}{
		{agreementKind, "Review and approve an employee's contract versions and signed originals.", []string{"get", "options", "template", "request", "preview", "submit", "apply", "cancel", "upload", "download"}},
		{myAgreementKind, "View signed agreement versions and download originals for the linked account.", []string{"mine", "downloadMine"}},
	} {
		ar.RegisterUIContracts(ar.UIContract{Name: spec.name, Version: "1.0", Category: "element", Description: spec.description, PropsSchema: `{"type":"object","additionalProperties":false}`,
			Events: spec.events, Slots: []string{}, Binding: "data", ReadOnly: "Disable private reads, file access and mutations.",
			Example: `{"type":"component","component":{"id":"` + spec.name + `","kind":"` + spec.name + `","version":"1.0","props":{}}}`})
	}
}

func agreementPanel() ar.Node {
	panel := region(agreementKind, agreementKind, "$staff", object{},
		action("get", agGet, false, "id"), action("options", referenceName, false, "source", "search", "ids"),
		action("template", agTemplate, true, "hrManagerId"),
		action("request", agRequest, true, "id", "revision", "kind", "previousId", "agreementNo", "category", "employer", "startDate", "endDate", "effectiveDate", "note"),
		action("preview", agPreview, true, "id", "revision", "applicantDepartmentId"),
		action("submit", agSubmit, true, "id", "revision", "previewId"),
		action("apply", agApply, true, "id", "revision", "signedDate"),
		action("cancel", agCancel, true, "id", "revision"),
		action("upload", agUpload, true, "id", "revision", "name", "content"),
		action("download", agDownload, false, "id", "fileId"))
	panel.Layout.Props.ColumnSpan = new(12)
	return panel
}

func myAgreementPanel() ar.Node {
	panel := region(myAgreementKind, myAgreementKind, "$self", object{}, action("mine", agMine, false), action("downloadMine", agDownloadMine, false, "id", "fileId"))
	panel.Layout.Props.ColumnSpan = new(12)
	return panel
}

func addAgreementPages(app *ar.ApplicationV3) {
	_, filters := agreementFilters()
	provider := ar.Provider{ID: agreementPage, Capability: ar.Ref(agreementListName), KeyField: "id", Pagination: "server", PageSize: rosterPageSize, Filters: filters,
		Input: []ar.Mapping{ar.Bind("page", "query.page"), ar.Bind("pageSize", "query.pageSize")}}
	app.Providers = append(app.Providers, provider)
	var body []ar.Node
	for _, key := range []string{"active", "expiring", "expired", "pending"} {
		n := region("contracts-"+key, "metric-value", "", object{"titleKey": "hr:agreement.metric." + key})
		n.Layout.Children[0].Component.Bindings = []ar.Mapping{ar.Bind("value", "data.agreements."+key)}
		n.Layout.Props.ColumnSpan = new(6)
		n.Layout.Props.Responsive = map[string]ar.LayoutProps{"lg": {ColumnSpan: new(3)}}
		body = append(body, n)
	}
	cols := []object{
		{"name": "name", "labelKey": "hr:fields.name", "display": "avatar"},
		{"name": "employeeStatus", "labelKey": "hr:roster.status", "display": "enumBadge", "prefixKey": "hr:roster.states."},
		{"name": "agreementNo", "labelKey": "hr:agreement.agreementNo", "display": "mono"},
		{"name": "status", "labelKey": "hr:agreement.status", "display": "enumBadge", "prefixKey": "hr:agreement.states."},
		{"name": "kind", "labelKey": "hr:agreement.action", "display": "enumBadge", "prefixKey": "hr:agreement.kinds."},
		{"name": "category", "labelKey": "hr:agreement.category"}, {"name": "employer", "labelKey": "hr:agreement.employer"},
	}
	for _, key := range []string{"startDate", "endDate", "effectiveDate", "signedDate", "terminatedOn"} {
		cols = append(cols, object{"name": key, "display": "date", "labelKey": "hr:agreement." + key, "emptyKey": "hr:roster.empty"})
	}
	table := region("contracts-table", "table-panel", "$agreements", object{
		"keyField": "id", "rowsPath": "items", "columns": cols, "search": false, "serverPage": true, "defaultPageSize": rosterPageSize, "totalPath": "total",
		"rowActions": []object{{"mode": "event", "event": "open", "icon": "eye", "permission": staffGetName, "labelKey": "hr:roster.review"}}},
		nav("open", staffPage, ar.Bind("id", "event.employeeId")))
	table.Layout.Props.ColumnSpan = new(12)
	body = append(body, table)
	app.Pages = append(app.Pages, page(agreementPage, "/hr/contracts", "agreement.heading", agreementListName, "agreements", []ar.Node{
		rosterLink("dashboard"), goTo("staff", "agreement.newFromStaff", "hr.staff", rosterName)}, body))
}
