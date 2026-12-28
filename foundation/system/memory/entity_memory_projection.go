package memory

import "horizon/foundation/kernel/capability/contracts"

func memoryProjectionEntity() contracts.Entity {
	return contracts.Entity{Name: "memory_projection", Domain: "memory", Table: "memory_projection_queue", Key: "id", Description: "A source record awaiting execution metadata projection.", Attributes: []contracts.Attribute{
		{Name: "id", Kind: contracts.AttributeSystem, Type: contracts.TypeInteger, Required: true},
		{Name: "tenantId", Kind: contracts.AttributeSystem, Type: contracts.TypeString, Required: true},
		{Name: "sourceKind", Kind: contracts.AttributeSystem, Type: contracts.TypeEnum, Required: true, Enum: []string{"invocation", "run"}},
		{Name: "sourceId", Kind: contracts.AttributeSystem, Type: contracts.TypeInteger, Required: true},
	}}
}
