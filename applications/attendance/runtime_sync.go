package attendance

import (
	"strconv"

	ar "horizon/foundation/kernel/applicationruntime"
)

func syncTab() attendanceTab {
	t := attendanceTab{id: "sync", permission: "attendance.batch.list"}
	t.local("wecomView")
	t.local("selectedBatch")
	wecom := ar.Condition("eq", ar.Path("data._wecomView"), ar.Literal("true"))
	hrm := ar.Condition("not", wecom)
	t.body = []ar.Node{
		visibleBlock(viewSwitch("wecom-link", "showWecom", t.permission, "wecomView", true), hrm),
		visibleBlock(viewSwitch("hrm-link", "showHRM", t.permission, "wecomView", false), wecom),
	}
	for _, source := range []string{"device", "wecom"} {
		active, command, action := hrm, "hrm.sync", "syncHRM"
		if source == "wecom" {
			active, command, action = wecom, "wecom.sync", "syncWecom"
		}
		t.read(source, runtimeProvider("batch.list", ar.Const("source", strconv.Quote(source))), active)
		batches := tableProps(false, "createdAt", "from", "until", "status", "total", "matched", "duplicates", "conflicts", "errors")
		tableTitle(batches, "sections."+source)
		tableCreate(batches, command, action, runtimeField("from", "date", true), runtimeField("until", "date", true))
		batches["rowActions"] = []object{rowEvent("open", "inspectBatch", "attendance.batch.get", "eye")}
		t.body = append(t.body, visibleBlock(runtimeBlock(source+"-history", "table-panel", "$_"+source, batches, showRow("selectedBatch")), active))
	}
	t.read("batch", runtimeProvider("batch.get", ar.Mapping{Target: "id", Value: ar.Condition("concat", ar.Path("data._selectedBatch.id"))}),
		ar.Condition("exists", ar.Path("data._selectedBatch.id")))
	lines := tableProps(false, "line", "employeeNo", "personNo", "punchedAt", "direction", "status", "issue")
	lines["keyField"], lines["search"], lines["searchFields"] = "line", true, []string{"employeeNo", "personNo"}
	lines["searchParam"] = "batchSearch"
	t.body = append(t.body, resultDialog("selectedBatch", "batchDetail",
		resultDetails("selectedBatch", "createdAt", "source", "from", "until", "total", "matched", "duplicates", "conflicts", "errors"),
		runtimeBlock("batch-lines", "table-panel", "$_batch", lines)))
	// WeCom is contacted only when its integration view is selected.
	t.read("ruleCheck", runtimeProvider("wecom.ruleCheck", ar.Bind("date", "query.date")), wecom)
	checks := tableProps(false, "employeeNo", "target", "actual", "status", "detail")
	for _, col := range checks["columns"].([]object) {
		if col["name"] == "actual" {
			col["labelKey"] = "attendance:fields.appliedRule"
		} else if col["name"] == "target" {
			col["labelKey"] = "attendance:fields.targetRule"
		}
	}
	tableTitle(checks, "sections.ruleCheck")
	checks["search"], checks["searchParam"], checks["searchFields"] = true, "member", []string{"employeeNo", "target", "actual"}
	t.body = append(t.body, visibleBlock(runtimeBlock("rule-check", "table-panel", "$_ruleCheck", checks),
		ar.Condition("and", wecom, hasGrant("attendance.wecom.ruleCheck"))))

	t.read("ruleGroups", runtimeProvider("wecom.ruleGroups"), wecom)
	groups := tableProps(false, "name")
	tableTitle(groups, "sections.groups")
	groups["columns"].([]object)[0]["labelKey"] = "attendance:fields.wecomGroupId"
	groups["rowActions"] = []object{editDialog(groups, "wecom.ruleSync", "syncRule",
		[]ar.FieldV2{contextField("name")}, ar.Bind("groupId", "record.groupId"))}
	t.body = append(t.body, visibleBlock(runtimeBlock("rule-groups", "table-panel", "$_ruleGroups", groups),
		ar.Condition("and", wecom, hasGrant("attendance.wecom.ruleGroups"))))
	return t
}
