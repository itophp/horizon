package hr

import (
	"strconv"

	ar "horizon/foundation/kernel/applicationruntime"
	c "horizon/foundation/kernel/capability/contracts"
)

var dashboardMetrics = []string{"current", "active", "probation", "due", "late", "pending"}

func registerRosterContracts() {
	ar.RegisterUIContracts(ar.UIContract{Name: "hr-roster-export", Version: "1.0", Category: "element",
		Description: "Download a filtered, authorized employee register without retaining the export in the invocation history.",
		PropsSchema: `{"type":"object","additionalProperties":false}`, Events: []string{"export"}, Slots: []string{},
		Binding: "data", ReadOnly: "Disable downloading the register.", Example: `{"type":"component","component":{"id":"export","kind":"hr-roster-export","version":"1.0","props":{}}}`})
}

func rosterFilters() (*c.Schema, []ar.ListFilterField) {
	statuses := []string{"active", "probation", "regular", "departed"}
	var options []ar.ListFilterOption
	for _, status := range statuses {
		options = append(options, ar.ListFilterOption{Value: status, LabelKey: "hr:roster.states." + status})
	}
	rules := map[string]c.ListFilterRule{}
	config := []ar.ListFilterField{
		{Key: "keyword", LabelKey: "hr:roster.search", ValueType: "string", Conditions: []string{"contains"}, DefaultCondition: "contains", DefaultVisible: true},
		{Key: "status", LabelKey: "hr:roster.status", ValueType: "enum", Conditions: []string{"eq"}, DefaultCondition: "eq", Options: options, DefaultVisible: true},
		{Key: "actualDate", LabelKey: "hr:actualDate", ValueType: "date", Conditions: []string{"eq", "gte", "lte"}, DefaultCondition: "eq", DefaultVisible: true},
		{Key: "department", LabelKey: "hr:roster.department", ValueType: "string", Conditions: []string{"contains"}, DefaultCondition: "contains"},
		{Key: "job", LabelKey: "hr:roster.job", ValueType: "string", Conditions: []string{"contains"}, DefaultCondition: "contains"},
		{Key: "category", LabelKey: "hr:fields.category", ValueType: "string", Conditions: []string{"contains"}, DefaultCondition: "contains"},
	}
	for _, item := range config {
		value := c.Str(1, 255)
		switch item.ValueType {
		case "enum":
			value = c.Enum(statuses...)
		case "date":
			value = dateSchema()
		}
		rules[item.Key] = c.ListFilterRule{Conditions: item.Conditions, Value: value}
	}
	return c.ListFilters(rules), config
}

func rosterLink(view string) ar.Node {
	return goTo("open-"+view, "roster."+view, "hr."+view, rosterName)
}

func rosterTable(view string) ar.Node {
	cols := []object{
		{"name": "name", "labelKey": "hr:fields.name", "display": "avatar"},
		{"name": "employeeNo", "labelKey": "hr:fields.employeeNo", "display": "mono"},
		{"name": "department", "labelKey": "hr:roster.department", "display": "fallback", "emptyKey": "hr:roster.empty"},
		{"name": "job", "labelKey": "hr:roster.job"},
	}
	switch view {
	case "pending", "regularization", "transfer", "departure":
		cols = append(cols,
			object{"name": "kind", "labelKey": "hr:roster.change", "display": "enumBadge", "prefixKey": "hr:roster.kinds."},
			object{"name": "effectiveDate", "labelKey": "hr:roster.effective", "display": "date"},
			object{"name": "step", "labelKey": "hr:roster.progress", "display": "enumBadge", "prefixKey": "hr:roster.steps."},
			object{"name": "openTasks", "labelKey": "hr:roster.tasks"})
	default:
		cols = append(cols, object{"name": "supervisor", "labelKey": "hr:fields.supervisorId", "display": "fallback", "emptyKey": "hr:roster.empty"})
		switch view {
		case "staff", "current", "active":
			cols = append(cols,
				object{"name": "status", "labelKey": "hr:roster.status", "display": "enumBadge", "prefixKey": "hr:roster.states."},
				object{"name": "grade", "labelKey": "hr:roster.grade", "display": "fallback", "emptyKey": "hr:roster.empty"},
				object{"name": "category", "labelKey": "hr:fields.category", "display": "fallback", "emptyKey": "hr:roster.empty"},
				object{"name": "employment", "labelKey": "hr:fields.employment", "display": "fallback", "emptyKey": "hr:roster.empty"})
		}
		cols = append(cols, object{"name": "actualDate", "labelKey": "hr:actualDate", "display": "date"})
		if view != "active" {
			cols = append(cols, object{"name": "probationDue", "labelKey": "hr:roster.dueDate", "display": "date", "emptyKey": "hr:roster.empty"})
		}
		if view == "dashboard" || view == "probation" || view == "due" || view == "late" {
			cols = append(cols, object{"name": "remaining", "labelKey": "hr:roster.days"})
		}
	}
	props := object{"keyField": "id", "rowsPath": "items", "columns": cols, "search": false, "serverPage": true, "defaultPageSize": rosterPageSize, "totalPath": "total",
		"rowActions": []object{{"mode": "event", "event": "open", "icon": "eye", "permission": staffGetName, "labelKey": "hr:roster.review"}}}
	if view == "dashboard" {
		props["titleKey"] = "hr:roster.reminders"
	}
	node := region("roster-table", "table-panel", "$roster", props, nav("open", "hr.staffDetail", ar.Bind("id", "event.employeeId")))
	node.Layout.Props.ColumnSpan = new(12)
	return node
}

func addRosterPages(app *ar.ApplicationV3) {
	_, filters := rosterFilters()
	for _, view := range rosterViews {
		id := "hr." + view
		provider := ar.Provider{ID: id, Capability: ar.Ref(rosterName), KeyField: "id", Pagination: "server", PageSize: rosterPageSize,
			Input: []ar.Mapping{ar.Const("view", strconv.Quote(view)), ar.Bind("page", "query.page"), ar.Bind("pageSize", "query.pageSize")}}
		var body, commands []ar.Node
		if view == "dashboard" {
			commands = append(commands, goTo("onboarding", "views.all", homePage, listName), rosterLink("staff"), rosterLink("regularization"), rosterLink("transfer"), rosterLink("departure"),
				goTo("salaries", "salary.title", salaryPage, salaryListName), goTo("performance", "performance.indicators", performancePage, "hr.indicator.list"),
				goTo("capacity", "capacity.title", capacityPage, capacityListName), goTo("reports", "report.title", reportPage, reportName), goTo("contracts", "agreement.heading", agreementPage, agreementListName), goTo("desk", "selfService.desk", servicePage, serviceListName))
			body = append(body, workbenchMetrics("roster", "roster.", rosterName, dashboardMetrics), remindersMetric())
		} else {
			provider.Filters = filters
			commands = append(commands, rosterLink("dashboard"))
			if view == "staff" {
				commands = append(commands, catalogLink("job"), catalogLink("grade"), goTo("existing", "roster.import", "hr.staffImport", rosterImportName),
					region("download-roster", "hr-roster-export", "", object{}, action("export", rosterExportName, false, "filters")))
			} else {
				commands = append(commands, rosterLink("staff"))
			}
		}
		body = append(body, rosterTable(view))
		app.Providers = append(app.Providers, provider)
		app.Pages = append(app.Pages, page(id, "/hr/"+view, "roster."+view, rosterName, "roster", commands, body))
	}
	app.Pages = append(app.Pages, rosterImportPage())
}
