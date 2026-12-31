package digitalemployees

import "horizon/foundation/kernel/capability/contracts"

func runMetadata() contracts.Entity {
	return contracts.Entity{
		Name: runEntity, Domain: "digitalEmployees", Table: "digital_employee_runs", Description: "A single execution, including its frozen plan, delegated identity and observed agent outputs.", Key: "id",
		Attributes: []contracts.Attribute{
			{Name: "id", Kind: contracts.AttributeSystem, Type: contracts.TypeInteger, Required: true},
			{Name: "tenantId", Kind: contracts.AttributeSystem, Type: contracts.TypeString, Required: true},
			{Name: "postId", Kind: contracts.AttributeReference, Type: contracts.TypeReference, Required: true},
			{Name: "revision", Kind: contracts.AttributeSystem, Type: contracts.TypeInteger, Required: true},
			{Name: "config", Kind: contracts.AttributeBusiness, Type: contracts.TypeJSON, Required: true, Shape: "object"},
			{Name: "agents", Kind: contracts.AttributeBusiness, Type: contracts.TypeJSON, Required: true, Shape: "array"},
			{Name: "actorId", Kind: contracts.AttributeSystem, Type: contracts.TypeInteger, Required: true},
			{Name: "bindingId", Kind: contracts.AttributeSystem, Type: contracts.TypeString, Required: true},
			{Name: "triggerKind", Kind: contracts.AttributeSystem, Type: contracts.TypeString, Required: true},
			{Name: "reason", Kind: contracts.AttributeBusiness, Type: contracts.TypeString, Required: true},
			{Name: "observationDigest", Kind: contracts.AttributeSystem, Type: contracts.TypeString, Required: true},
			{Name: "triggerDepth", Kind: contracts.AttributeSystem, Type: contracts.TypeInteger, Required: true},
			{Name: "eventKey", Kind: contracts.AttributeSystem, Type: contracts.TypeString, Required: true},
			{Name: "objectRef", Kind: contracts.AttributeSystem, Type: contracts.TypeString, Required: true},
			{Name: "observedAt", Kind: contracts.AttributeSystem, Type: contracts.TypeTimestamp, WithTimezone: true},
			{Name: "nextScanAt", Kind: contracts.AttributeSystem, Type: contracts.TypeTimestamp, WithTimezone: true},
			{Name: "reviewAt", Kind: contracts.AttributeSystem, Type: contracts.TypeTimestamp, WithTimezone: true},
			{Name: "state", Kind: contracts.AttributeSystem, Type: contracts.TypeString, Required: true},
			{Name: "steps", Kind: contracts.AttributeBusiness, Type: contracts.TypeJSON, Required: true, Shape: "array"},
			{Name: "failure", Kind: contracts.AttributeSystem, Type: contracts.TypeString, Required: true},
			{Name: "createdAt", Kind: contracts.AttributeSystem, Type: contracts.TypeTimestamp, Required: true, WithTimezone: true},
			{Name: "startedAt", Kind: contracts.AttributeSystem, Type: contracts.TypeTimestamp, WithTimezone: true},
			{Name: "updatedAt", Kind: contracts.AttributeSystem, Type: contracts.TypeTimestamp, Required: true, WithTimezone: true},
		},
		Relations: []contracts.Relation{
			{Name: "post", Target: postEntity, Kind: "one", Via: "post_id", Required: true},
		},
	}
}
