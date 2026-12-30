package digitalemployees

import "horizon/foundation/kernel/capability/contracts"

func dutyMetadata() contracts.Entity {
	return contracts.Entity{
		Name:        dutyEntity,
		Domain:      "digitalEmployees",
		Table:       "digital_employee_duties",
		Description: "Published duty version for an employee and a synthetic event source.",
		Key:         "id",
		Attributes: []contracts.Attribute{
			{Name: "id", Kind: contracts.AttributeSystem, Type: contracts.TypeInteger, Required: true},
			{Name: "tenantId", Kind: contracts.AttributeSystem, Type: contracts.TypeString, Required: true},
			{Name: "employeeId", Kind: contracts.AttributeReference, Type: contracts.TypeReference, Required: true},
			{Name: "source", Kind: contracts.AttributeBusiness, Type: contracts.TypeEnum, Required: true, Enum: []string{"mail", "order"}},
			{Name: "version", Kind: contracts.AttributeSystem, Type: contracts.TypeInteger, Required: true},
			{Name: "goal", Kind: contracts.AttributeBusiness, Type: contracts.TypeString, Required: true},
			{Name: "criteria", Kind: contracts.AttributeBusiness, Type: contracts.TypeString, Required: true},
			{Name: "agentRef", Kind: contracts.AttributeBusiness, Type: contracts.TypeString, Required: true},
			{Name: "enabled", Kind: contracts.AttributeSystem, Type: contracts.TypeBoolean, Required: true, Description: "Trigger flag changed independently of publication."},
			{Name: "createdAt", Kind: contracts.AttributeSystem, Type: contracts.TypeTimestamp, WithTimezone: true, Required: true},
		},
		Relations: []contracts.Relation{
			{Name: "employee", Target: employeeEntity, Kind: "one", Via: "employee_id", Required: true},
			{Name: "items", Target: itemEntity, Kind: "many", Via: "digital_employee_items"},
			{Name: "approvals", Target: approvalEntity, Kind: "many", Via: "digital_employee_approvals"},
			{Name: "tasks", Target: taskEntity, Kind: "many", Via: "digital_employee_tasks"},
		},
	}
}
