package digitalemployees

import "horizon/foundation/kernel/capability/contracts"

func postMetadata() contracts.Entity {
	return contracts.Entity{
		Name: postEntity, Domain: "digitalEmployees", Table: "digital_employee_posts", Description: "A versioned digital employee role and its delegated execution identity.", Key: "id",
		Attributes: []contracts.Attribute{
			{Name: "enabledAt", Kind: contracts.AttributeSystem, Type: contracts.TypeTimestamp, WithTimezone: true},
			{Name: "nextPollAt", Kind: contracts.AttributeSystem, Type: contracts.TypeTimestamp, WithTimezone: true},
			{Name: "id", Kind: contracts.AttributeSystem, Type: contracts.TypeInteger, Required: true},
			{Name: "tenantId", Kind: contracts.AttributeSystem, Type: contracts.TypeString, Required: true},
			{Name: "revision", Kind: contracts.AttributeSystem, Type: contracts.TypeInteger, Required: true},
			{Name: "config", Kind: contracts.AttributeBusiness, Type: contracts.TypeJSON, Required: true, Shape: "object"},
			{Name: "agents", Kind: contracts.AttributeBusiness, Type: contracts.TypeJSON, Required: true, Shape: "array"},
			{Name: "enabled", Kind: contracts.AttributeSystem, Type: contracts.TypeBoolean, Required: true},
			{Name: "actorId", Kind: contracts.AttributeSystem, Type: contracts.TypeInteger, Required: true},
			{Name: "bindingId", Kind: contracts.AttributeSystem, Type: contracts.TypeString, Required: true},
		},
		Relations: []contracts.Relation{
			{Name: "runs", Target: runEntity, Kind: "many", Via: "digital_employee_runs"},
		},
	}
}
