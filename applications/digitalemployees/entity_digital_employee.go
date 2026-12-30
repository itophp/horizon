package digitalemployees

import "horizon/foundation/kernel/capability/contracts"

func employeeMetadata() contracts.Entity {
	return contracts.Entity{
		Name:        employeeEntity,
		Domain:      "digitalEmployees",
		Table:       "digital_employees",
		Description: "A digital employee profile with a named business owner and scope.",
		Key:         "id",
		Attributes: []contracts.Attribute{
			{Name: "id", Kind: contracts.AttributeSystem, Type: contracts.TypeInteger, Required: true},
			{Name: "tenantId", Kind: contracts.AttributeSystem, Type: contracts.TypeString, Required: true},
			{Name: "name", Kind: contracts.AttributeBusiness, Type: contracts.TypeString, Required: true},
			{Name: "role", Kind: contracts.AttributeBusiness, Type: contracts.TypeString, Required: true},
			{Name: "owner", Kind: contracts.AttributeBusiness, Type: contracts.TypeString, Required: true, Description: "Business contact, not an execution identity."},
			{Name: "scope", Kind: contracts.AttributeBusiness, Type: contracts.TypeString, Required: true},
			{Name: "revision", Kind: contracts.AttributeSystem, Type: contracts.TypeInteger, Required: true},
			{Name: "createdAt", Kind: contracts.AttributeSystem, Type: contracts.TypeTimestamp, WithTimezone: true, Required: true},
		},
		Relations: []contracts.Relation{
			{Name: "duties", Target: dutyEntity, Kind: "many", Via: "digital_employee_duties"},
		},
	}
}
