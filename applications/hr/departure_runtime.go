package hr

import (
	"slices"
	"strconv"

	ar "horizon/foundation/kernel/applicationruntime"
)

const departurePage = "hr.departure"
const departureDetail = "hr.departureDetail"

func addDepartureRuntime(app *ar.ApplicationV3) {
	pos := slices.IndexFunc(app.Navigation, func(n ar.Navigation) bool { return n.PageID == wecomPage })
	app.Navigation = slices.Insert(app.Navigation, pos+1, ar.Navigation{PageID: departurePage, LabelKey: "hr:roster.departure", Icon: "file-text"})
	var detail []ar.EventBinding
	for i := range app.Pages {
		p := &app.Pages[i]
		switch p.ID {
		case departurePage:
			tabs := region("departure-tabs", "tabs", "$"+rosterTab, object{"labelKey": "hr:roster.departure", "variant": "line", "options": []object{}}, ar.EventBinding{Event: "change", Action: "setData", Target: rosterTab})
			tabs.Layout.Props.ColumnSpan = new(12)
			tab := tabs.Layout.Children[0].Component
			tab.Content = &ar.LayoutSpec{ID: "departure-panels", Kind: "grid", Props: ar.LayoutProps{Columns: "minmax(0, 1fr)", Gap: "0"}}
			p.Root.Layout.Children = []ar.Node{p.Root.Layout.Children[0], tabs}
			p.Root.Layout.Data = []ar.DataSpec{{ID: rosterTab, Initial: "application"}}
			addDepartureTab(app, p, tab, "application", "departure")
			addDepartureTab(app, p, tab, "settlement", "departureSettlement")
			addDepartureTab(app, p, tab, "confirm", "departureConfirm")
		case "hr.dashboard":
			tab, _ := ar.FindAIComponent(p.Root, "roster-tabs")
			addDepartureTab(app, p, tab, "waiting", "departureWaiting")
			addDepartureTab(app, p, tab, "due", "departureDue")
			addDepartureTab(app, p, tab, "exceptions", "departureExceptions")
		case selfPage:
			panel, _ := ar.FindAIComponent(p.Root, selfKind)
			extendEvent(panel, "request", "lastWorkingDay")
		case staffPage:
			panel, _ := ar.FindAIComponent(p.Root, lifecycleKind)
			extendEvent(panel, "request", "lastWorkingDay")
			extendEvent(panel, "apply", "wecomTarget", "mailboxChecked")
			extendEvent(panel, "task", "ownerId", "successorId", "dueDate")
			panel.Events = append(panel.Events,
				action("settlementGet", settlementGetName, false, "id"),
				action("settlementSave", settlementSaveName, true, "id", "revision", "submit", "basis", "start", "cutoff", "differenceReason", "attendance", "days", "minutes", "fullDays", "note", "lines"),
				action("settlementReview", settlementReviewName, true, "id", "revision", "approve", "note"),
				action("settlementPay", settlementPayName, true, "id", "revision", "day", "amount", "reference"),
				action("settlementAdjust", settlementAdjustName, true, "id", "revision", "kind", "day", "amount", "reference", "note"),
				action("departureRemove", removeMemberName, true, "id", "revision", "wecomTarget", "mailboxChecked"),
				action("departureReconcile", reconcileMemberName, true, "id", "revision", "decision", "note"))
			for _, ev := range panel.Events {
				switch ev.Event {
				case "plan", "request", "template", "complete", "dossier", "jobOptions", "gradeOptions":
					continue
				}
				detail = append(detail, ev)
			}
		}
	}
	app.Providers = append(app.Providers, ar.Provider{ID: departureDetail, Capability: ar.Ref(staffGetName), KeyField: "id", Pagination: "none", Input: []ar.Mapping{ar.Bind("id", "route.id"), ar.Bind("changeId", "route.changeId")}})
	panel := region(lifecycleKind, lifecycleKind, "$staff", object{}, detail...)
	panel.Layout.Props.ColumnSpan = new(12)
	app.Pages = append(app.Pages, page(departureDetail, "/hr/departure/:id/:changeId", "roster.departure", staffGetName, "staff", []ar.Node{rosterLink("departure")}, []ar.Node{panel}))
}

func extendEvent(panel *ar.ComponentSpec, name string, keys ...string) {
	for i, event := range panel.Events {
		if event.Event == name {
			for _, key := range keys {
				panel.Events[i].Payload.Fields = append(panel.Events[i].Payload.Fields, ar.Bind(key, "event."+key))
			}
			return
		}
	}
}

func addDepartureTab(app *ar.ApplicationV3, p *ar.PageV3, tabs *ar.ComponentSpec, label, view string) {
	_, all := departureFilters()
	var filters []ar.ListFilterField
	for _, f := range all {
		switch f.Key {
		case "keyword", "department", "effectiveDate", "status", "settlementStage", "wecomState":
			filters = append(filters, f)
		}
	}
	id := "hr." + view
	pageKey, sizeKey := view+"Page", view+"Size"
	provider := ar.Provider{ID: id, Capability: ar.Ref(rosterName), KeyField: "id", Pagination: "server", PageSize: rosterPageSize, Filters: filters,
		Input: []ar.Mapping{ar.Const("view", strconv.Quote(view)), ar.Bind("page", "query."+pageKey), ar.Bind("pageSize", "query."+sizeKey)}}
	if view == "departure" {
		idx := slices.IndexFunc(app.Providers, func(p ar.Provider) bool { return p.ID == id })
		app.Providers[idx] = provider
	} else {
		app.Providers = append(app.Providers, provider)
	}
	active := ar.Condition("eq", ar.Path("data."+rosterTab), ar.Literal(strconv.Quote(label)))
	p.Root.Layout.Data = append(p.Root.Layout.Data, ar.DataSpec{ID: view, Provider: id, EnabledWhen: &active})
	tabs.Props["options"] = append(tabs.Props["options"].([]object), object{"value": label, "labelKey": "hr:departure." + label})
	row := rosterTable("departure", false)
	row.Layout.ID = view + "-table-layout"
	table := row.Layout.Children[0].Component
	table.ID, table.Data = view+"-table", "$"+view
	table.Props["pageParam"], table.Props["pageSizeParam"] = pageKey, sizeKey
	table.Events = []ar.EventBinding{nav("open", departureDetail, ar.Bind("id", "event.employeeId"), ar.Bind("changeId", "event.changeId"))}
	columns := table.Props["columns"].([]object)
	table.Props["columns"] = append(columns[:3:3],
		object{"name": "lastWorkingDay", "labelKey": "hr:departure.lastWorkingDay", "display": "fallback", "emptyKey": "hr:roster.empty"},
		object{"name": "effectiveDate", "labelKey": "hr:roster.effective", "display": "date"},
		object{"name": "step", "labelKey": "hr:roster.progress", "display": "enumBadge", "prefixKey": "hr:roster.steps."},
		object{"name": "settlementStage", "labelKey": "hr:departure.settlementStage", "display": "enumBadge", "prefixKey": "hr:departure.settlementStages."},
		object{"name": "wecomState", "labelKey": "hr:departure.wecomState", "display": "enumBadge", "prefixKey": "hr:departure.wecomStates."},
		object{"name": "openTasks", "labelKey": "hr:roster.tasks"})
	panel := region(view+"-panel", "layout-tab-panel", "", object{"tab": label})
	panel.Layout.Children[0].Component.Content = &ar.LayoutSpec{ID: view + "-content", Kind: "grid", Props: ar.LayoutProps{GridColumns: new(12)}, Children: []ar.Node{row}}
	tabs.Content.Children = append(tabs.Content.Children, panel)
}
