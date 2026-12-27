package attendance

import c "horizon/foundation/kernel/capability/contracts"

const requestEntity = "attendance_request"

func requestEntities() []c.Entity {
	ref := func(name string) c.Attribute {
		return c.Attribute{Name: name, Kind: c.AttributeReference, Type: c.TypeReference, Required: true}
	}
	biz := func(name string, t c.AttributeType) c.Attribute {
		return c.Attribute{Name: name, Kind: c.AttributeBusiness, Type: t, Required: true}
	}
	sys := func(name string, t c.AttributeType) c.Attribute {
		return c.Attribute{Name: name, Kind: c.AttributeSystem, Type: t, Required: true}
	}
	return []c.Entity{{Name: requestEntity, Domain: "attendance", Table: "attendance_requests", Key: "id", Description: "An employee's day-specific request bound to a verified approval preview.",
		Attributes: []c.Attribute{
			sys("id", c.TypeInteger), sys("tenantId", c.TypeString), ref("organizationId"), ref("employeeId"), ref("applicantId"),
			biz("day", c.TypeDate),
			{Name: "kind", Kind: c.AttributeBusiness, Type: c.TypeEnum, Required: true, Enum: requestKinds},
			{Name: "period", Kind: c.AttributeBusiness, Type: c.TypeEnum, Required: true, Enum: []string{"am", "pm", "full"}},
			biz("direction", c.TypeString), biz("punchTime", c.TypeString), biz("exempt", c.TypeBoolean),
			{Name: "reason", Kind: c.AttributeBusiness, Type: c.TypeString, Required: true, Sensitive: true},
			{Name: "approval", Kind: c.AttributeBusiness, Type: c.TypeJSON, Shape: "object", Required: true, Sensitive: true},
			{Name: "stage", Kind: c.AttributeState, Type: c.TypeEnum, Required: true, Enum: []string{"preview", "submitted"}},
			sys("revision", c.TypeInteger), {Name: "submissionKey", Kind: c.AttributeSystem, Type: c.TypeString, Nullable: true, Sensitive: true}, sys("createdAt", c.TypeTimestamp),
		},
		Relations: []c.Relation{
			{Name: "organization", Kind: "one", Target: "organization", Via: "organization_id", Required: true},
			{Name: "employee", Kind: "one", Target: "hr_employee", Via: "employee_id", Required: true},
			{Name: "applicant", Kind: "one", Target: "account", Via: "applicant_id", Required: true},
		},
		States:      []c.State{{Name: "preview"}, {Name: "submitted"}},
		Transitions: []c.Transition{{To: "preview", Capability: requestStore}, {From: []string{"preview"}, To: "submitted", Capability: requestReserve}, {From: []string{"submitted"}, To: "preview", Capability: requestRelease}},
	}}
}
