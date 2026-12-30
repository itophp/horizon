package digitalemployees

import "horizon/foundation/kernel/capability/contracts"

func receiptMetadata() contracts.Entity {
	return contracts.Entity{
		Name:        receiptEntity,
		Domain:      "digitalEmployees",
		Table:       "digital_employee_receipts",
		Description: "Original trial ledger entry shared by tasks for the same synthetic mail attachment within a tenant.",
		Key:         "id",
		Attributes: []contracts.Attribute{
			{Name: "id", Kind: contracts.AttributeSystem, Type: contracts.TypeInteger, Required: true},
			{Name: "tenantId", Kind: contracts.AttributeSystem, Type: contracts.TypeString, Required: true},
			{Name: "itemId", Kind: contracts.AttributeReference, Type: contracts.TypeReference, Required: true},
			{Name: "objectRef", Kind: contracts.AttributeSystem, Type: contracts.TypeString, Required: true},
			{Name: "part", Kind: contracts.AttributeSystem, Type: contracts.TypeInteger, Required: true},
			{Name: "sample", Kind: contracts.AttributeSystem, Type: contracts.TypeString, Required: true},
			{Name: "eventKey", Kind: contracts.AttributeSystem, Type: contracts.TypeString, Required: true},
			{Name: "automatic", Kind: contracts.AttributeSystem, Type: contracts.TypeBoolean, Required: true},
			{Name: "actorId", Kind: contracts.AttributeSystem, Type: contracts.TypeInteger, Required: true},
			{Name: "createdAt", Kind: contracts.AttributeSystem, Type: contracts.TypeTimestamp, WithTimezone: true, Required: true},
		},
		Relations: []contracts.Relation{
			{Name: "item", Target: itemEntity, Kind: "one", Via: "item_id", Required: true},
			{Name: "tasks", Target: taskEntity, Kind: "many", Via: "digital_employee_tasks"},
		},
	}
}
