package digitalemployees

import "horizon/foundation/kernel/capability/contracts"

func itemMetadata() contracts.Entity {
	return contracts.Entity{
		Name:        itemEntity,
		Domain:      "digitalEmployees",
		Table:       "digital_employee_items",
		Description: "Latest observation and review checkpoint for an object under a duty version.",
		Key:         "id",
		Attributes: []contracts.Attribute{
			{Name: "id", Kind: contracts.AttributeSystem, Type: contracts.TypeInteger, Required: true},
			{Name: "tenantId", Kind: contracts.AttributeSystem, Type: contracts.TypeString, Required: true},
			{Name: "dutyId", Kind: contracts.AttributeReference, Type: contracts.TypeReference, Required: true},
			{Name: "objectRef", Kind: contracts.AttributeBusiness, Type: contracts.TypeString, Required: true},
			{Name: "eventKey", Kind: contracts.AttributeBusiness, Type: contracts.TypeString, Required: true},
			{Name: "sample", Kind: contracts.AttributeBusiness, Type: contracts.TypeString, Required: true},
			{Name: "observedAt", Kind: contracts.AttributeBusiness, Type: contracts.TypeTimestamp, WithTimezone: true, Required: true},
			{Name: "reviewAt", Kind: contracts.AttributeBusiness, Type: contracts.TypeTimestamp, WithTimezone: true, Nullable: true},
			{Name: "reviewed", Kind: contracts.AttributeSystem, Type: contracts.TypeBoolean, Required: true},
			{Name: "action", Kind: contracts.AttributeSystem, Type: contracts.TypeString, Required: true},
			{Name: "reason", Kind: contracts.AttributeSystem, Type: contracts.TypeString, Required: true},
			{Name: "gap", Kind: contracts.AttributeSystem, Type: contracts.TypeInteger, Nullable: true, Description: "Shortfall based on verified available stock. Unknown when absent."},
			{Name: "createdAt", Kind: contracts.AttributeSystem, Type: contracts.TypeTimestamp, WithTimezone: true, Required: true},
		},
		Relations: []contracts.Relation{
			{Name: "duty", Target: dutyEntity, Kind: "one", Via: "duty_id", Required: true},
			{Name: "records", Target: recordEntity, Kind: "many", Via: "digital_employee_records"},
			{Name: "tasks", Target: taskEntity, Kind: "many", Via: "digital_employee_tasks"},
			{Name: "receipts", Target: receiptEntity, Kind: "many", Via: "digital_employee_receipts"},
		},
	}
}
