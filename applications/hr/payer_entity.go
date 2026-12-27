package hr

import c "horizon/foundation/kernel/capability/contracts"

func payerEntities() []c.Entity {
	attr := func(name string, k c.AttributeKind, t c.AttributeType) c.Attribute {
		return c.Attribute{Name: name, Kind: k, Type: t, Required: true}
	}
	ref := func(name string) c.Attribute { return attr(name, c.AttributeReference, c.TypeReference) }
	rel := func(name, target, via string) c.Relation {
		return c.Relation{Name: name, Target: target, Via: via, Kind: "one", Required: true}
	}
	key := attr("id", c.AttributeSystem, c.TypeInteger)
	tenant := attr("tenantId", c.AttributeSystem, c.TypeString)
	org := rel("organization", "organization", "organization_id")
	payer := rel("payer", payerEntity, "payer_id")
	created := attr("createdAt", c.AttributeSystem, c.TypeTimestamp)
	author := rel("author", "account", "created_by")
	return []c.Entity{
		{Name: payerEntity, Domain: "hr", Table: "hr_payers", Key: "id", Description: "Payroll entity administered independently of free-text employment details.",
			Attributes: []c.Attribute{key, tenant, ref("organizationId"), attr("code", c.AttributeBusiness, c.TypeString), attr("name", c.AttributeBusiness, c.TypeString), ref("createdBy"), created},
			Relations:  []c.Relation{org, author}},
		{Name: payerAssignmentEntity, Domain: "hr", Table: "hr_payer_assignments", Key: "id", Description: "The payroll entity for an employee from a recorded effective date.",
			Attributes: []c.Attribute{key, tenant, ref("organizationId"), ref("payerId"), ref("employeeId"), attr("effectiveDate", c.AttributeBusiness, c.TypeDate), ref("createdBy"), created},
			Relations:  []c.Relation{org, payer, rel("employee", employee, "employee_id"), author}},
		{Name: payerGrantEntity, Domain: "hr", Table: "hr_payer_grants", Key: "id", Description: "Payroll operator scope, required in addition to the relevant action permission.",
			Attributes: []c.Attribute{key, tenant, ref("organizationId"), ref("payerId"), ref("accountId"), attr("granted", c.AttributeBusiness, c.TypeBoolean), attr("revision", c.AttributeSystem, c.TypeInteger), ref("changedBy"), attr("changedAt", c.AttributeSystem, c.TypeTimestamp)},
			Relations:  []c.Relation{org, payer, rel("account", "account", "account_id"), rel("author", "account", "changed_by")}},
	}
}
