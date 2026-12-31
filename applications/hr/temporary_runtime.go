package hr

import (
	"slices"

	ar "horizon/foundation/kernel/applicationruntime"
)

const (
	temporaryPage        = "hr.temporaryWorkers"
	temporaryRoute       = "/hr/temporary-workers"
	temporaryTab         = "_temporaryView"
	temporaryJobs        = "hr.temporaryJobs"
	temporaryDepartments = "hr.temporaryDepartments"
)

func addTemporaryPages(app *ar.ApplicationV3) {
	pos := slices.IndexFunc(app.Navigation, func(n ar.Navigation) bool { return n.PageID == "hr.staff" })
	app.Navigation = slices.Insert(app.Navigation, pos+1, ar.Navigation{PageID: temporaryPage, LabelKey: "hr:temporary.title", Icon: "users"})
	_, filters := temporaryFilters()
	app.Providers = append(app.Providers,
		ar.Provider{ID: temporaryPage, Capability: ar.Ref(temporaryList), KeyField: "id", Pagination: "server", PageSize: rosterPageSize, Filters: filters, Input: []ar.Mapping{ar.Bind("view", "data."+temporaryTab), ar.Bind("page", "query.page"), ar.Bind("pageSize", "query.pageSize")}},
		ar.Provider{ID: temporaryGet, Capability: ar.Ref(temporaryGet), KeyField: "id", Pagination: "none", Input: []ar.Mapping{ar.Bind("id", "route.id")}},
		ar.Provider{ID: temporaryJobs, Capability: ar.Ref(catalogName("job", "options")), KeyField: "id", LabelField: "label", Pagination: "none"},
		ar.Provider{ID: temporaryDepartments, Capability: ar.Ref(referenceName), KeyField: "id", LabelField: "label", Pagination: "none", Input: []ar.Mapping{ar.Const("source", `"departments"`)}},
	)
	tabs := region("worker-tabs", "tabs", "$"+temporaryTab, object{"labelKey": "hr:temporary.status", "variant": "line", "options": []object{
		{"value": "all", "labelKey": "hr:temporary.all"}, {"value": "active", "labelKey": "hr:temporary.active"}, {"value": "upcoming", "labelKey": "hr:temporary.upcoming"}, {"value": "departed", "labelKey": "hr:temporary.departed"},
	}}, ar.EventBinding{Event: "change", Action: "setData", Target: temporaryTab})
	tabs.Layout.Props.ColumnSpan = new(12)
	columns := []object{}
	for _, key := range []string{"status", "employeeNo", "name", "gender", "job", "channel", "ethnicity", "idNumber", "dormitory", "startDate", "endDate", "phone", "education", "company", "department"} {
		col := object{"name": key, "labelKey": "hr:temporary." + key}
		if key == "status" {
			col["display"] = "enumBadge"
			col["prefixKey"] = "hr:temporary."
		}
		if key == "dormitory" {
			col["display"] = "enumBadge"
			col["prefixKey"] = "hr:temporary.dorm."
		}
		columns = append(columns, col)
	}
	var actions []object
	var events []ar.EventBinding
	for _, spec := range []struct{ op, page, icon string }{{"get", temporaryGet, "eye"}, {"update", temporaryUpdate, "edit"}, {"end", temporaryEnd, "reject"}} {
		a := object{"mode": "event", "event": spec.op, "permission": spec.page, "labelKey": "hr:temporary." + spec.op, "icon": spec.icon}
		if spec.op != "get" {
			a["requirePermissions"] = []string{temporaryGet}
		}
		if spec.op == "end" {
			a["when"] = ar.Condition("eq", ar.Path("record.endDate"), ar.Literal(`""`))
		}
		actions = append(actions, a)
		events = append(events, nav(spec.op, spec.page, ar.Bind("id", "event.id")))
	}
	table := region("worker-table", "table-panel", "$roster", object{"keyField": "id", "rowsPath": "items", "columns": columns, "rowActions": actions, "serverPage": true, "defaultPageSize": rosterPageSize, "totalPath": "total", "search": false}, events...)
	table.Layout.Props.ColumnSpan = new(12)
	download := region("worker-download", "hr-roster-export", "$"+temporaryTab, object{}, action("export", temporaryExport, false, "view", "filters"))
	list := page(temporaryPage, temporaryRoute, "temporary.title", temporaryList, "roster", []ar.Node{goTo("new-worker", "temporary.create", temporaryCreate, temporaryCreate), download}, []ar.Node{tabs, table})
	list.Root.Layout.Data = append(list.Root.Layout.Data, ar.DataSpec{ID: temporaryTab, Initial: "all"})
	app.Pages = append(app.Pages, list)
	for _, op := range []string{"create", "get", "update", "end"} {
		app.Pages = append(app.Pages, temporaryRecordPage(op))
	}
}

func temporaryRecordPage(op string) ar.PageV3 {
	id := "hr.temporaryWorker." + op
	route := temporaryRoute + "/" + op
	label := "temporary." + op
	back := goTo("back", "temporary.title", temporaryPage, temporaryList)
	var body ar.Node
	var data []ar.DataSpec
	source := ""
	if op != "create" {
		route += "/:id"
		source = "$worker"
		data = append(data, ar.DataSpec{ID: "worker", Provider: temporaryGet})
	}
	if op == "get" {
		var details []object
		for _, key := range []string{"employeeNo", "name", "gender", "job", "channel", "ethnicity", "idNumber", "address", "dormitory", "startDate", "endDate", "phone", "education", "company", "department"} {
			field := object{"name": key, "labelKey": "hr:temporary." + key}
			if key == "dormitory" {
				field["display"] = "enumBadge"
				field["prefixKey"] = "hr:temporary.dorm."
			}
			details = append(details, field)
		}
		body = region("worker-details", "detail-panel", source, object{"titleField": "name", "subtitleField": "employeeNo", "sections": []object{{"titleKey": "hr:temporary.get", "fields": details}}})
	} else {
		mode := "edit"
		if op == "create" {
			mode = "create"
		}
		form := temporaryForm(id, op)
		if op != "end" {
			data = append(data, ar.DataSpec{ID: "jobs", Provider: temporaryJobs}, ar.DataSpec{ID: "departments", Provider: temporaryDepartments})
		}
		body = region("worker-editor", "record-form-panel", source, object{"titleKey": "hr:" + label, "mode": mode, "form": ar.Canonical[any](ar.Canonical(form)), "successTarget": temporaryRoute, "cancelTarget": temporaryRoute})
	}
	body.Layout.Props.ColumnSpan = new(12)
	result := page(id, route, label, id, "worker", []ar.Node{back}, []ar.Node{body})
	result.Root.Layout.Data = data
	return result
}

func temporaryForm(id, op string) ar.FormV2 {
	form := ar.FormV2{ID: id, LabelKey: "hr:temporary." + op}
	cmd := ar.Command{ActionType: "capability", Permission: id, Capability: ar.Ref(id)}
	if op != "create" {
		cmd.Input = []ar.Mapping{ar.Bind("id", "record.id"), ar.Bind("revision", "record.revision")}
	}
	keys := []string{"employeeNo", "name", "gender", "startDate", "endDate", "company", "departmentId", "jobId", "channel", "dormitory", "ethnicity", "education", "phone", "idNumber", "address"}
	if op == "end" {
		keys = []string{"employeeNo", "name", "startDate", "endDate"}
	} else {
		form.ReferencePaths = map[string]string{temporaryJobs: "jobs.items", temporaryDepartments: "departments.items"}
	}
	var profile []ar.Mapping
	for _, key := range keys {
		f := ar.FieldV2{Name: key, LabelKey: "hr:temporary." + key, Type: "string", Component: "text", ComponentVersion: "2.0", MaxLength: 255}
		f.Required = key == "employeeNo" || key == "name" || key == "startDate" || op == "end"
		f.ReadOnly = op != "create" && key == "employeeNo" || op == "end" && key != "endDate"
		switch key {
		case "startDate", "endDate":
			f.Type = "date"
			f.Component = "date"
		case "departmentId", "jobId":
			f.Type = "reference"
			f.Component = "reference"
			f.Reference = temporaryDepartments
			if key == "jobId" {
				f.Reference = temporaryJobs
			}
		case "dormitory":
			f.Component = "enum"
			f.Enum = []string{"unknown", "yes", "no"}
			f.Default = ar.Literal(`"unknown"`)
			f.ValueLabelPrefix = "hr:temporary.dorm."
		case "address":
			f.Component = "textarea"
			f.MaxLength = profileTextLimit
			f.Sensitive = true
		case "phone", "idNumber":
			f.MaxLength = 64
			f.Sensitive = true
		case "gender":
			f.MaxLength = 64
		case "ethnicity", "education":
			f.MaxLength = 128
		}
		cmd.Fields = append(cmd.Fields, f)
		if f.ReadOnly {
			continue
		}
		mapping := ar.Bind(key, "form."+key)
		switch key {
		case "employeeNo", "startDate", "endDate", "departmentId", "jobId":
			cmd.Input = append(cmd.Input, mapping)
		default:
			profile = append(profile, mapping)
		}
	}
	if len(profile) > 0 {
		cmd.Input = append(cmd.Input, ar.Mapping{Target: "profile", Value: ar.Expression{Kind: "object", Fields: profile}})
	}
	if op == "create" {
		form.Create = cmd
	} else {
		form.Edit = cmd
	}
	return form
}
