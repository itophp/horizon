package hr

import c "horizon/foundation/kernel/capability/contracts"

const (
	onboarding = "hr_onboarding"
	employee   = "hr_employee"
	document   = "hr_document"
)

func entities() []c.Entity {
	field := func(name string, kind c.AttributeKind, t c.AttributeType) c.Attribute {
		return c.Attribute{Name: name, Kind: kind, Type: t, Required: true}
	}
	ref := func(name string, optional bool) c.Attribute {
		return c.Attribute{Name: name, Kind: c.AttributeReference, Type: c.TypeReference, Required: !optional, Nullable: optional}
	}
	relation := func(name, target, via string, required bool) c.Relation {
		return c.Relation{Name: name, Target: target, Kind: "one", Via: via, Required: required}
	}
	data := func(name, shape string) c.Attribute {
		return c.Attribute{Name: name, Kind: c.AttributeBusiness, Type: c.TypeJSON, Shape: shape, Required: true, Sensitive: true}
	}
	key := field("id", c.AttributeSystem, c.TypeInteger)
	tenant := field("tenantId", c.AttributeSystem, c.TypeString)
	created := field("createdAt", c.AttributeSystem, c.TypeTimestamp)
	declared := []c.Entity{
		{Name: temporaryWorker, Domain: "hr", Table: "hr_temporary_workers", Key: "id", Description: "Independent temporary worker dossier without an identity or account.",
			Attributes: []c.Attribute{key, tenant, ref("organizationId", false), ref("ownerId", false), ref("departmentId", true), ref("jobId", true),
				{Name: "employeeNo", Kind: c.AttributeBusiness, Type: c.TypeString, Required: true, Sensitive: true}, data("profile", "object"),
				field("startDate", c.AttributeBusiness, c.TypeDate), {Name: "endDate", Kind: c.AttributeBusiness, Type: c.TypeDate, Nullable: true},
				field("revision", c.AttributeSystem, c.TypeInteger), created, field("updatedAt", c.AttributeSystem, c.TypeTimestamp)},
			Relations: []c.Relation{relation("organization", "organization", "organization_id", true), relation("owner", "account", "owner_id", true), relation("department", "department", "department_id", false), relation("job", catalogEntity, "job_id", false)}},
		{Name: personNumber, Domain: "hr", Table: "hr_person_numbers", Key: "id", Description: "Tenant-wide employee number reservation for both HR registers.",
			Attributes: []c.Attribute{key, tenant, {Name: "employeeNo", Kind: c.AttributeBusiness, Type: c.TypeString, Required: true, Sensitive: true}, field("temporary", c.AttributeBusiness, c.TypeBoolean), field("personId", c.AttributeBusiness, c.TypeInteger)}},
		{Name: onboarding, Domain: "hr", Table: "hr_onboardings", Key: "id", Description: "Candidate dossier and its current approval round. The approval center owns the decision.",
			Attributes: []c.Attribute{
				field("id", c.AttributeSystem, c.TypeString), tenant, ref("organizationId", false), ref("ownerId", false), ref("departmentId", true),
				field("revision", c.AttributeSystem, c.TypeInteger),
				{Name: "supplementTokenHash", Kind: c.AttributeSystem, Type: c.TypeString, Sensitive: true, Nullable: true},
				{Name: "supplementExpiresAt", Kind: c.AttributeSystem, Type: c.TypeTimestamp, Nullable: true},
				{Name: "stage", Kind: c.AttributeState, Type: c.TypeEnum, Required: true, Enum: []string{"draft", "preview", "submitted", "cancelled", "confirmed"}},
				data("profile", "object"), data("approval", "object"), data("appointments", "array"), data("history", "array"), created, field("updatedAt", c.AttributeSystem, c.TypeTimestamp),
			}, Relations: []c.Relation{relation("organization", "organization", "organization_id", true), relation("owner", "account", "owner_id", true), relation("department", "department", "department_id", false)},
			States: []c.State{{Name: "draft"}, {Name: "preview"}, {Name: "submitted"}, {Name: "cancelled", Terminal: true}, {Name: "confirmed", Terminal: true}},
			Transitions: []c.Transition{
				{To: "draft", Capability: createName},
				{From: []string{"preview", "submitted"}, To: "draft", Capability: saveName},
				{From: []string{"draft"}, To: "preview", Capability: storePreviewName},
				{From: []string{"preview"}, To: "submitted", Capability: reserveName},
				{From: []string{"submitted"}, To: "draft", Capability: releaseName},
				{From: []string{"draft", "preview", "submitted"}, To: "cancelled", Capability: cancelName},
				{From: []string{"submitted"}, To: "confirmed", Capability: recordName},
			}},
		{Name: employee, Domain: "hr", Table: "hr_employees", Key: "id", Description: "Current employment, probation and independent provisioning receipts.",
			Attributes: []c.Attribute{key, tenant, ref("onboardingId", true), {Name: "employeeNo", Kind: c.AttributeBusiness, Type: c.TypeString, Required: true, Sensitive: true},
				{Name: "actualDate", Kind: c.AttributeBusiness, Type: c.TypeDate, Nullable: true}, ref("confirmedBy", false), field("confirmedAt", c.AttributeSystem, c.TypeTimestamp), ref("accountId", true), data("provision", "object"),
				ref("organizationId", false), ref("ownerId", false), field("revision", c.AttributeSystem, c.TypeInteger),
				field("assignmentRevision", c.AttributeSystem, c.TypeInteger),
				{Name: "status", Kind: c.AttributeState, Type: c.TypeEnum, Required: true, Enum: []string{"active", "probation", "regular", "departed"}},
				{Name: "probationDue", Kind: c.AttributeBusiness, Type: c.TypeDate, Nullable: true},
				data("contactProfile", "object"), field("contactRevision", c.AttributeSystem, c.TypeInteger),
				{Name: "idExpiry", Kind: c.AttributeBusiness, Type: c.TypeDate, Nullable: true, Sensitive: true},
				data("assignment", "object"), data("probation", "object"), data("history", "array")},
			States: []c.State{{Name: "active"}, {Name: "probation"}, {Name: "regular"}, {Name: "departed", Terminal: true}},
			Transitions: []c.Transition{
				{To: "active", Capability: recordName}, {To: "active", Capability: rosterImportName},
				{To: "regular", Capability: "identity.wecomSync.import"},
				{From: []string{"active"}, To: "probation", Capability: planName},
				{From: []string{"active"}, To: "regular", Capability: planName},
				{From: []string{"probation"}, To: "regular", Capability: applyRecordName},
				{From: []string{"active", "probation", "regular"}, To: "departed", Capability: applyRecordName},
			},
			Relations: []c.Relation{relation("organization", "organization", "organization_id", true), relation("owner", "account", "owner_id", true), relation("onboarding", onboarding, "onboarding_id", false), relation("confirmedByAccount", "account", "confirmed_by", true), relation("account", "account", "account_id", false)}},
		{Name: changeEntity, Domain: "hr", Table: "hr_changes", Key: "id", Description: "A personnel decision and the receipts for related handover tasks.",
			Attributes: []c.Attribute{
				field("id", c.AttributeSystem, c.TypeString), tenant, ref("employeeId", false), ref("ownerId", false), field("employeeRevision", c.AttributeSystem, c.TypeInteger),
				field("revision", c.AttributeSystem, c.TypeInteger), field("effectiveDate", c.AttributeBusiness, c.TypeDate),
				{Name: "kind", Kind: c.AttributeBusiness, Type: c.TypeEnum, Required: true, Enum: []string{"regularization", "transfer", "departure"}},
				{Name: "stage", Kind: c.AttributeState, Type: c.TypeEnum, Required: true, Enum: []string{"draft", "preview", "submitted", "applied", "cancelled"}},
				data("previousAssignment", "object"), data("proposedAssignment", "object"), data("details", "object"), data("approval", "object"), data("tasks", "object"), data("history", "array"),
				created, field("updatedAt", c.AttributeSystem, c.TypeTimestamp),
			},
			Relations: []c.Relation{relation("employee", employee, "employee_id", true), relation("owner", "account", "owner_id", true)},
			States:    []c.State{{Name: "draft"}, {Name: "preview"}, {Name: "submitted"}, {Name: "applied", Terminal: true}, {Name: "cancelled", Terminal: true}},
			Transitions: []c.Transition{
				{To: "draft", Capability: requestName}, {To: "draft", Capability: serviceDecideName},
				{From: []string{"draft", "submitted"}, To: "preview", Capability: lifeStorePreviewName},
				{From: []string{"preview"}, To: "submitted", Capability: lifeReserveName},
				{From: []string{"submitted"}, To: "draft", Capability: lifeReleaseName},
				{From: []string{"submitted"}, To: "applied", Capability: applyRecordName},
				{From: []string{"draft", "preview", "submitted"}, To: "cancelled", Capability: cancelChangeName},
			}},
		{Name: document, Domain: "hr", Table: "hr_documents", Key: "id", Description: "A private file bound to one HR dossier.",
			Attributes: []c.Attribute{key, tenant, ref("onboardingId", false), ref("fileId", false), field("category", c.AttributeBusiness, c.TypeString), created,
				{Name: "verification", Kind: c.AttributeState, Type: c.TypeEnum, Required: true, Enum: []string{"pending", "verified", "replace"}}, ref("verifiedBy", true),
				{Name: "verifiedAt", Kind: c.AttributeSystem, Type: c.TypeTimestamp, Nullable: true}},
			Relations:   []c.Relation{relation("onboarding", onboarding, "onboarding_id", true), relation("file", "file", "file_id", true), relation("verifier", "account", "verified_by", false)},
			States:      []c.State{{Name: "pending"}, {Name: "verified"}, {Name: "replace"}},
			Transitions: []c.Transition{{To: "pending", Capability: uploadName}, {From: []string{"pending", "replace"}, To: "verified", Capability: inspectName}, {From: []string{"pending", "verified"}, To: "replace", Capability: inspectName}}},
		{Name: serviceEntity, Domain: "hr", Table: "hr_service_requests", Key: "id", Description: "Employee requests and HR decisions, with an optional link to a departure case.",
			Attributes: []c.Attribute{
				field("id", c.AttributeSystem, c.TypeString), tenant, ref("employeeId", false), ref("applicantId", false),
				field("revision", c.AttributeSystem, c.TypeInteger), field("contactRevision", c.AttributeSystem, c.TypeInteger),
				{Name: "kind", Kind: c.AttributeBusiness, Type: c.TypeEnum, Required: true, Enum: []string{"profile", "certificate", "departure"}},
				{Name: "status", Kind: c.AttributeState, Type: c.TypeEnum, Required: true, Enum: []string{"pending", "approved", "rejected", "forwarded"}},
				data("details", "object"), data("decision", "object"), ref("changeId", true), ref("reviewedBy", true),
				{Name: "reviewedAt", Kind: c.AttributeSystem, Type: c.TypeTimestamp, Nullable: true}, created,
			},
			Relations: []c.Relation{relation("employee", employee, "employee_id", true), relation("applicant", "account", "applicant_id", true), relation("reviewer", "account", "reviewed_by", false), relation("change", changeEntity, "change_id", false)},
			States:    []c.State{{Name: "pending"}, {Name: "approved", Terminal: true}, {Name: "rejected", Terminal: true}, {Name: "forwarded", Terminal: true}},
			Transitions: []c.Transition{{To: "pending", Capability: selfRequestName},
				{From: []string{"pending"}, To: "approved", Capability: serviceDecideName},
				{From: []string{"pending"}, To: "rejected", Capability: serviceDecideName},
				{From: []string{"pending"}, To: "forwarded", Capability: serviceDecideName}}},
	}
	declared = append(declared, catalogDefinition())
	declared = append(declared, capacityEntities()...)
	declared = append(declared, agreementEntities()...)
	declared = append(declared, performanceEntities()...)
	declared = append(declared, payTypeEntities()...)
	declared = append(declared, payerEntities()...)
	declared = append(declared, payPlanEntities()...)
	declared = append(declared, salaryDeclaration(), settlementDeclaration(), departureWeComEntity())
	return append(declared, reminderEntities()...)
}
