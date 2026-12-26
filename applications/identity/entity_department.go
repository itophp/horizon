package identityapp

import "horizon/foundation/kernel/capability/contracts"

// departmentEntity mirrors identity_departments.
func departmentEntity() contracts.Entity {
	return contracts.Entity{
		Name:        "department",
		Domain:      "identity",
		Table:       "identity_departments",
		Description: "An organizational unit with account memberships in its tenant.",
		Key:         "id",
		Attributes: []contracts.Attribute{
			{Name: "id", Kind: contracts.AttributeSystem, Type: contracts.TypeInteger, Required: true},
			{Name: "organizationId", Kind: contracts.AttributeReference, Type: contracts.TypeReference, Required: true},
			{Name: "parentId", Kind: contracts.AttributeReference, Type: contracts.TypeReference, Nullable: true},
			{Name: "name", Kind: contracts.AttributeBusiness, Type: contracts.TypeString, Required: true},
			{Name: "code", Kind: contracts.AttributeBusiness, Type: contracts.TypeString, Required: true},
			{Name: "wecomCorpKey", Kind: contracts.AttributeSystem, Type: contracts.TypeString, Nullable: true, Sensitive: true},
			{Name: "wecomDepartmentId", Kind: contracts.AttributeBusiness, Type: contracts.TypeInteger, Nullable: true},
			{Name: "manager", Kind: contracts.AttributeBusiness, Type: contracts.TypeString, Required: true},
			{Name: "status", Kind: contracts.AttributeBusiness, Type: contracts.TypeEnum, Required: true,
				Enum: []string{"active", "inactive"}},
			{Name: "description", Kind: contracts.AttributeBusiness, Type: contracts.TypeString, Required: true},
		},
		Relations: []contracts.Relation{
			{Name: "members", Target: "account", Kind: "many", Via: "identity_department_memberships"},
			{Name: "organization", Target: "organization", Kind: "one", Via: "organization_id", Required: true},
			{Name: "parent", Target: "department", Kind: "one", Via: "parent_id", Required: false},
		},
	}
}
