package hr

import c "horizon/foundation/kernel/capability/contracts"

const (
	agreementEntity     = "hr_agreement"
	agreementFileEntity = "hr_agreement_document"
)

func agreementEntities() []c.Entity {
	field := func(name string, kind c.AttributeKind, typ c.AttributeType) c.Attribute {
		return c.Attribute{Name: name, Kind: kind, Type: typ, Required: true}
	}
	ref := func(name string) c.Attribute { return field(name, c.AttributeReference, c.TypeReference) }
	relation := func(name, target, via string, required bool) c.Relation {
		return c.Relation{Name: name, Target: target, Kind: "one", Via: via, Required: required}
	}
	date := func(name string, required bool) c.Attribute {
		return c.Attribute{Name: name, Kind: c.AttributeBusiness, Type: c.TypeDate, Required: required, Nullable: !required}
	}
	tenant := field("tenantId", c.AttributeSystem, c.TypeString)
	created := field("createdAt", c.AttributeSystem, c.TypeTimestamp)
	return []c.Entity{
		{Name: agreementEntity, Domain: "hr", Table: "hr_agreements", Key: "id", Description: "One proposed or signed version of an employee agreement.",
			Attributes: []c.Attribute{
				field("id", c.AttributeSystem, c.TypeString), tenant, ref("employeeId"), ref("ownerId"),
				{Name: "previousId", Kind: c.AttributeReference, Type: c.TypeReference, Nullable: true},
				field("revision", c.AttributeSystem, c.TypeInteger), field("assignmentRevision", c.AttributeSystem, c.TypeInteger),
				{Name: "kind", Kind: c.AttributeBusiness, Type: c.TypeEnum, Required: true, Enum: []string{"sign", "renew", "amend", "terminate"}},
				{Name: "stage", Kind: c.AttributeState, Type: c.TypeEnum, Required: true, Enum: []string{"draft", "preview", "submitted", "applied", "cancelled"}},
				{Name: "agreementNo", Kind: c.AttributeBusiness, Type: c.TypeString, Required: true, Sensitive: true},
				field("category", c.AttributeBusiness, c.TypeString), field("employer", c.AttributeBusiness, c.TypeString),
				date("startDate", true), date("endDate", false), date("effectiveDate", true), date("signedDate", false), date("terminatedOn", false),
				{Name: "note", Kind: c.AttributeBusiness, Type: c.TypeString, Required: true, Sensitive: true},
				{Name: "assignment", Kind: c.AttributeBusiness, Type: c.TypeJSON, Shape: "object", Required: true, Sensitive: true},
				{Name: "approval", Kind: c.AttributeBusiness, Type: c.TypeJSON, Shape: "object", Required: true, Sensitive: true},
				{Name: "history", Kind: c.AttributeBusiness, Type: c.TypeJSON, Shape: "array", Required: true, Sensitive: true}, created,
			},
			Relations: []c.Relation{relation("employee", employee, "employee_id", true), relation("owner", "account", "owner_id", true), relation("previous", agreementEntity, "previous_id", false)},
			States:    []c.State{{Name: "draft"}, {Name: "preview"}, {Name: "submitted"}, {Name: "applied", Terminal: true}, {Name: "cancelled", Terminal: true}},
			Transitions: []c.Transition{
				{To: "draft", Capability: agRequest}, {From: []string{"draft", "submitted"}, To: "preview", Capability: agStore},
				{From: []string{"preview"}, To: "submitted", Capability: agReserve}, {From: []string{"submitted"}, To: "draft", Capability: agRelease},
				{From: []string{"submitted"}, To: "applied", Capability: agRecord}, {From: []string{"draft", "preview", "submitted"}, To: "cancelled", Capability: agCancel},
			}},
		{Name: agreementFileEntity, Domain: "hr", Table: "hr_agreement_documents", Key: "id", Description: "A controlled original for a specific agreement version.",
			Attributes: []c.Attribute{field("id", c.AttributeSystem, c.TypeInteger), tenant, ref("agreementId"), ref("fileId"), created},
			Relations:  []c.Relation{relation("agreement", agreementEntity, "agreement_id", true), relation("file", "file", "file_id", true)}},
	}
}
