package attendance

import (
	"strconv"

	ar "horizon/foundation/kernel/applicationruntime"
)

func addPersonalPages(app *ar.ApplicationV3) {
	reminders := tableProps(false, "date", "punches", "issue")
	reminders["rowsPath"], reminders["listFilters"] = "reminders", false
	reminders["panelHeading"], reminders["totalKey"] = object{"titleKey": "attendance:reminders", "icon": "file-text"}, "attendance:rowCount"
	inbox := runtimeBlock("reminders", "table-panel", "$rows", reminders)
	count := ar.Condition("count", ar.Path("data.rows.reminders"))
	inbox.Layout.Visible = &count
	empty := runtimeBlock("empty-inbox", "text", "", object{"textKey": "attendance:emptyInbox"})
	noReminders := ar.Condition("and", ar.Condition("exists", ar.Path("data.rows.reminders")), ar.Condition("not", count))
	empty.Layout.Visible = &noReminders
	self := tableProps(true, "date", "payType", "punches", "holiday", "issue", "remind")
	runtimePage(app, "self", "", "users", dateProvider("self.list", false),
		[]object{{"labelKey": "attendance:pages.requests", "href": "/attendance/requests"}},
		inbox, empty, runtimeBlock("days", "table-panel", "$rows", self))

	requests := tableProps(false, "date", "kind", "period", "exempt", "time", "direction", "reason", "route", "stage")
	correction := ar.Condition("eq", ar.Path("form.kind"), ar.Literal(`"correction"`))
	direction, clock := choiceField("direction", "direction", "in", "out"), runtimeField("time", "time", true)
	direction.VisibleWhen, clock.VisibleWhen = correction, correction
	exempt := runtimeField("exempt", "boolean", false)
	exempt.VisibleWhen = ar.Condition("in", ar.Path("form.kind"), ar.Literal(`["leave","field","travel"]`))
	preview := createDialog(requests, "request.preview", "previewRequest",
		choiceField("kind", "kind", "leave", "correction", "field", "overtime", "travel"),
		runtimeField("date", "date", true), choiceField("period", "period", "am", "pm", "full"), direction, clock, exempt, runtimeField("reason", "textarea", true))
	summary := []ar.FieldV2{contextField("date"), choiceField("kind", "kind", "leave", "correction", "field", "overtime", "travel"),
		choiceField("period", "period", "am", "pm", "full"), runtimeField("exempt", "boolean", false),
		choiceField("direction", "direction", "in", "out", "unknown"), contextField("time"), runtimeField("reason", "textarea", false), contextField("route")}
	for i := range summary {
		summary[i].ReadOnly = true
	}
	submit := editDialog(requests, "request.submit", "submit", summary, ar.Bind("id", "record.id"),
		ar.Bind("revision", "record.revision"), ar.Bind("previewId", "record.previewId"))
	submit["permission"], submit["when"] = ar.AuthenticatedPermission, recordIs("stage", "preview")
	requests["rowActions"] = []object{
		submit,
		{"mode": "event", "event": "sync", "labelKey": "attendance:actions.refresh", "icon": "refresh-cw", "permission": ar.AuthenticatedPermission, "when": ar.Condition("in", ar.Path("record.stage"), ar.Literal(`["submitted","approved"]`))},
	}
	// Table actions normalize id to a number. The request contract uses the decimal string.
	refresh := invokeEvent("sync", "request.sync", "revision")
	refresh.Payload.Fields = append(refresh.Payload.Fields, ar.Mapping{Target: "id", Value: ar.Condition("concat", ar.Path("event.id"))})
	runtimePage(app, "requests", "/requests", "file-text", runtimeProvider("request.list"), []object{preview},
		runtimeBlock("requests", "table-panel", "$rows", requests, refresh))
	addPeriodPage(app, true)
}

func addIntakePages(app *ar.ApplicationV3) {
	records := tableProps(true, "date", "displayName", "time", "source", "direction")
	runtimePage(app, "records", "/records", "file-text", dateProvider("records.list", true), nil,
		runtimeBlock("punches", "table-panel", "$rows", records))

	for _, source := range []string{"device", "wecom"} {
		batches := tableProps(false, "id", "source", "status", "from", "until", "devices", "total", "matched", "duplicates", "conflicts", "errors", "createdAt")
		batches["rowActions"] = []object{{"mode": "event", "event": "open", "icon": "eye", "permission": "attendance.batch.get", "labelKey": "attendance:pages.batch"}}
		from, until := runtimeField("from", "date", true), runtimeField("until", "date", true)
		var buttons []object
		if source == "device" {
			buttons = []object{
				{"href": "/attendance/wecom", "labelKey": "attendance:pages.wecom", "permission": "attendance.wecom.sync"},
				createDialog(batches, "device.preview", "previewDevice", from, until, runtimeField("devices", "string", true), runtimeField("csv", "textarea", true)),
			}
		} else {
			buttons = []object{
				{"href": "/attendance/device", "labelKey": "attendance:pages.device", "permission": "attendance.batch.list"},
				createDialog(batches, "wecom.sync", "syncWecom", from, until),
			}
		}
		open := ar.EventBinding{Event: "open", Action: "navigate", Target: "attendance.batch", Payload: ar.Expression{Kind: "object", Fields: []ar.Mapping{ar.Bind("id", "event.id")}}}
		runtimePage(app, source, "/"+source, "file-text", runtimeProvider("batch.list", ar.Const("source", strconv.Quote(source))), buttons, runtimeBlock("batches", "table-panel", "$rows", batches, open))
	}
	detail := object{
		"titleField": "id", "statusField": "status", "statusValuePrefix": "attendance:status.",
		"sections": []object{{"fields": []object{
			{"name": "source", "labelKey": "attendance:fields.source", "display": "enumBadge", "valueLabelPrefix": "attendance:source."},
			{"name": "from", "labelKey": "attendance:fields.from"}, {"name": "until", "labelKey": "attendance:fields.until"},
			{"name": "devices", "labelKey": "attendance:fields.devices"}, {"name": "total", "labelKey": "attendance:fields.total"},
			{"name": "matched", "labelKey": "attendance:fields.matched"}, {"name": "duplicates", "labelKey": "attendance:fields.duplicates"},
			{"name": "conflicts", "labelKey": "attendance:fields.conflicts"}, {"name": "errors", "labelKey": "attendance:fields.errors"},
		}}},
	}
	commit := editDialog(detail, "device.commit", "commit",
		[]ar.FieldV2{contextField("id"), contextField("devices"), contextField("from"), contextField("until"), contextField("matched")},
		ar.Bind("batchId", "record.id"))
	commit["mode"], commit["dialog"] = "dialog", "edit"
	commit["when"] = ar.Condition("and", recordIs("status", "preview"), recordIs("source", "device"),
		ar.Condition("eq", ar.Path("record.errors"), ar.Literal("0")), ar.Condition("eq", ar.Path("record.conflicts"), ar.Literal("0")))
	detail["actions"] = []object{commit}
	lines := tableProps(false, "line", "employeeNo", "deviceId", "personNo", "punchedAt", "direction", "sourceNo", "sourceType", "status", "issue")
	lines["keyField"] = "line"
	runtimePage(app, "batch", "/batches/:id", "", runtimeProvider("batch.get", ar.Bind("id", "route.id")),
		[]object{
			{"href": "/attendance/device", "labelKey": "attendance:pages.device", "permission": "attendance.batch.list"},
			{"href": "/attendance/wecom", "labelKey": "attendance:pages.wecom", "permission": "attendance.batch.list"},
		},
		runtimeBlock("batch", "detail-panel", "$rows", detail), runtimeBlock("entries", "table-panel", "$rows", lines))
}

func addReviewPage(app *ar.ApplicationV3, kind string) {
	cols := []string{"date", "displayName", "ready", "punches", "holiday", "issue"}
	confirm := []ar.FieldV2{contextField("displayName"), contextField("employeeNo"), contextField("date"), contextField("punches")}
	if kind == "monthly" {
		cols = append(cols, "attendance", "holidayWork")
		confirm = append(confirm, choiceField("attendance", "period", "none", "am", "pm", "full"), choiceField("holidayWork", "period", "none", "am", "pm", "full"))
	} else {
		cols = append(cols, "minutes", "holidayMinutes")
		confirm = append(confirm, runtimeField("minutes", "integer", true), runtimeField("holidayMinutes", "integer", true))
	}
	confirm = append(confirm, runtimeField("reason", "textarea", true))
	days := tableProps(true, append(cols, "reason", "revision")...)
	coverage := createDialog(days, "coverage.confirm", "coverage", runtimeField("date", "date", true), runtimeField("reason", "textarea", true))
	action := editDialog(days, kind+".confirm", kind, confirm, ar.Bind("employeeId", "record.employeeId"), ar.Bind("date", "record.date"),
		ar.Bind("revision", "record.revision"), ar.Bind("basis", "record.basis"))
	action["when"] = ar.Condition("eq", ar.Path("record.ready"), ar.Literal("true"))
	days["rowActions"] = []object{action}
	runtimePage(app, kind, "/"+kind, "users", dateProvider(kind+".list", true), []object{coverage}, runtimeBlock("days", "table-panel", "$rows", days))
}

func addPeriodPage(app *ar.ApplicationV3, personal bool) {
	name, provider := "period", "period.list"
	if personal {
		name, provider = "mine", "period.mine"
	}
	body := []ar.Node{runtimeBlock("month", "hr-workforce-month", "$rows", object{})}
	if !personal {
		result := object{
			"titleField": "month", "statusField": "state", "statusValuePrefix": "attendance:state.",
			"sections": []object{{"fields": []object{{"name": "version", "labelKey": "attendance:fields.version"}}}},
		}
		closeAction := editDialog(result, "period.close", "close", []ar.FieldV2{contextField("month"), contextField("version")},
			ar.Bind("month", "record.month"), ar.Bind("version", "record.version"))
		closeAction["mode"], closeAction["dialog"], closeAction["when"] = "dialog", "edit", recordIs("state", "calculated")
		result["actions"] = []object{
			{"mode": "event", "event": "calculate", "labelKey": "attendance:actions.calculate", "permission": "attendance.period.calculate", "when": ar.Condition("not", recordIs("state", "closed"))},
			closeAction,
		}
		body = append(body, runtimeBlock("summary", "detail-panel", "$rows", result, invokeEvent("calculate", "period.calculate", "month")))
	}
	// Both views use a single monthly snapshot. Keep the hourly and salaried
	// units separate, including when one employee changes pay type mid-month.
	transform := ar.Expression{Kind: "object", Fields: []ar.Mapping{
		ar.Bind("month", "data.month"), ar.Bind("latestMonth", "data.latestMonth"),
		ar.Bind("state", "data.state"), ar.Bind("version", "data.version"), ar.Bind("items", "data.items"),
	}}
	for _, pay := range []string{"monthly", "hourly", "pending"} {
		cols := []string{"displayName", "department"}
		switch pay {
		case "monthly":
			cols = append(cols, "days", "saturdays", "target", "delta", "holidayDays")
		case "hourly":
			cols = append(cols, "hours", "holidayHours")
		}
		if !personal {
			cols = append(cols, "pending", "state")
		}
		transform.Fields = append(transform.Fields, ar.Mapping{Target: pay, Value: ar.Condition("filter", ar.Path("data.items"), recordIs("payType", pay))})
		table := tableProps(false, cols...)
		table["rowsPath"], table["totalKey"] = pay, "attendance:rowCount"
		table["panelHeading"] = object{"titleKey": "attendance:payType." + pay, "icon": "users"}
		panel := runtimeBlock(pay+"-results", "table-panel", "$rows", table)
		nonEmpty := ar.Condition("count", ar.Path("data.rows."+pay))
		panel.Layout.Visible = &nonEmpty
		body = append(body, panel)
	}
	empty := runtimeBlock("no-results", "text", "", object{"textKey": "attendance:noResults"})
	noRows := ar.Condition("not", ar.Condition("count", ar.Path("data.rows.items")))
	empty.Layout.Visible = &noRows
	root := runtimePage(app, name, "/"+name, "dashboard", runtimeProvider(provider, ar.Bind("month", "query.month")), nil, append(body, empty)...)
	root.Data[0].Transform = transform
}

func addPolicyPages(app *ar.ApplicationV3) {
	calendar := tableProps(true, "date", "label", "period", "revision")
	date, label := runtimeField("date", "date", true), runtimeField("label", "string", true)
	create := createDialog(calendar, "calendar.save", "addHoliday", date, label, choiceField("period", "period", "full", "am", "pm"))
	calendar["rowActions"] = []object{editDialog(calendar, "calendar.save", "editHoliday",
		[]ar.FieldV2{contextField("date"), label, choiceField("period", "period", "full", "am", "pm", "none")},
		ar.Bind("date", "record.date"), ar.Bind("revision", "record.revision"))}
	runtimePage(app, "calendar", "/calendar", "file-text", dateProvider("calendar.list", false), []object{create}, runtimeBlock("calendar", "table-panel", "$rows", calendar))

	for _, kind := range []string{"monthly", "hourly"} {
		name := kind + "Rule"
		cols := []string{"effectiveDate"}
		form := []ar.FieldV2{runtimeField("effectiveDate", "date", true)}
		if kind == "monthly" {
			cols = append(cols, "splitTime")
			form = append(form, runtimeField("splitTime", "time", true))
		}
		table := tableProps(false, append(cols, "description", "revision")...)
		createRule := createDialog(table, "rule."+kind+"Save", name, append(form, runtimeField("description", "textarea", true))...)
		runtimePage(app, name, "/rules/"+kind, "file-text", runtimeProvider("rule."+kind+"List"), []object{createRule}, runtimeBlock("rules", "table-panel", "$rows", table))
	}
}
