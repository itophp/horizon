package digitalemployees

import "horizon/foundation/kernel/capability/contracts"

func recordMetadata() contracts.Entity {
	return contracts.Entity{
		Name:        recordEntity,
		Domain:      "digitalEmployees",
		Table:       "digital_employee_records",
		Description: "Observation or due review recorded for a digital employee item.",
		Key:         "id",
		Attributes: []contracts.Attribute{
			{Name: "id", Kind: contracts.AttributeSystem, Type: contracts.TypeInteger, Required: true},
			{Name: "tenantId", Kind: contracts.AttributeSystem, Type: contracts.TypeString, Required: true},
			// duty_id scopes the item key. Only item_id is a direct pointer.
			{Name: "dutyId", Kind: contracts.AttributeSystem, Type: contracts.TypeInteger, Required: true},
			{Name: "itemId", Kind: contracts.AttributeReference, Type: contracts.TypeReference, Required: true},
			{Name: "kind", Kind: contracts.AttributeSystem, Type: contracts.TypeEnum, Required: true, Enum: []string{"signal", "review"}},
			{Name: "objectRef", Kind: contracts.AttributeSystem, Type: contracts.TypeString, Required: true},
			{Name: "eventKey", Kind: contracts.AttributeSystem, Type: contracts.TypeString, Required: true},
			{Name: "sample", Kind: contracts.AttributeSystem, Type: contracts.TypeString, Required: true},
			{Name: "observedAt", Kind: contracts.AttributeSystem, Type: contracts.TypeTimestamp, WithTimezone: true, Required: true},
			{Name: "reviewAt", Kind: contracts.AttributeSystem, Type: contracts.TypeTimestamp, WithTimezone: true, Nullable: true},
			{Name: "action", Kind: contracts.AttributeSystem, Type: contracts.TypeString, Required: true},
			{Name: "reason", Kind: contracts.AttributeSystem, Type: contracts.TypeString, Required: true},
			{Name: "gap", Kind: contracts.AttributeSystem, Type: contracts.TypeInteger, Nullable: true},
			{Name: "createdAt", Kind: contracts.AttributeSystem, Type: contracts.TypeTimestamp, WithTimezone: true, Required: true},
		},
		Relations: []contracts.Relation{
			{Name: "item", Target: itemEntity, Kind: "one", Via: "item_id", Required: true},
		},
	}
}
