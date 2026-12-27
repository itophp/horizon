package hr

import c "horizon/foundation/kernel/capability/contracts"

func salaryDeclaration() c.Entity {
	required := func(name string, k c.AttributeKind, t c.AttributeType) c.Attribute {
		return c.Attribute{Name: name, Kind: k, Type: t, Required: true}
	}
	ref := func(name string) c.Attribute { return required(name, c.AttributeReference, c.TypeReference) }
	rel := func(name, target, via string) c.Relation {
		return c.Relation{Name: name, Target: target, Via: via, Kind: "one", Required: true}
	}
	return c.Entity{Name: salaryEntity, Domain: "hr", Table: "hr_salary_changes", Key: "id", Description: "A reviewed dated salary snapshot pinned to an employee, payroll entity, pay basis and plan version.",
		Attributes: []c.Attribute{
			required("id", c.AttributeSystem, c.TypeInteger), required("tenantId", c.AttributeSystem, c.TypeString), ref("organizationId"), ref("payerId"), ref("employeeId"), ref("assignmentId"), ref("planId"), ref("payTypeId"),
			required("effectiveDate", c.AttributeBusiness, c.TypeDate), required("sourceKey", c.AttributeBusiness, c.TypeString),
			{Name: "kind", Kind: c.AttributeBusiness, Type: c.TypeEnum, Required: true, Enum: []string{"initial", "adjust", "keep"}},
			{Name: "snapshot", Kind: c.AttributeBusiness, Type: c.TypeJSON, Shape: "object", Required: true, Sensitive: true},
			{Name: "stage", Kind: c.AttributeState, Type: c.TypeEnum, Required: true, Enum: []string{"pending", "approved", "rejected", "effective"}},
			required("revision", c.AttributeSystem, c.TypeInteger), ref("createdBy"), required("createdAt", c.AttributeSystem, c.TypeTimestamp),
			{Name: "reviewedBy", Kind: c.AttributeReference, Type: c.TypeReference, Nullable: true},
			{Name: "reviewedAt", Kind: c.AttributeSystem, Type: c.TypeTimestamp, Nullable: true},
			{Name: "priorReview", Kind: c.AttributeBusiness, Type: c.TypeJSON, Shape: "object", Nullable: true, Sensitive: true},
			{Name: "reviewNote", Kind: c.AttributeBusiness, Type: c.TypeString, Nullable: true, Sensitive: true},
			{Name: "appliedBy", Kind: c.AttributeReference, Type: c.TypeReference, Nullable: true},
			{Name: "appliedAt", Kind: c.AttributeSystem, Type: c.TypeTimestamp, Nullable: true}},
		Relations: []c.Relation{rel("organization", "organization", "organization_id"), rel("employee", employee, "employee_id"), rel("payer", payerEntity, "payer_id"),
			rel("assignment", payerAssignmentEntity, "assignment_id"), rel("plan", payPlanEntity, "plan_id"), rel("payType", payTypeEntity, "pay_type_id"), rel("author", "account", "created_by"),
			{Name: "reviewer", Target: "account", Kind: "one", Via: "reviewed_by"}, {Name: "operator", Target: "account", Kind: "one", Via: "applied_by"}},
		States: []c.State{{Name: "pending"}, {Name: "approved"}, {Name: "rejected", Terminal: true}, {Name: "effective", Terminal: true}},
		Transitions: []c.Transition{{To: "pending", Capability: salaryRequestName}, {To: "pending", Capability: salaryImportName},
			{From: []string{"pending"}, To: "approved", Capability: salaryReviewName}, {From: []string{"pending", "approved"}, To: "rejected", Capability: salaryReviewName},
			{From: []string{"approved"}, To: "effective", Capability: salaryApplyName}}}
}
