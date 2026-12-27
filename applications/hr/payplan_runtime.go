package hr

import (
	ar "horizon/foundation/kernel/applicationruntime"
	c "horizon/foundation/kernel/capability/contracts"
)

const (
	payPlanPage       = "hr.payPlans"
	payPlanDetailPage = "hr.payPlanDetail"
	payPlanEditorKind = "hr-pay-plan-editor"
)

func registerPayPlanContracts() {
	ar.RegisterUIContracts(ar.UIContract{Name: payPlanEditorKind, Version: "1.0", Category: "element",
		Description: "Test and submit a version of a compensation plan, review it independently and confirm activation.",
		PropsSchema: `{"type":"object","additionalProperties":false}`, Events: []string{"options", "jobOptions", "payerOptions", "preview", "request", "decide", "apply", "reload", "open"},
		Slots: []string{}, Binding: "data", ReadOnly: "Hide editing, trial calculation and review actions.",
		Example: `{"type":"component","component":{"id":"plan-editor","kind":"hr-pay-plan-editor","version":"1.0","props":{}}}`})
}

func payPlanFilters() (*c.Schema, []ar.ListFilterField) {
	stages := []string{"pending", "approved", "rejected", "effective"}
	options := []ar.ListFilterOption{}
	for _, stage := range stages {
		options = append(options, ar.ListFilterOption{Value: stage, LabelKey: "hr:payplan.stages." + stage})
	}
	filters := []ar.ListFilterField{
		{Key: "keyword", LabelKey: "hr:payplan.search", ValueType: "string", Conditions: []string{"contains"}, DefaultCondition: "contains", DefaultVisible: true},
		{Key: "stage", LabelKey: "hr:payplan.stage", ValueType: "enum", Conditions: []string{"eq"}, DefaultCondition: "eq", DefaultVisible: true, Options: options},
	}
	return c.ListFilters(map[string]c.ListFilterRule{"keyword": {Value: c.Str(1, 255), Conditions: filters[0].Conditions}, "stage": {Value: c.Enum(stages...), Conditions: filters[1].Conditions}}), filters
}

func payPlanEditor(detail bool) ar.Node {
	events := []ar.EventBinding{
		action("options", referenceName, false, "source", "search", "ids"), action("jobOptions", catalogName("job", "options"), false, "search", "ids"),
		action("payerOptions", payerOptionsName, false, "search", "ids"), action("preview", payPlanPreviewName, false, "definition"),
		action("request", payPlanRequestName, true, "definition", "token"), ar.EventBinding{Event: "reload", Action: "refresh", Target: "plan"},
		nav("open", payPlanDetailPage, ar.Bind("id", "event.id")),
	}
	if detail {
		events = append(events, action("decide", payPlanReviewName, true, "id", "revision", "approve", "note"), action("apply", payPlanApplyName, true, "id", "revision"))
	}
	return region("plan-editor", payPlanEditorKind, "$plan", object{}, events...)
}

func addPayPlanPages(app *ar.ApplicationV3) {
	_, filters := payPlanFilters()
	app.Providers = append(app.Providers, ar.Provider{ID: payPlanPage, Capability: ar.Ref(payPlanListName), KeyField: "id", Pagination: "server", PageSize: rosterPageSize, Filters: filters,
		Input: []ar.Mapping{ar.Bind("page", "query.page"), ar.Bind("pageSize", "query.pageSize")}},
		ar.Provider{ID: payPlanDetailPage, Capability: ar.Ref(payPlanGetName), KeyField: "id", Pagination: "none", Input: []ar.Mapping{ar.Bind("id", "route.id")}})
	counts := metricStrip("plan", "plan-", "payplan.metrics.", []string{"total", "pending", "approved", "effective"}, ar.LayoutProps{ColumnSpan: new(6)})
	list := region("plan-list", "table-panel", "$plan", object{
		"keyField": "id", "rowsPath": "items", "columns": []object{
			{"name": "code", "labelKey": "hr:payplan.code", "display": "mono"}, {"name": "name", "labelKey": "hr:payplan.name"},
			{"name": "version", "labelKey": "hr:payplan.version"}, {"name": "stage", "labelKey": "hr:payplan.stage", "display": "enumBadge", "prefixKey": "hr:payplan.stages."},
			{"name": "effectiveDate", "labelKey": "hr:payplan.effectiveDate", "display": "date"}, {"name": "payer", "labelKey": "hr:payplan.payer"},
			{"name": "basis", "labelKey": "hr:payplan.basis", "display": "enumBadge", "prefixKey": "hr:payplan.bases."},
			{"name": "department", "labelKey": "hr:payplan.department", "emptyKey": "hr:payplan.all"}, {"name": "job", "labelKey": "hr:payplan.job", "emptyKey": "hr:payplan.all"}},
		"search": false, "serverPage": true, "defaultPageSize": rosterPageSize, "totalPath": "total",
		"rowActions": []object{{"mode": "event", "event": "open", "permission": payPlanGetName, "icon": "eye", "labelKey": "hr:payplan.detail"}},
	}, nav("open", payPlanDetailPage, ar.Bind("id", "event.id")))
	list.Layout.Props.ColumnSpan = new(12)
	app.Pages = append(app.Pages, page(payPlanPage, "/hr/pay-plans", "payplan.title", payPlanListName, "plan", []ar.Node{rosterLink("dashboard"), payPlanEditor(false)}, []ar.Node{counts, list}))
	summary := region("plan-summary", "detail-panel", "$plan", object{
		"titleField": "name", "subtitleField": "code", "statusField": "stage", "statusValuePrefix": "hr:payplan.stages.",
		"sections": []object{
			{"titleKey": "hr:payplan.rules", "fields": []object{
				{"name": "payer", "labelKey": "hr:payplan.payer"}, {"name": "version", "labelKey": "hr:payplan.version"},
				{"name": "effectiveDate", "labelKey": "hr:payplan.effectiveDate", "display": "date"},
				{"name": "department", "labelKey": "hr:payplan.department", "emptyKey": "hr:payplan.all"}, {"name": "job", "labelKey": "hr:payplan.job", "emptyKey": "hr:payplan.all"},
				{"name": "cost", "labelKey": "hr:payplan.cost"},
				{"name": "basis", "labelKey": "hr:payplan.basis", "display": "enumBadge", "valueLabelPrefix": "hr:payplan.bases."},
				{"name": "incentive", "labelKey": "hr:payplan.incentive", "display": "enumBadge", "valueLabelPrefix": "hr:payplan.incentives."},
				{"name": "rounding", "labelKey": "hr:payplan.rounding", "display": "enumBadge", "valueLabelPrefix": "hr:payplan.roundings."},
			}},
			{"titleKey": "hr:payplan.audit", "fields": []object{
				{"name": "author", "labelKey": "hr:payplan.author", "emptyKey": "hr:roster.empty"}, {"name": "createdAt", "labelKey": "hr:payplan.createdAt", "display": "date", "emptyKey": "hr:roster.empty"},
				{"name": "reviewer", "labelKey": "hr:payplan.reviewer", "emptyKey": "hr:roster.empty"}, {"name": "reviewedAt", "labelKey": "hr:payplan.reviewedAt", "display": "date", "emptyKey": "hr:roster.empty"},
				{"name": "operator", "labelKey": "hr:payplan.operator", "emptyKey": "hr:roster.empty"}, {"name": "appliedAt", "labelKey": "hr:payplan.appliedAt", "display": "date", "emptyKey": "hr:roster.empty"},
				{"name": "reviewNote", "labelKey": "hr:payplan.note", "emptyKey": "hr:roster.empty"},
			}},
		}})
	items := region("plan-items", "table-panel", "$plan", object{
		"panelHeading": object{"titleKey": "hr:payplan.items", "icon": "file-text"}, "totalKey": "runtime:total",
		"keyField": "code", "rowsPath": "items", "search": false, "columns": []object{
			{"name": "code", "labelKey": "hr:payplan.itemCode"}, {"name": "name", "labelKey": "hr:payplan.itemName"},
			{"name": "kind", "labelKey": "hr:payplan.kind", "display": "enumBadge", "prefixKey": "hr:payplan.kinds."},
			{"name": "source", "labelKey": "hr:payplan.source", "display": "enumBadge", "prefixKey": "hr:payplan.sources."},
			{"name": "unit", "labelKey": "hr:payplan.unit", "display": "enumBadge", "prefixKey": "hr:payplan.units."},
			{"name": "visible", "labelKey": "hr:payplan.visible", "display": "enumBadge", "prefixKey": "hr:payplan.visibility."},
		}})
	summary.Layout.Props.ColumnSpan = new(12)
	items.Layout.Props.ColumnSpan = new(12)
	app.Pages = append(app.Pages, page(payPlanDetailPage, "/hr/pay-plans/:id", "payplan.detail", payPlanGetName, "plan",
		[]ar.Node{goTo("plans", "payplan.title", payPlanPage, payPlanListName), payPlanEditor(true)}, []ar.Node{summary, items}))
}
