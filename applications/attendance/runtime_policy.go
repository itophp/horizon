package attendance

import ar "horizon/foundation/kernel/applicationruntime"

func viewSwitch(id, label, permission, target string, on bool) ar.Node {
	value := ar.Literal("false")
	if on {
		value = ar.Literal("true")
	}
	return runtimeBlock(id, "button", "", object{"action": object{
		"id": id, "labelKey": "attendance:actions." + label, "permission": permission, "variant": "outline", "icon": "arrow-right",
	}}, ar.EventBinding{Event: "action", Action: "setData", Target: "_" + target, Payload: value})
}

func policyTab() attendanceTab {
	t := attendanceTab{id: "rules", permission: "attendance.policy.list"}
	t.local("calendarView")
	calendar := ar.Condition("eq", ar.Path("data._calendarView"), ar.Literal("true"))
	rules := ar.Condition("not", calendar)
	t.read("policies", runtimeProvider("policy.list"), rules)
	picker := ar.Condition("and", rules, ar.Condition("in", ar.Path("query.dialog"), ar.Literal(`["create","edit"]`)))
	for _, key := range []string{"people", "departments", "jobs"} {
		provider := runtimeProvider("policy."+key, ar.Bind("keyword", "query.directory"), ar.Const("pageSize", "200"))
		provider.LabelField = "name"
		t.read(key, provider, picker)
	}
	groups := runtimeProvider("wecom.ruleGroups")
	groups.KeyField, groups.LabelField = "groupId", "name"
	t.read("groups", groups, picker)
	t.read("holidays", dateProvider("calendar.entries", false), calendar)
	t.local("selectedRule")
	policies := resultTable(false, "name", "payType", "scopeName", "effectiveDate", "mode", "weekend", "windows", "outingDays", "revision", "disabled")
	tableTitle(policies, "rules")
	linkColumn(policies, "name")
	// A directory search limits the three reference choices before opening the editor.
	policies["search"], policies["searchParam"] = true, "directory"
	addPolicyForms(policies)

	t.body = []ar.Node{
		visibleBlock(viewSwitch("calendar-link", "showCalendar", "attendance.calendar.entries", "calendarView", true), rules),
		visibleBlock(viewSwitch("policy-link", "showRules", t.permission, "calendarView", false), calendar),
		visibleBlock(runtimeBlock("policies", "table-panel", "$_policies", policies, showRow("selectedRule")), rules),
		resultDialog("selectedRule", "ruleDetail", resultDetails("selectedRule", "name", "scopeName", "effectiveDate", "payType", "mode", "standardMinutes", "windows", "breaks", "weekend", "outingDays", "overtimeStart", "correctionDays", "correctionLimit", "extraCorrectionDays", "extraCorrectionLimit", "revision")),
		visibleBlock(runtimeBlock("calendar", "table-panel", "$_holidays", workCalendarTable()), calendar),
	}
	return t
}

func workCalendarTable() object {
	holidays := resultTable(true, "date", "label", "period", "revision")
	tableTitle(holidays, "sections.holidays")
	label := runtimeField("label", "string", true)
	label.LabelKey = "attendance:fields.calendarLabel"
	tableCreate(holidays, "calendar.revise", "addHolidayV2", runtimeField("date", "date", true), label, choiceField("period", "period", "full", "am", "pm", "makeup"))
	holidays["rowActions"] = []object{editDialog(holidays, "calendar.revise", "editHolidayV2",
		[]ar.FieldV2{contextField("date"), label, choiceField("period", "period", "full", "am", "pm", "makeup", "none")},
		ar.Bind("date", "record.date"), ar.Bind("revision", "record.revision"))}
	return holidays
}

func addPolicyForms(props object) {
	var fields []ar.FieldV2
	addGroup := func(group string, items ...ar.FieldV2) {
		for _, item := range items {
			item.Group = group
			fields = append(fields, item)
		}
	}
	reference := func(key, ref string) ar.FieldV2 {
		f := runtimeField(key, "reference", false)
		f.Reference = "attendance.rules." + ref
		return f
	}
	addGroup("scope", runtimeField("name", "string", true), choiceField("payType", "payType", "monthly", "hourly"),
		runtimeField("effectiveDate", "date", true), reference("employeeId", "people"), reference("departmentId", "departments"),
		reference("jobId", "jobs"), reference("wecomGroupId", "groups"))
	paid := runtimeField("paidOvertime", "boolean", false)
	paid.VisibleWhen = matches("form.payType", "monthly")
	separate := runtimeField("mandatoryPay", "boolean", false)
	separate.VisibleWhen = ar.Condition("and", matches("form.payType", "monthly"), ar.Condition("eq", ar.Path("form.paidOvertime"), ar.Literal("true")))
	addGroup("time", choiceField("mode", "mode", "fixed", "free"), runtimeField("standardMinutes", "integer", true),
		choiceField("weekend", "weekend", "double", "alternating"), runtimeField("windows", "string", false),
		runtimeField("breaks", "string", false), runtimeField("freeCount", "integer", false), runtimeField("gapMinutes", "integer", false),
		runtimeField("flexibleUntil", "time", false), runtimeField("overtimeStart", "time", true), runtimeField("overtimeAfter", "integer", false), paid, separate)
	addGroup("corrections", runtimeField("outingDays", "integer", true), runtimeField("correctionDays", "integer", true),
		runtimeField("correctionLimit", "integer", true), runtimeField("extraCorrectionDays", "integer", true),
		runtimeField("extraCorrectionLimit", "integer", true), runtimeField("sharedLimit", "boolean", false))
	var edit object
	for _, mode := range []string{"create", "edit"} {
		label := "addRule"
		var bindings []ar.Mapping
		if mode == "edit" {
			label = "editRule"
			bindings = append(bindings, ar.Bind("id", "record.id"))
		}
		formFields := fields
		if mode == "edit" {
			// Pay type and scope identify the policy across revisions.
			formFields = nil
			for _, field := range fields {
				switch field.Name {
				case "payType", "employeeId", "departmentId", "jobId":
					bindings = append(bindings, ar.Bind(field.Name, "record."+field.Name))
					if field.Name == "payType" {
						field.ReadOnly = true
						scope := contextField("scopeName")
						scope.Group = "scope"
						formFields = append(formFields, field, scope)
					}
				default:
					formFields = append(formFields, field)
				}
			}
		}
		form := runtimeForm("policy.save", label, mode, formFields, bindings...)
		form.ReferencePaths = map[string]string{}
		for _, ref := range []string{"people", "departments", "jobs", "groups"} {
			form.ReferencePaths["attendance.rules."+ref] = "_" + ref + ".items"
		}
		for _, g := range []string{"scope", "time", "corrections"} {
			form.Groups = append(form.Groups, ar.FormGroup{ID: g, Type: "tabs", LabelKey: "attendance:sections." + g})
		}
		action := addDialog(props, mode, label, "attendance.policy.save", form)
		props["dialogTitles"].(object)[mode].(object)["wide"] = true
		if mode == "edit" {
			edit = action
		}
	}
	props["createKey"], props["createPermission"] = "attendance:actions.addRule", "attendance.policy.save"
	disable := runtimeForm("policy.disable", "disableRule", "access", []ar.FieldV2{
		contextField("name"), contextField("scopeName"), runtimeField("disableDate", "date", true),
	}, ar.Bind("id", "record.id"))
	disable.Edit.Input[1].Target = "effectiveDate"
	stop := addDialog(props, "access", "disableRule", "attendance.policy.disable", disable)
	stop["icon"] = "stop"
	stop["when"] = ar.Condition("not", ar.Path("record.disabled"))
	props["rowActions"] = []object{edit, stop}
}
