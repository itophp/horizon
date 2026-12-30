package attendance

import ar "horizon/foundation/kernel/applicationruntime"

func dayTab(own bool) attendanceTab {
	t, read := attendanceTab{id: "staff", permission: "attendance.day.list"}, "day.list"
	cols := []string{"date", "displayName", "department"}
	if own {
		t.id, t.permission, read = "calendar", ar.AuthenticatedPermission, "day.mine"
		cols = []string{"date"}
	}
	t.read("days", dateProvider(read, !own))
	t.local("selectedDay")
	cols = append(cols, "issue", "punches", "actual", "leave", "outing", "corrections", "extra", "ruleName")
	days := resultTable(true, cols...)
	linkColumn(days, "date")
	if !own {
		action := editDialog(days, "leave.shorten", "shortenLeave", []ar.FieldV2{contextField("displayName"), contextField("date"), contextField("leave"), runtimeField("endTime", "time", true)},
			ar.Bind("employeeId", "record.employeeId"), ar.Bind("date", "record.date"), ar.Bind("basis", "record.leaveBasis"))
		action["when"] = ar.Condition("eq", ar.Path("record.returnable"), ar.Literal("true"))
		days["rowActions"] = []object{action}
	}
	fields := []string{"displayName", "payType", "ruleName", "issue", "punches", "workIntervals", "actual", "normal", "extra", "leave", "outing", "corrections"}
	fields = append(fields, "lateDuration", "earlyDuration", "reviewHours", "offset", "usedExtra")
	t.body = []ar.Node{
		runtimeBlock("days", "table-panel", "$_days", days, showRow("selectedDay")),
		resultDialog("selectedDay", "dayDetail", resultDetails("selectedDay", "date", fields...)),
	}
	return t
}

func reportTab(own bool) attendanceTab {
	t, read, feedback := attendanceTab{id: "review", permission: "attendance.report.list"}, "report.list", "feedback.list"
	if own {
		t.id, t.permission, read, feedback = "report", ar.AuthenticatedPermission, "report.mine", "feedback.mine"
	}
	t.local("selectedOffset")
	result := t.read("report", runtimeProvider(read, ar.Bind("month", "query.month")))
	result.Transform = ar.Expression{Kind: "object", Fields: []ar.Mapping{
		ar.Bind("month", "data.month"), ar.Bind("latestMonth", "data.latestMonth"), ar.Bind("items", "data.items"),
	}}
	t.body = append(t.body, runtimeBlock("month", "hr-workforce-month", "$_report", object{}))
	for _, pay := range []string{"monthly", "hourly", "pending"} {
		result.Transform.Fields = append(result.Transform.Fields, ar.Mapping{Target: pay, Value: ar.Condition("filter", ar.Path("data.items"), recordIs("payType", pay))})
		cols := []string{"displayName", "department"}
		if own {
			cols = []string{"month"}
		}
		cols = append(cols, "confirmation", "hours")
		if pay == "monthly" {
			cols = append(cols, "days", "target", "saturdays", "billable")
		}
		cols = append(cols, "normal", "extra", "leave", "balances", "personal", "offset", "net", "remaining", "fullAttendance", "difference", "ruleName")
		props := resultTable(false, cols...)
		props["rowsPath"] = pay
		tableTitle(props, "payType."+pay)
		linkColumn(props, "offset")
		events := []ar.EventBinding{showRow("selectedOffset")}
		if own {
			ask := runtimeForm("feedback.create", "ask", "access", []ar.FieldV2{contextField("month"), runtimeField("date", "date", true), runtimeField("reason", "textarea", true)}, ar.Bind("basis", "record.basis"))
			feedbackAction := addDialog(props, "access", "ask", ar.AuthenticatedPermission, ask)
			feedbackAction["icon"] = "file-text"
			confirm := rowEvent("confirm", "confirmReport", ar.AuthenticatedPermission, "check")
			confirm["when"] = ar.Condition("in", ar.Path("record.confirmation"), ar.Literal(`["pending","changed"]`))
			feedbackAction["when"] = ar.Condition("not", recordIs("confirmation", "closed"))
			props["rowActions"] = []object{confirm, feedbackAction}
			events = append(events, invokeEvent("confirm", "report.confirm", "month", "basis"))
		} else {
			props["search"], props["searchFields"], props["searchParam"] = true, []string{"displayName", "employeeNo", "department"}, "staff"
		}
		panel := runtimeBlock(pay+"-results", "table-panel", "$_report", props, events...)
		show := ar.Condition("count", ar.Path("data._report."+pay))
		if pay == "monthly" {
			// The first table owns the provider loading and retry states until results arrive.
			show = ar.Condition("or", ar.Condition("not", ar.Condition("exists", ar.Path("data._report.items"))), show)
		}
		t.body = append(t.body, visibleBlock(panel, show))
	}
	empty := runtimeBlock("empty-report", "text", "", object{"textKey": "attendance:noResults"})
	t.body = append(t.body,
		visibleBlock(empty, ar.Condition("and", ar.Condition("exists", ar.Path("data._report.items")), ar.Condition("not", ar.Condition("count", ar.Path("data._report.items"))))),
		resultDialog("selectedOffset", "offsetDetail", resultDetails("selectedOffset", "month", "displayName", "payType", "ruleName", "personal", "target", "saturdays", "extra", "offset", "net", "remaining", "difference")),
	)
	feedbackRead := dateProvider(feedback, !own)
	feedbackRead.Input = []ar.Mapping{ar.Bind("page", "query.feedbackPage"), ar.Bind("pageSize", "query.feedbackSize")}
	t.read("feedback", feedbackRead)
	cols := []string{"date", "reason", "reply"}
	if !own {
		cols = append([]string{"displayName"}, cols...)
	}
	questions := resultTable(true, cols...)
	questions["pageParam"], questions["pageSizeParam"] = "feedbackPage", "feedbackSize"
	tableTitle(questions, "sections.feedback")
	if !own {
		reply := editDialog(questions, "feedback.reply", "reply", []ar.FieldV2{contextField("displayName"), contextField("date"), contextField("reason"), runtimeField("reply", "textarea", true)},
			ar.Bind("id", "record.id"), ar.Bind("revision", "record.revision"))
		questions["rowActions"] = []object{reply}
	}
	responses := runtimeBlock("feedback", "table-panel", "$_feedback", questions)
	if !own {
		responses = visibleBlock(responses, hasGrant("attendance.feedback.list"))
	}
	t.body = append(t.body, responses)
	return t
}
