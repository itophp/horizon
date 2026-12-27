package hr

import (
	ar "horizon/foundation/kernel/applicationruntime"
	c "horizon/foundation/kernel/capability/contracts"
)

func salaryFilters() (*c.Schema, []ar.ListFilterField) {
	stages := []string{"waiting", "pending", "approved", "effective"}
	options := []ar.ListFilterOption{}
	for _, stage := range stages {
		options = append(options, ar.ListFilterOption{Value: stage, LabelKey: "hr:salary.stages." + stage})
	}
	filters := []ar.ListFilterField{
		{Key: "keyword", LabelKey: "hr:salary.search", ValueType: "string", Conditions: []string{"contains"}, DefaultCondition: "contains", DefaultVisible: true},
		{Key: "stage", LabelKey: "hr:salary.stage", ValueType: "enum", Conditions: []string{"eq"}, DefaultCondition: "eq", DefaultVisible: true, Options: options},
	}
	return c.ListFilters(map[string]c.ListFilterRule{"keyword": {Value: c.Str(1, 255), Conditions: filters[0].Conditions}, "stage": {Value: c.Enum(stages...), Conditions: filters[1].Conditions}}), filters
}

const salaryPage = "hr.salaries"
const salaryDetailPage = "hr.salaryDetail"

func addSalaryPages(app *ar.ApplicationV3) {
	_, filters := salaryFilters()
	app.Providers = append(app.Providers, ar.Provider{ID: salaryPage, Capability: ar.Ref(salaryListName), KeyField: "id", Pagination: "server", PageSize: rosterPageSize, Filters: filters,
		Input: []ar.Mapping{ar.Bind("page", "query.page"), ar.Bind("pageSize", "query.pageSize")}},
		ar.Provider{ID: salaryDetailPage, Capability: ar.Ref(salaryGetName), KeyField: "id", Pagination: "none", Input: []ar.Mapping{ar.Bind("id", "route.id")}})
	counts := metricStrip("salary", "salary-", "salary.metrics.", []string{"total", "waiting", "pending", "approved"}, ar.LayoutProps{ColumnSpan: new(6)})
	list := region("salary-list", "table-panel", "$salary", object{
		"keyField": "id", "rowsPath": "items", "columns": []object{
			{"name": "name", "labelKey": "hr:salary.person", "display": "avatar"}, {"name": "employeeNo", "labelKey": "hr:salary.number", "display": "mono"},
			{"name": "payer", "labelKey": "hr:payplan.payer"}, {"name": "since", "labelKey": "hr:salary.since", "display": "date"},
			{"name": "until", "labelKey": "hr:salary.until", "display": "date", "emptyKey": "hr:payer.unbounded"}, {"name": "tasks", "labelKey": "hr:salary.tasks"},
			{"name": "stage", "labelKey": "hr:salary.stage", "display": "enumBadge", "prefixKey": "hr:salary.stages."}},
		"search": false, "serverPage": true, "defaultPageSize": rosterPageSize, "totalPath": "total",
		"rowActions": []object{{"mode": "event", "event": "open", "permission": salaryGetName, "icon": "eye", "labelKey": "hr:salary.detail"}},
	}, nav("open", salaryDetailPage, ar.Bind("id", "event.id")))
	list.Layout.Props.ColumnSpan = new(12)
	reload := ar.EventBinding{Event: "reload", Action: "refresh", Target: "salary"}
	bulk := region("salary-import", "hr-salary-import", "$salary", object{}, action("payerOptions", payerOptionsName, false, "search", "ids"), action("import", salaryImportName, true, "payerId", "rows"), reload)
	app.Pages = append(app.Pages, page(salaryPage, "/hr/salaries", "salary.title", salaryListName, "salary", []ar.Node{
		rosterLink("dashboard"), goTo("types", "paytype.title", payTypePage, payTypeListName), goTo("payers", "payer.title", payerPage, payerListName), goTo("plans", "payplan.title", payPlanPage, payPlanListName), bulk}, []ar.Node{counts, list}))
	summary := region("employee", "detail-panel", "$salary", object{"titleField": "name", "subtitleField": "employeeNo",
		"sections": []object{{"titleKey": "hr:salary.assignment", "fields": []object{
			{"name": "payer", "labelKey": "hr:payplan.payer"}, {"name": "since", "labelKey": "hr:salary.since", "display": "date"}, {"name": "until", "labelKey": "hr:salary.until", "display": "date", "emptyKey": "hr:payer.unbounded"}}}}})
	summary.Layout.Props.ColumnSpan = new(12)
	editor := region("salary-editor", "hr-salary-editor", "$salary", object{},
		action("context", salaryContextName, false, "id", "day"), action("planOptions", payPlanOptionsName, false, "payerId", "day", "payType", "departmentId", "jobId", "search", "ids"),
		action("request", salaryRequestName, true, "request"), action("decide", salaryReviewName, true, "id", "revision", "approve", "note"), action("apply", salaryApplyName, true, "id", "revision"), reload)
	editor.Layout.Props.ColumnSpan = new(12)
	app.Pages = append(app.Pages, page(salaryDetailPage, "/hr/salaries/:id", "salary.detail", salaryGetName, "salary", []ar.Node{goTo("salaries", "salary.title", salaryPage, salaryListName)}, []ar.Node{summary, editor}))
}
