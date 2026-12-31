package digitalemployees

import "horizon/foundation/kernel/capability/contracts"

func draftMetadata() contracts.Entity {
	return contracts.Entity{
		Name: draftEntity, Domain: "digitalEmployees", Table: "digital_employee_drafts", Description: "Isolated review copy of a successful execution.", Key: "runId",
		Attributes: []contracts.Attribute{
			{Name: "runId", Kind: contracts.AttributeReference, Type: contracts.TypeReference, Required: true},
			{Name: "tenantId", Kind: contracts.AttributeSystem, Type: contracts.TypeString, Required: true},
			{Name: "content", Kind: contracts.AttributeBusiness, Type: contracts.TypeString, Required: true},
			{Name: "review", Kind: contracts.AttributeBusiness, Type: contracts.TypeString, Required: true},
			{Name: "note", Kind: contracts.AttributeBusiness, Type: contracts.TypeString, Required: true},
			{Name: "reviewedBy", Kind: contracts.AttributeSystem, Type: contracts.TypeInteger},
			{Name: "reviewedAt", Kind: contracts.AttributeSystem, Type: contracts.TypeTimestamp, WithTimezone: true},
			{Name: "createdAt", Kind: contracts.AttributeSystem, Type: contracts.TypeTimestamp, Required: true, WithTimezone: true},
		},
		Relations: []contracts.Relation{
			{Name: "run", Target: runEntity, Kind: "one", Via: "run_id", Required: true},
		},
	}
}
