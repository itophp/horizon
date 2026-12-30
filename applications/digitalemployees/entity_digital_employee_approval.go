package digitalemployees

import "horizon/foundation/kernel/capability/contracts"

func approvalMetadata() contracts.Entity {
	return contracts.Entity{
		Name:        approvalEntity,
		Domain:      "digitalEmployees",
		Table:       "digital_employee_approvals",
		Description: "Revocable approval to record new H01 samples for a single mail duty version.",
		Key:         "id",
		Attributes: []contracts.Attribute{
			{Name: "id", Kind: contracts.AttributeSystem, Type: contracts.TypeInteger, Required: true},
			{Name: "tenantId", Kind: contracts.AttributeSystem, Type: contracts.TypeString, Required: true},
			{Name: "dutyId", Kind: contracts.AttributeReference, Type: contracts.TypeReference, Required: true},
			{Name: "approvedBy", Kind: contracts.AttributeSystem, Type: contracts.TypeInteger, Required: true},
			{Name: "approvedAt", Kind: contracts.AttributeSystem, Type: contracts.TypeTimestamp, WithTimezone: true, Required: true},
			{Name: "revokedBy", Kind: contracts.AttributeSystem, Type: contracts.TypeInteger, Nullable: true},
			{Name: "revokedAt", Kind: contracts.AttributeSystem, Type: contracts.TypeTimestamp, WithTimezone: true, Nullable: true},
		},
		Relations: []contracts.Relation{
			{Name: "duty", Target: dutyEntity, Kind: "one", Via: "duty_id", Required: true},
			{Name: "tasks", Target: taskEntity, Kind: "many", Via: "digital_employee_tasks"},
		},
	}
}
