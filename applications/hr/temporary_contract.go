package hr

import (
	ar "horizon/foundation/kernel/applicationruntime"
	c "horizon/foundation/kernel/capability/contracts"
	"horizon/foundation/kernel/capability/registry"
)

const (
	temporaryWorker = "hr_temporary_worker"
	personNumber    = "hr_person_number"
	temporaryList   = "hr.temporaryWorker.list"
	temporaryGet    = "hr.temporaryWorker.get"
	temporaryCreate = "hr.temporaryWorker.create"
	temporaryUpdate = "hr.temporaryWorker.update"
	temporaryEnd    = "hr.temporaryWorker.end"
	temporaryExport = "hr.temporaryWorker.export"
)

func temporaryFilters() (*c.Schema, []ar.ListFilterField) {
	var config []ar.ListFilterField
	rules := map[string]c.ListFilterRule{}
	for _, key := range []string{"keyword", "company", "department", "startDate", "endDate"} {
		f := ar.ListFilterField{Key: key, LabelKey: "hr:temporary." + key, ValueType: "string", Conditions: []string{"contains"}, DefaultCondition: "contains", DefaultVisible: true}
		value := c.Str(1, 255)
		if key == "startDate" || key == "endDate" {
			value = dateSchema()
			f.ValueType = "date"
			f.Conditions = []string{"eq", "gte", "lte"}
			f.DefaultCondition = "eq"
		}
		config = append(config, f)
		rules[key] = c.ListFilterRule{Value: value, Conditions: f.Conditions}
	}
	return c.ListFilters(rules), config
}

func temporaryProfile() *c.Schema {
	return c.ConfidentialField(c.Object(fields{
		"name": c.Str(1, 255), "gender": c.Str(0, 64), "channel": c.Str(0, 255), "ethnicity": c.Str(0, 128),
		"idNumber": c.Str(0, 64), "address": c.Str(0, profileTextLimit), "dormitory": c.Enum("yes", "no", "unknown"),
		"phone": c.Str(0, 64), "education": c.Str(0, 128), "company": c.Str(0, 255),
	}, "name"))
}

func (p Plugin) temporaryEntries() []registry.Entry {
	filters, _ := temporaryFilters()
	view := c.Enum("active", "departed", "upcoming", "all")
	listInput := c.Object(fields{"view": view, "filters": filters, "page": c.Int(1, 1000000), "pageSize": c.Int(1, 100)}, "view")
	row := fields{"id": caseKey(), "employeeNo": c.Text(), "status": c.Enum("active", "departed", "upcoming"), "revision": number(), "startDate": dateSchema(), "endDate": actualDateOutput()}
	for _, k := range []string{"name", "gender", "job", "channel", "ethnicity", "idNumber", "phone", "education", "company", "department", "dormitory"} {
		row[k] = c.Text()
	}
	listOutput := c.Object(fields{"items": c.ConfidentialField(many(c.Object(row, "id", "employeeNo", "name", "status", "revision", "startDate", "endDate"))), "total": c.Int(0, 1<<53-1), "page": number(), "pageSize": number()}, "items", "total", "page", "pageSize")
	detailFields := temporaryProfile().Properties
	detailFields["id"], detailFields["employeeNo"], detailFields["revision"] = caseKey(), c.Text(), number()
	detailFields["startDate"], detailFields["endDate"] = dateSchema(), actualDateOutput()
	detailFields["jobId"], detailFields["departmentId"] = number(), number()
	detailFields["job"], detailFields["department"] = c.Text(), c.Text()
	detail := c.ConfidentialField(c.Object(detailFields, "id", "employeeNo", "name", "revision", "startDate", "endDate"))
	input := func() fields {
		return fields{"profile": temporaryProfile(), "startDate": dateSchema(), "endDate": actualDateOutput(), "jobId": c.Int(0, 1<<53-1), "departmentId": c.Int(0, 1<<53-1)}
	}
	create := input()
	create["employeeNo"] = c.Str(1, 255)
	entries := []registry.Entry{
		entry(temporaryList, "List temporary workers by employment period", "read", listInput, listOutput, c.Handler{Execute: p.listTemporary}),
		entry(temporaryGet, "Read a private temporary worker dossier", "dossier", c.Object(fields{"id": caseKey()}, "id"), detail, c.Handler{Execute: p.getTemporary}),
		entry(temporaryCreate, "Register a temporary worker without an account", "write", c.Object(create, "employeeNo", "startDate", "profile"), ack(), c.Handler{ExecuteTx: p.createTemporary}, "hr.temporaryWorker.created"),
		entry(temporaryUpdate, "Replace a temporary worker dossier at a known revision", "write", changeInput(input(), "profile", "startDate", "endDate"), ack(), c.Handler{ExecuteTx: p.updateTemporary}, "hr.temporaryWorker.updated"),
		entry(temporaryEnd, "Record the last working day of a temporary worker", "write", changeInput(fields{"endDate": dateSchema()}, "endDate"), ack(), c.Handler{ExecuteTx: p.endTemporary}, "hr.temporaryWorker.ended"),
		entry(temporaryExport, "Download all authorized temporary worker dossiers matching the view", "dossier", c.Object(fields{"view": view, "filters": filters}, "view"), c.Object(fields{"content": c.ConfidentialField(c.Text()), "count": c.Int(0, 1<<53-1)}, "content", "count"), c.Handler{Execute: p.exportTemporary}),
	}
	for i := range entries {
		d := &entries[i].Definition
		d.Entity = temporaryWorker
		d.Entities = []string{temporaryWorker, catalogEntity, "department", "organization"}
		if d.Name == temporaryCreate {
			d.Entities = append(d.Entities, personNumber)
		}
	}
	return entries
}
