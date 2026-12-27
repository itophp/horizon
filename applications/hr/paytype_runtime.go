package hr

import (
	ar "horizon/foundation/kernel/applicationruntime"
	c "horizon/foundation/kernel/capability/contracts"
)

const (
	payTypePage        = "hr.payTypes"
	payTypeDetailPage  = "hr.payTypeDetail"
	jobPayTypePage     = "hr.jobPayTypes"
	payTypeActionsKind = "hr-pay-type-actions"
	payTypeEditorKind  = "hr-pay-type-editor"
)

func registerPayTypeContracts() {
	for _, spec := range []struct {
		name, description string
		events            []string
	}{
		{payTypeActionsKind, "Select an as-of date or add a job default without changing employee history.", []string{"jobOptions", "setDefault", "reload"}},
		{payTypeEditorKind, "Review and confirm a personal pay basis or a proposed job transfer.", []string{"assign", "decide", "date", "reload"}},
	} {
		ar.RegisterUIContracts(ar.UIContract{Name: spec.name, Version: "1.0", Category: "element", Description: spec.description,
			PropsSchema: `{"type":"object","additionalProperties":false}`, Events: spec.events, Slots: []string{}, Binding: "data",
			ReadOnly: "Disable editing and directory suggestions.",
			Example:  `{"type":"component","component":{"id":"action","kind":"` + spec.name + `","version":"1.0","props":{}}}`})
	}
}

func payTypeFilters() (*c.Schema, []ar.ListFilterField) {
	options := []ar.ListFilterOption{}
	for _, name := range []string{"monthly", "hourly", "pending"} {
		options = append(options, ar.ListFilterOption{Value: name, LabelKey: "hr:paytype.types." + name})
	}
	fields := []ar.ListFilterField{
		{Key: "keyword", LabelKey: "hr:paytype.search", ValueType: "string", Conditions: []string{"contains"}, DefaultCondition: "contains", DefaultVisible: true},
		{Key: "payType", LabelKey: "hr:paytype.payType", ValueType: "enum", Conditions: []string{"eq"}, DefaultCondition: "eq", DefaultVisible: true, Options: options},
	}
	return c.ListFilters(map[string]c.ListFilterRule{"keyword": {Value: c.Str(1, 160), Conditions: fields[0].Conditions}, "payType": {Value: c.Enum("monthly", "hourly", "pending"), Conditions: fields[1].Conditions}}), fields
}

func addPayTypePages(app *ar.ApplicationV3) {
	_, filters := payTypeFilters()
	app.Providers = append(app.Providers,
		ar.Provider{ID: payTypePage, Capability: ar.Ref(payTypeListName), KeyField: "id", Pagination: "server", PageSize: rosterPageSize, Filters: filters,
			Input: []ar.Mapping{ar.Bind("day", "query.day"), ar.Bind("page", "query.page"), ar.Bind("pageSize", "query.pageSize")}},
		ar.Provider{ID: payTypeDetailPage, Capability: ar.Ref(payTypeGetName), KeyField: "id", Pagination: "none",
			Input: []ar.Mapping{ar.Bind("id", "route.id"), ar.Bind("day", "route.day")}},
		ar.Provider{ID: jobPayTypePage, Capability: ar.Ref(jobPayTypeListName), KeyField: "id", Pagination: "none"})
	pay := object{"name": "payType", "labelKey": "hr:paytype.payType", "display": "enumBadge", "prefixKey": "hr:paytype.types."}
	source := object{"name": "source", "labelKey": "hr:paytype.source", "display": "enumBadge", "prefixKey": "hr:paytype.sources."}
	effective := object{"name": "effectiveDate", "labelKey": "hr:paytype.effectiveDate", "display": "date"}
	job := object{"name": "job", "labelKey": "hr:fields.job"}
	author := object{"name": "author", "labelKey": "hr:capacity.author", "display": "avatar"}
	created := object{"name": "createdAt", "labelKey": "hr:capacity.createdAt", "display": "date"}
	listLink := goTo("pay-types", "paytype.title", payTypePage, payTypeListName)
	jobLink := goTo("defaults", "paytype.defaults", jobPayTypePage, jobPayTypeListName)
	date := region("day", payTypeActionsKind, "$pay", object{})
	counts := metricStrip("pay", "types-", "paytype.types.", []string{"monthly", "hourly", "pending"}, ar.LayoutProps{ColumnSpan: new(8)})
	table := region("people", "table-panel", "$pay", object{
		"keyField": "id", "rowsPath": "items", "search": false, "serverPage": true, "defaultPageSize": rosterPageSize, "totalPath": "total",
		"columns": []object{
			{"name": "name", "labelKey": "hr:fields.name", "display": "avatar"},
			{"name": "employeeNo", "labelKey": "hr:fields.employeeNo", "display": "mono"},
			{"name": "department", "labelKey": "hr:roster.department"}, job, pay, source, effective,
			{"name": "transfer", "labelKey": "hr:paytype.transfer", "display": "enumBadge", "prefixKey": "hr:paytype.transfers."}},
		"rowActions": []object{{"mode": "event", "event": "open", "permission": payTypeGetName, "icon": "eye", "labelKey": "hr:paytype.detail"}},
	}, nav("open", payTypeDetailPage, ar.Bind("id", "event.id"), ar.Bind("day", "event.day")))
	table.Layout.Props.ColumnSpan = new(12)
	editor := region("edit", payTypeEditorKind, "$pay", object{},
		nav("date", payTypeDetailPage, ar.Bind("id", "event.id"), ar.Bind("day", "event.day")),
		action("assign", payTypeAssignName, true, "id", "day", "postingRevision", "baseId", "defaultId", "choice"),
		action("decide", payTypeDecideName, true, "id", "changeId", "priorId", "defaultId", "baseId", "choice"),
		ar.EventBinding{Event: "reload", Action: "refresh", Target: "pay"})
	editor.Layout.Props.ColumnSpan = new(12)
	history := region("history", "table-panel", "$pay", object{
		"totalKey": "runtime:total", "panelHeading": object{"titleKey": "hr:paytype.history", "icon": "file-text"}, "keyField": "id", "rowsPath": "history",
		"search": false, "columns": []object{effective, job, pay, source,
			{"name": "defaultSince", "labelKey": "hr:paytype.defaultSince", "display": "date", "emptyKey": "hr:roster.empty"}, author, created}})
	history.Layout.Props.ColumnSpan = new(12)
	defaults := region("job-default", payTypeActionsKind, "$pay", object{},
		action("jobOptions", catalogName("job", "options"), false, "search", "ids"),
		action("setDefault", jobPayTypeSetName, true, "jobId", "effectiveDate", "payType", "baseId"),
		ar.EventBinding{Event: "reload", Action: "refresh", Target: "pay"})
	defaults.Layout.Props.ColumnSpan = new(12)
	versions := region("versions", "table-panel", "$pay", object{
		"totalKey": "runtime:total", "panelHeading": object{"titleKey": "hr:paytype.jobHistory", "icon": "file-text"}, "keyField": "id", "rowsPath": "items",
		"search": true, "searchFields": []string{"job"}, "columns": []object{job, pay, effective, author, created}})
	versions.Layout.Props.ColumnSpan = new(12)
	app.Pages = append(app.Pages,
		page(payTypePage, "/hr/pay-types", "paytype.title", payTypeListName, "pay", []ar.Node{date, jobLink}, []ar.Node{counts, table}),
		page(payTypeDetailPage, "/hr/pay-types/:id/:day", "paytype.detail", payTypeGetName, "pay", []ar.Node{listLink, jobLink}, []ar.Node{editor, history}),
		page(jobPayTypePage, "/hr/job-pay-types", "paytype.defaults", jobPayTypeListName, "pay", []ar.Node{listLink, catalogLink("job")}, []ar.Node{defaults, versions}))
}
