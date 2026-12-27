package hr

import (
	c "horizon/foundation/kernel/capability/contracts"
	"horizon/foundation/kernel/capability/registry"
)

const (
	payTypeEntity         = "hr_pay_type"
	jobPayTypeEntity      = "hr_job_pay_type"
	payTypeDecisionEntity = "hr_pay_type_decision"
	payTypeListName       = "hr.payType.list"
	payTypeGetName        = "hr.payType.get"
	payTypeAssignName     = "hr.payType.assign"
	payTypeDecideName     = "hr.payType.decide"
	jobPayTypeListName    = "hr.payType.defaults"
	jobPayTypeSetName     = "hr.payType.setDefault"
)

func payTypeEntities() []c.Entity {
	ref := func(name string, required bool) c.Attribute {
		return c.Attribute{Name: name, Kind: c.AttributeReference, Type: c.TypeReference, Required: required, Nullable: !required}
	}
	rel := func(name, target, column string, required bool) c.Relation {
		return c.Relation{Name: name, Target: target, Via: column, Kind: "one", Required: required}
	}
	id := c.Attribute{Name: "id", Kind: c.AttributeSystem, Type: c.TypeInteger, Required: true}
	tenant := c.Attribute{Name: "tenantId", Kind: c.AttributeSystem, Type: c.TypeString, Required: true}
	date := c.Attribute{Name: "effectiveDate", Kind: c.AttributeBusiness, Type: c.TypeDate, Required: true}
	at := c.Attribute{Name: "createdAt", Kind: c.AttributeSystem, Type: c.TypeTimestamp, Required: true}
	org, actor := rel("organization", "organization", "organization_id", true), rel("author", "account", "created_by", true)
	person, job := rel("employee", employee, "employee_id", true), rel("job", catalogEntity, "job_id", false)
	basis := rel("jobDefault", jobPayTypeEntity, "default_id", false)
	return []c.Entity{
		{Name: jobPayTypeEntity, Domain: "hr", Table: "hr_job_pay_types", Key: "id", Description: "Versioned default pay basis for new postings to a standard job.",
			Attributes: []c.Attribute{id, tenant, ref("organizationId", true), ref("jobId", true), date,
				{Name: "payType", Kind: c.AttributeBusiness, Type: c.TypeEnum, Enum: []string{"monthly", "hourly"}, Required: true},
				ref("createdBy", true), at}, Relations: []c.Relation{org, actor, rel("job", catalogEntity, "job_id", true)}},
		{Name: payTypeEntity, Domain: "hr", Table: "hr_pay_types", Key: "id", Description: "Recorded pay basis within one effective posting, without compensation amounts.",
			Attributes: []c.Attribute{id, tenant, ref("organizationId", true), ref("employeeId", true),
				{Name: "postingRevision", Kind: c.AttributeSystem, Type: c.TypeInteger, Required: true},
				ref("jobId", false), date,
				{Name: "payType", Kind: c.AttributeBusiness, Type: c.TypeEnum, Enum: []string{"monthly", "hourly", "pending"}, Required: true, Sensitive: true},
				{Name: "source", Kind: c.AttributeBusiness, Type: c.TypeEnum, Enum: []string{"default", "personal", "retained", "decision"}, Required: true, Sensitive: true},
				ref("defaultId", false), ref("priorId", false), ref("createdBy", true), at},
			Relations: []c.Relation{org, actor, person, job, basis, rel("prior", payTypeEntity, "prior_id", false)}},
		{Name: payTypeDecisionEntity, Domain: "hr", Table: "hr_pay_type_decisions", Key: "id", Description: "Prospective pay basis choice linked to one unapplied job transfer and the versions reviewed by HR.",
			Attributes: []c.Attribute{id, tenant, ref("organizationId", true), ref("employeeId", true), ref("changeId", true), ref("priorId", true), ref("jobId", false), ref("defaultId", false),
				{Name: "choice", Kind: c.AttributeBusiness, Type: c.TypeEnum, Enum: []string{"default", "retain"}, Required: true, Sensitive: true},
				ref("createdBy", true), at}, Relations: []c.Relation{org, actor, person, job, basis, rel("prior", payTypeEntity, "prior_id", true), rel("change", changeEntity, "change_id", true)}},
	}
}

func (p Plugin) payTypeEntries() []registry.Entry {
	count := c.Int(0, 1<<53-1)
	value := c.Enum("monthly", "hourly")
	state := c.Enum("monthly", "hourly", "pending")
	maybe := c.Enum("monthly", "hourly", "")
	person := c.Object(fields{"id": caseKey(), "employeeNo": c.Text(), "name": c.Text(), "job": c.Text(), "department": c.Text(),
		"day": dateSchema(), "postingRevision": count, "postingDate": dateSchema(), "baseId": count, "payType": state,
		"source":        c.Enum("default", "personal", "retained", "decision", "unknown"),
		"effectiveDate": dateSchema(), "defaultId": count, "jobDefault": maybe, "previousType": maybe, "transfer": c.Enum("proposed", "none")},
		"id", "employeeNo", "name", "job", "department", "day", "postingRevision", "postingDate", "baseId", "payType", "source", "effectiveDate", "defaultId", "jobDefault", "previousType", "transfer")
	filters, _ := payTypeFilters()
	listed := c.Object(fields{"page": number(), "pageSize": number(), "total": count, "day": dateSchema(), "items": c.ConfidentialField(many(person)), "monthly": count, "hourly": count, "pending": count}, "page", "pageSize", "total", "day", "items", "monthly", "hourly", "pending")
	version := c.Object(fields{"id": number(), "job": c.Text(), "payType": state, "effectiveDate": dateSchema(), "author": c.Text(), "createdAt": c.Text(),
		"source": c.Enum("default", "personal", "retained", "decision"), "defaultSince": c.Text()}, "id", "job", "payType", "effectiveDate", "author", "createdAt", "source", "defaultSince")
	move := c.Object(fields{"changeId": caseKey(), "job": c.Text(), "effectiveDate": dateSchema(), "previousType": value, "jobDefault": maybe, "defaultId": count, "priorId": number(), "baseId": count,
		"choice": c.Enum("default", "retain", "")}, "changeId", "job", "effectiveDate", "previousType", "jobDefault", "defaultId", "priorId", "baseId", "choice")
	detail := c.Object(fields{"person": c.ConfidentialField(person), "history": c.ConfidentialField(many(version)), "moves": c.ConfidentialField(many(move))}, "person", "history", "moves")
	jobVersion := c.Object(fields{"id": number(), "jobId": number(), "job": c.Text(), "payType": value, "effectiveDate": dateSchema(), "author": c.Text(), "createdAt": c.Text()}, "id", "jobId", "job", "payType", "effectiveDate", "author", "createdAt")
	jobs := c.Object(fields{"day": dateSchema(), "items": c.ConfidentialField(many(jobVersion))}, "day", "items")
	jobInput := c.Object(fields{"jobId": number(), "payType": value, "effectiveDate": dateSchema(), "baseId": count}, "jobId", "payType", "effectiveDate", "baseId")
	assignment := c.Object(fields{"id": caseKey(), "day": dateSchema(), "choice": c.ConfidentialField(c.Enum("monthly", "hourly", "default", "retain")),
		"postingRevision": count, "baseId": count, "defaultId": count}, "id", "day", "choice", "postingRevision", "baseId", "defaultId")
	decision := c.Object(fields{"id": caseKey(), "changeId": caseKey(), "choice": c.ConfidentialField(c.Enum("default", "retain")),
		"baseId": count, "priorId": number(), "defaultId": count}, "id", "changeId", "choice", "baseId", "priorId", "defaultId")
	saved := c.Object(fields{"id": number()}, "id")
	entries := []registry.Entry{
		entry(payTypeListName, "List effective pay types on a workspace date", "read", c.Object(fields{"day": dateSchema(), "filters": filters, "page": c.Int(1, 1000000), "pageSize": c.Int(1, 100)}), listed, c.Handler{Execute: p.listPayTypes}),
		entry(payTypeGetName, "Read an employee pay basis and transfer choices", "read", c.Object(fields{"id": caseKey(), "day": dateSchema()}, "id", "day"), detail, c.Handler{Execute: p.getPayType}),
		entry(payTypeAssignName, "Record an employee pay type for the effective posting", "write", assignment, saved, c.Handler{ExecuteTx: p.assignPayType}, "hr.payType.assigned"),
		entry(payTypeDecideName, "Choose the pay type for a proposed job transfer", "write", decision, saved, c.Handler{ExecuteTx: p.decidePayType}, "hr.payType.decided"),
		entry(jobPayTypeListName, "Review versioned job pay defaults", "read", c.Object(fields{}), jobs, c.Handler{Execute: p.listJobPayTypes}),
		entry(jobPayTypeSetName, "Register a job pay default from an effective date", "write", jobInput, saved, c.Handler{ExecuteTx: p.setJobPayType}, "hr.payType.defaultSet"),
	}
	for i := range entries {
		d := &entries[i].Definition
		d.Entity = payTypeEntity
		d.Entities = []string{payTypeEntity, employee, catalogEntity, jobPayTypeEntity, changeEntity}
		switch d.Name {
		case jobPayTypeListName, jobPayTypeSetName:
			d.Entity, d.Entities = jobPayTypeEntity, []string{jobPayTypeEntity, catalogEntity}
		case payTypeGetName, payTypeDecideName:
			d.Entities = append(d.Entities, payTypeDecisionEntity)
			if d.Name == payTypeDecideName {
				d.Entity = payTypeDecisionEntity
			}
		}
	}
	return entries
}
