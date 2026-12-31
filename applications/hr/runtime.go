package hr

import (
	"slices"
	"strconv"

	ar "horizon/foundation/kernel/applicationruntime"
	c "horizon/foundation/kernel/capability/contracts"
)

const (
	dossierPage     = "hr.dossier"
	accessPage      = "hr.access"
	accessKind      = "hr-provisioning-actions"
	homePage        = "hr.workspace"
	editorKind      = "hr-dossier-editor"
	launchKind      = "hr-onboarding-actions"
	cancelSelection = "_onboardingCancellation"
)

func registerContracts() {
	registerRosterContracts()
	registerAgreementContracts()
	registerReminderContracts()
	registerCapacityContracts()
	registerPerformanceContracts()
	registerPayTypeContracts()
	registerPayerContracts()
	registerPayPlanContracts()
	const listFilterProps = `{"type":"object","properties":{"listFilters":{"type":"boolean"}},"additionalProperties":false}`
	ar.RegisterUIContracts(ar.UIContract{
		Name: catalogEditorKind, Version: "1.0", Category: "element", Description: "Create, edit and change availability of a job or grade.",
		PropsSchema: listFilterProps,
		Events:      []string{"create", "update", "setActive", "reload"}, Slots: []string{}, Binding: "data",
		ReadOnly: "Disable mutations, document access and suggestions.",
		Example:  `{"type":"component","component":{"id":"hr-catalog-editor","kind":"hr-catalog-editor","version":"1.0","props":{}}}`,
	})
	for _, spec := range []struct {
		name, description string
		events            []string
	}{
		{monthKind, "Select a workspace calendar month for the current view.", []string{}},
		{selfKind, "Submit contact changes, request certificates and follow my personnel requests.", []string{"request", "reload"}},
		{deskKind, "Decide an employee request and review the linked personnel record.", []string{"decide", "staff", "reload"}},
		{"hr-salary-editor", "Check assignment history and submit or confirm a salary version for one employee.", []string{"context", "planOptions", "request", "decide", "apply", "reload"}},
		{"hr-salary-import", "Prepare and submit initial salaries for independent review.", []string{"payerOptions", "import", "reload"}},
		{lifecycleKind, "Manage probation, review changes and record handover results for one employee.", []string{"options", "jobOptions", "gradeOptions", "plan", "request", "template", "preview", "submit", "cancelChange", "apply", "task", "dossier", "reload", "complete", "settlementGet", "settlementSave", "settlementReview", "settlementPay", "settlementAdjust", "departureRemove", "departureReconcile"}},
		{reviewKind, "Submit a self-assessment or a review of a direct report.", []string{"evaluate", "reload"}},
		{launchKind, "Create or cancel an onboarding record, recognize a resume or prepare an approval template.", []string{"create", "recognize", "template", "options", "jobOptions", "gradeOptions", "open", "reload", "cancel", "dismiss"}},
		{editorKind, "Review private resume evidence, edit personnel information and handle the current arrival.", []string{"options", "jobOptions", "gradeOptions", "save", "upload", "download", "inspect", "prepare", "extract", "review", "issueSupplement", "preview", "submit", "reschedule", "cancel", "confirm", "provision", "reload"}},
		{accessKind, "Check and recover access for a confirmed employee without opening the personnel dossier.", []string{"provision", "reload"}},
	} {
		props := `{"type":"object","additionalProperties":false}`
		if spec.name == launchKind {
			props = listFilterProps
		}
		ar.RegisterUIContracts(ar.UIContract{Name: spec.name, Version: "1.0", Category: "element", Description: spec.description,
			PropsSchema: props, Events: spec.events, Slots: []string{}, Binding: "data", ReadOnly: "Disable mutations, document access and suggestions.",
			Example: `{"type":"component","component":{"id":"` + spec.name + `","kind":"` + spec.name + `","version":"1.0","props":{}}}`})
	}
}
func region(id, kind, source string, props object, events ...ar.EventBinding) ar.Node {
	v := &ar.ComponentSpec{ID: id, Kind: kind, Version: "1.0", Props: props, Data: source, Events: events}
	return ar.Node{Type: "layout", Layout: &ar.LayoutSpec{ID: id + "-layout", Kind: "grid", Props: ar.LayoutProps{Columns: "minmax(0, 1fr)"}, Children: []ar.Node{{Type: "component", Component: v}}}}
}
func nav(event, target string, fields ...ar.Mapping) ar.EventBinding {
	return ar.EventBinding{Event: event, Action: "navigate", Target: target, Payload: ar.Expression{Kind: "object", Fields: fields}}
}
func action(event, target string, write bool, keys ...string) ar.EventBinding {
	binding := ar.EventBinding{Event: event, Action: "invoke", Target: target + "@" + version, Payload: ar.Expression{Kind: "object"}}
	for _, key := range keys {
		binding.Payload.Fields = append(binding.Payload.Fields, ar.Bind(key, "event."+key))
	}
	if write {
		k := ar.Path("event.requestId")
		binding.IdempotencyKey = &k
	}
	return binding
}
func goTo(id, label, target, permission string) ar.Node {
	return region(id, "button", "", object{"action": object{"id": id, "labelKey": "hr:" + label, "permission": permission, "variant": "outline", "icon": "arrow-right"}}, nav("action", target))
}
func page(id, route, label, permission, source string, commands, body []ar.Node) ar.PageV3 {
	heading := region("title", "page-heading", "", object{"titleKey": "hr:" + label})
	header := ar.Node{Type: "layout", Layout: &ar.LayoutSpec{ID: "header", Kind: "stack", Props: ar.LayoutProps{Direction: "row", Align: "center", JustifyContent: "space-between", Wrap: "wrap", Gap: "12px", ColumnSpan: new(12)},
		Children: []ar.Node{heading, {Type: "layout", Layout: &ar.LayoutSpec{ID: "actions", Kind: "stack", Props: ar.LayoutProps{Direction: "row", Wrap: "wrap", Gap: "8px"}, Children: commands}}}}}
	root := &ar.LayoutSpec{ID: "root", Kind: "grid", Props: ar.LayoutProps{GridColumns: new(12), Gap: "16px", Width: "full", Align: "start"}, Children: append([]ar.Node{header}, body...), Data: []ar.DataSpec{{ID: source, Provider: id}}}
	return ar.PageV3{ID: id, Route: route, Permission: permission, SchemaVersion: "3.0", LayoutVersion: ar.CurrentLayoutVersion, TitleKey: "hr:" + label, SubtitleKey: "hr:description", Root: ar.Node{Type: "layout", Layout: root}}
}

var statuses = []string{"draft", "preview", "unknown", "approval", "unverified", "ready", "failed", "returned", "cancelled", "confirmed"}

func listFilters() (*c.Schema, []ar.ListFilterField) {
	opts := []ar.ListFilterOption{}
	for _, s := range statuses {
		opts = append(opts, ar.ListFilterOption{Value: s, LabelKey: "hr:status." + s})
	}
	fields := []ar.ListFilterField{
		{Key: "keyword", LabelKey: "hr:search", ValueType: "string", Conditions: []string{"contains"}, DefaultCondition: "contains", DefaultVisible: true},
		{Key: "status", LabelKey: "hr:progress", ValueType: "enum", Conditions: []string{"eq"}, DefaultCondition: "eq", Options: opts, DefaultVisible: true},
		{Key: "arrivalDate", LabelKey: "hr:arrivalDate", ValueType: "date", Conditions: []string{"eq", "gte", "lte"}, DefaultCondition: "eq", DefaultVisible: true},
	}
	values := map[string]*c.Schema{"keyword": c.Str(1, 160), "status": c.Enum(statuses...), "arrivalDate": dateSchema()}
	rules := map[string]c.ListFilterRule{}
	for _, f := range fields {
		rules[f.Key] = c.ListFilterRule{Value: values[f.Key], Conditions: f.Conditions}
	}
	return c.ListFilters(rules), fields
}
func table(view string, withSupplement, withCancel bool) ar.Node {
	cols := []object{{"name": "name", "labelKey": "hr:fields.name", "display": "fallback", "emptyKey": "hr:unnamed"}, {"name": "department", "labelKey": "hr:fields.departmentId"}, {"name": "job", "labelKey": "hr:fields.job"}}
	if view == "employees" || view == "exceptions" {
		cols = append(cols, object{"name": "employeeNo", "labelKey": "hr:fields.employeeNo", "display": "mono"}, object{"name": "actualDate", "labelKey": "hr:actualDate"})
	} else {
		cols = append(cols, object{"name": "arrivalDate", "labelKey": "hr:arrivalDate"}, object{"name": "status", "labelKey": "hr:progress", "display": "enumBadge", "prefixKey": "hr:status."})
	}
	if withSupplement && (view == "all" || view == "draft") {
		cols = append(cols, object{"name": "supplement", "labelKey": "hr:supplement.column", "display": "enumBadge", "prefixKey": "hr:supplement.status."})
	}
	cols = append(cols, object{"name": "provision", "labelKey": "hr:access", "display": "enumBadge", "prefixKey": "hr:provision."})
	if view == "exceptions" {
		cols = append(cols, object{"name": "issue", "labelKey": "hr:reason", "display": "enumBadge", "prefixKey": "hr:issue."})
	}
	cols = append(cols, object{"name": "owner", "labelKey": "hr:owner"})
	actions := []object{{"mode": "event", "event": "open", "icon": "eye", "permission": getName, "labelKey": "hr:open"}}
	events := []ar.EventBinding{nav("open", dossierPage, ar.Bind("id", "event.caseNo"))}
	if view == "employees" || view == "exceptions" {
		actions = append(actions, object{"mode": "event", "event": "access", "icon": "users", "permission": provisionGetName, "labelKey": "hr:accountSetup"})
		events = append(events, nav("access", accessPage, ar.Bind("id", "event.caseNo")))
	} else if withCancel {
		actions = append(actions, object{
			"mode": "event", "event": "cancel", "icon": "reject", "permission": cancelName, "labelKey": "hr:cancel",
			"when": ar.Condition("not", ar.Condition("in", ar.Path("record.status"), ar.Literal(`["confirmed","cancelled"]`))),
		})
		events = append(events, ar.EventBinding{Event: "cancel", Action: "setData", Target: cancelSelection,
			Payload: ar.Expression{Kind: "object", Fields: []ar.Mapping{
				ar.Bind("id", "event.caseNo"), ar.Bind("revision", "event.revision"), ar.Bind("name", "event.name"),
			}}})
	}
	panel := region("cases-table", "table-panel", "$cases", object{"keyField": "caseNo", "rowsPath": "items", "columns": cols, "search": false, "rowActions": actions}, events...)
	panel.Layout.Props.ColumnSpan = new(12)
	return panel
}
func metricPanel(source string, items []ar.Node) ar.Node {
	card := region(source+"-metrics", "card", "", object{"className": "metric-strip"})
	card.Layout.Props.ColumnSpan = new(12)
	available := ar.Condition("exists", ar.Path("data."+source))
	card.Layout.Visible = &available
	card.Layout.Children[0].Component.Content = &ar.LayoutSpec{
		ID: source + "-counts", Kind: "grid", Children: items,
		Props: ar.LayoutProps{
			GridColumns: new(24), Gap: "16px 0", Padding: "16px 0",
			Responsive: map[string]ar.LayoutProps{"sm": {Gap: "12px 0", Padding: "12px 0"}},
		},
	}
	return card
}

func metricValue(id, label, path string) ar.Node {
	item := region(id, "metric-value", "", object{"titleKey": "hr:" + label})
	item.Layout.Children[0].Component.Bindings = []ar.Mapping{ar.Bind("value", path)}
	return item
}

func metricStrip(source, idPrefix, labelPrefix string, fields []string, placement ar.LayoutProps) ar.Node {
	items := make([]ar.Node, 0, len(fields))
	for _, field := range fields {
		item := metricValue(idPrefix+field, labelPrefix+field, "data."+source+"."+field)
		item.Layout.Props = placement
		items = append(items, item)
	}
	return metricPanel(source, items)
}

func workbenchMetrics(source, labelPrefix, permission string, views []string, pendingTab bool) ar.Node {
	items := make([]ar.Node, 0, len(views))
	for _, view := range views {
		value := metricValue("metric-"+view, labelPrefix+view, "data."+source+"."+view)
		open := nav("action", "hr."+view)
		if pendingTab && view == "pending" {
			open = ar.EventBinding{Event: "action", Action: "setData", Target: rosterTab, Payload: ar.Literal(`"pending"`)}
		}
		link := region("show-"+view, "button", "", object{"action": object{
			"id": "show-" + view, "labelKey": "hr:viewList", "permission": permission,
			"variant": "ghost", "icon": "chevron-right", "iconOnly": true, "className": "metric-strip-action",
		}}, open)
		link.Layout.Props.Align = "center"
		items = append(items, ar.Node{Type: "layout", Layout: &ar.LayoutSpec{
			ID: "tile-" + view, Kind: "grid", Children: []ar.Node{value, link},
			Props: ar.LayoutProps{
				Columns: "minmax(0, 1fr) 32px", Gap: "0", Padding: "0 8px 0 0", ColumnSpan: new(12),
				Responsive: map[string]ar.LayoutProps{"md": {ColumnSpan: new(8)}, "xl": {ColumnSpan: new(4)}},
			},
		}})
	}
	return metricPanel(source, items)
}

func dossier() ar.Node {
	edit := region(editorKind, editorKind, "$dossier", object{},
		action("options", referenceName, false, "source", "search", "ids"),
		action("jobOptions", catalogName("job", "options"), false, "search", "ids"),
		action("gradeOptions", catalogName("grade", "options"), false, "search", "ids"),
		action("save", saveName, true, "id", "revision", "profile"),
		action("upload", uploadName, true, "id", "revision", "category", "name", "content"),
		action("download", downloadName, false, "id", "fileId"),
		action("inspect", inspectName, true, "id", "revision", "fileId", "verification"),
		action("prepare", prepareName, false, "id", "revision", "fileId"),
		action("extract", extractName, false, "id", "revision", "fileId", "lines"),
		action("review", reviewName, false, "id", "revision", "locale"),
		action("preview", previewName, true, "id", "revision", "applicantDepartmentId"),
		action("submit", submitName, true, "id", "revision", "previewId"),
		action("reschedule", rescheduleName, true, "id", "revision", "arrivalDate", "reason"),
		action("cancel", cancelName, true, "id", "revision", "reason"),
		action("confirm", confirmName, true, "id", "revision", "actualDate"),
		action("provision", provisionName, true, "id", "revision", "verifiedOwnership"),
		ar.EventBinding{Event: "reload", Action: "refresh", Target: "dossier"},
	)
	edit.Layout.Props.ColumnSpan = new(12)
	return edit
}
func RuntimeApplication() ar.ApplicationV2 {
	app := personnelWithSupplement("1.7.0")
	addTemporaryPages(app.Protocol)
	return app
}

func personnelWithSupplement(appVersion string) ar.ApplicationV2 {
	app := personnelWithDeparture(appVersion)
	for _, page := range app.Protocol.Pages {
		if page.ID == dossierPage {
			panel, _ := ar.FindAIComponent(page.Root, editorKind)
			panel.Events = append(panel.Events, action("issueSupplement", issueSupplementName, true, "id", "revision", "supplementToken"))
		}
		if panel, _ := ar.FindAIComponent(page.Root, launchKind); panel != nil {
			panel.Data = "$cases"
			extendEvent(panel, "create", "resume", "supplementToken")
			panel.Events = append(panel.Events,
				action("recognize", recognizeName, false, "name", "content"),
				action("jobOptions", catalogName("job", "options"), false, "search", "ids"),
				action("gradeOptions", catalogName("grade", "options"), false, "search", "ids"))
		}
	}
	return app
}

func personnelWithDeparture(version string) ar.ApplicationV2 {
	app := personnelMenu(version)
	addDepartureRuntime(app.Protocol)
	return app
}

func personnelMenu(version string) ar.ApplicationV2 {
	app := personnelApplication(version)
	addWecomPage(app.Protocol)
	if version != "1.4.1" {
		addStaffCompletion(app.Protocol)
	}
	app.Protocol.Navigation = slices.DeleteFunc(app.Protocol.Navigation, func(item ar.Navigation) bool {
		switch item.PageID {
		case "hr.pending":
			return version != "1.4.1"
		case capacityPage,
			payTypePage, jobPayTypePage, payerPage, payPlanPage, salaryPage,
			performancePage, performanceTemplatePage, reviewsPage,
			servicePage, selfPage:
			return true
		}
		return false
	})
	return app
}

// Keep the published menu available to installations pinned to 1.4.0.
func runtimeApplicationV140() ar.ApplicationV2 {
	return personnelApplication("1.4.0")
}

func personnelApplication(appVersion string) ar.ApplicationV2 {
	app := &ar.ApplicationV3{SchemaVersion: "3.0", ID: "hr", Version: appVersion, Source: "builtin:hr", RuntimeCompatibility: "3.0", LabelKey: "hr:heading", Permission: ar.AuthenticatedPermission, Route: "/hr",
		Navigation: []ar.Navigation{
			{PageID: "hr.dashboard", LabelKey: "hr:roster.dashboard", Icon: "dashboard"},
			{PageID: homePage, LabelKey: "hr:views.all", Icon: "users"},
			{PageID: "hr.staff", LabelKey: "hr:roster.staff", Icon: "users"},
			{PageID: "hr.pending", LabelKey: "hr:roster.pending", Icon: "file-text"},
			{PageID: agreementPage, LabelKey: "hr:agreement.heading", Icon: "file-text"},
			{PageID: jobPage, LabelKey: "hr:catalog.job", Icon: "users"},
			{PageID: gradePage, LabelKey: "hr:catalog.grade", Icon: "users"},
			{PageID: capacityPage, LabelKey: "hr:capacity.title", Icon: "dashboard"},
			{PageID: reportPage, LabelKey: "hr:report.title", Icon: "file-text"},
			{PageID: payTypePage, LabelKey: "hr:paytype.title", Icon: "users"},
			{PageID: jobPayTypePage, LabelKey: "hr:paytype.defaults", Icon: "file-text"},
			{PageID: payerPage, LabelKey: "hr:payer.title", Icon: "file-text"},
			{PageID: payPlanPage, LabelKey: "hr:payplan.title", Icon: "file-text"},
			{PageID: salaryPage, LabelKey: "hr:salary.title", Icon: "users"},
			{PageID: performancePage, LabelKey: "hr:performance.indicators", Icon: "dashboard"},
			{PageID: performanceTemplatePage, LabelKey: "hr:performance.templates", Icon: "file-text"},
			{PageID: reminderPage, LabelKey: "hr:reminders.title", Icon: "dashboard"},
			{PageID: servicePage, LabelKey: "hr:selfService.desk", Icon: "file-text"},
			{PageID: selfPage, LabelKey: "hr:selfService.title", Icon: "users"},
			{PageID: reviewsPage, LabelKey: "hr:staff.reviews", Icon: "file-text"},
		}}
	_, filters := listFilters()
	for _, view := range []string{"all", "today", "overdue", "draft", "approval", "ready", "exceptions", "employees", "returned", "cancelled"} {
		id, route := "hr."+view, "/hr/"+view
		body := []ar.Node{}
		commands := []ar.Node{}
		if view == "all" {
			id, route = homePage, "/hr"
			body = append(body, workbenchMetrics("cases", "views.", listName,
				[]string{"today", "overdue", "draft", "approval", "ready", "exceptions"}, false))
			commands = append(commands, rosterLink("dashboard"), goTo("roster", "views.employees", "hr.employees", listName), goTo("returns", "views.returned", "hr.returned", listName), goTo("closed", "views.cancelled", "hr.cancelled", listName))
		} else {
			commands = append(commands, goTo("back", "views.all", homePage, listName))
		}
		commands = append(commands, region(launchKind, launchKind, "", object{}, action("create", createName, true, "profile"), action("template", templateName, true, "hrManagerId"), action("options", referenceName, false, "source", "search", "ids"), nav("open", dossierPage, ar.Bind("id", "event.id")), ar.EventBinding{Event: "reload", Action: "refresh", Target: "cases"}))
		current := appVersion == "1.6.1" || appVersion == "1.7.0"
		withCancel := current && view != "employees" && view != "exceptions" && view != "cancelled"
		source := ar.Ref(listName)
		if withCancel {
			source.Version = listRevisionVersion
		}
		app.Providers = append(app.Providers, ar.Provider{ID: id, Capability: source, KeyField: "caseNo", Pagination: "none", Input: []ar.Mapping{ar.Const("view", strconv.Quote(view))}, Filters: filters})
		cases := table(view, current || appVersion == "1.6.0", withCancel)
		list := page(id, route, "views."+view, listName, "cases", commands, append(body, cases))
		if current {
			launch, _ := ar.FindAIComponent(list.Root, launchKind)
			launch.Props["listFilters"] = false
			if withCancel {
				list.Root.Layout.Data = append(list.Root.Layout.Data, ar.DataSpec{ID: cancelSelection})
				launch.Events = append(launch.Events, action("cancel", cancelName, true, "id", "revision", "reason"),
					ar.EventBinding{Event: "dismiss", Action: "setData", Target: cancelSelection})
			}
		}
		app.Pages = append(app.Pages, list)
	}
	app.Providers = append(app.Providers, ar.Provider{ID: dossierPage, Capability: ar.Ref(getName), KeyField: "id", Pagination: "none", Input: []ar.Mapping{ar.Bind("id", "route.id")}})
	app.Pages = append(app.Pages, page(dossierPage, "/hr/onboarding/:id", "dossier", getName, "dossier", []ar.Node{goTo("back", "views.all", homePage, listName)}, []ar.Node{dossier()}))
	access := region(accessKind, accessKind, "$employee", object{}, action("provision", provisionName, true, "id", "revision", "verifiedOwnership"), ar.EventBinding{Event: "reload", Action: "refresh", Target: "employee"})
	access.Layout.Props.ColumnSpan = new(12)
	app.Providers = append(app.Providers, ar.Provider{ID: accessPage, Capability: ar.Ref(provisionGetName), KeyField: "id", Pagination: "none", Input: []ar.Mapping{ar.Bind("id", "route.id")}})
	app.Pages = append(app.Pages, page(accessPage, "/hr/access/:id", "accountSetup", provisionGetName, "employee", []ar.Node{goTo("back", "views.exceptions", "hr.exceptions", listName), goTo("employees", "views.employees", "hr.employees", listName)}, []ar.Node{access}))
	addRosterPages(app)
	addStaffPages(app)
	addSelfPages(app)
	addAgreementPages(app)
	addReminderPages(app)
	addCatalogPages(app)
	addCapacityPage(app)
	addReportPage(app)
	addPerformancePages(app)
	addPayTypePages(app)
	addPayerPages(app)
	addPayPlanPages(app)
	addSalaryPages(app)
	return ar.ApplicationV2{Protocol: app, SchemaVersion: app.SchemaVersion, ID: app.ID, Version: app.Version, MetadataVersion: "1", Source: app.Source, RuntimeCompatibility: app.RuntimeCompatibility, LabelKey: app.LabelKey, Permission: app.Permission, Route: app.Route}
}
