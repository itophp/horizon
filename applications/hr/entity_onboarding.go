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
	return []c.Entity{
		{Name: onboarding, Domain: "hr", Table: "hr_onboardings", Key: "id", Description: "Candidate dossier and its current approval round. The approval center owns the decision.",
			Attributes: []c.Attribute{
				field("id", c.AttributeSystem, c.TypeString), tenant, ref("organizationId", false), ref("ownerId", false), ref("departmentId", true),
				field("revision", c.AttributeSystem, c.TypeInteger),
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
		{Name: employee, Domain: "hr", Table: "hr_employees", Key: "id", Description: "Confirmed employee and the independently recoverable directory and login provisioning receipt.",
			Attributes: []c.Attribute{key, tenant, ref("onboardingId", false), {Name: "employeeNo", Kind: c.AttributeBusiness, Type: c.TypeString, Required: true, Sensitive: true},
				field("actualDate", c.AttributeBusiness, c.TypeDate), ref("confirmedBy", false), field("confirmedAt", c.AttributeSystem, c.TypeTimestamp), ref("accountId", true), data("provision", "object")},
			Relations: []c.Relation{relation("onboarding", onboarding, "onboarding_id", true), relation("confirmedByAccount", "account", "confirmed_by", true), relation("account", "account", "account_id", false)}},
		{Name: document, Domain: "hr", Table: "hr_documents", Key: "id", Description: "A private file bound to one HR dossier.",
			Attributes: []c.Attribute{key, tenant, ref("onboardingId", false), ref("fileId", false), field("category", c.AttributeBusiness, c.TypeString), created,
				{Name: "verification", Kind: c.AttributeState, Type: c.TypeEnum, Required: true, Enum: []string{"pending", "verified", "replace"}}, ref("verifiedBy", true),
				{Name: "verifiedAt", Kind: c.AttributeSystem, Type: c.TypeTimestamp, Nullable: true}},
			Relations:   []c.Relation{relation("onboarding", onboarding, "onboarding_id", true), relation("file", "file", "file_id", true), relation("verifier", "account", "verified_by", false)},
			States:      []c.State{{Name: "pending"}, {Name: "verified"}, {Name: "replace"}},
			Transitions: []c.Transition{{To: "pending", Capability: uploadName}, {From: []string{"pending", "replace"}, To: "verified", Capability: inspectName}, {From: []string{"pending", "verified"}, To: "replace", Capability: inspectName}}},
	}
}
