package identityapp

import c "horizon/foundation/kernel/capability/contracts"

func wecomAccountEntity() c.Entity {
	return c.Entity{Name: "identity_wecom_account", Domain: "identity", Table: "identity_wecom_accounts", Key: "id",
		Description: "Verified enterprise member identity and department numbers for approval delivery.",
		Attributes: []c.Attribute{
			{Name: "id", Kind: c.AttributeSystem, Type: c.TypeInteger, Required: true},
			{Name: "tenantId", Kind: c.AttributeSystem, Type: c.TypeString, Required: true},
			{Name: "accountId", Kind: c.AttributeReference, Type: c.TypeReference, Required: true},
			{Name: "corpKey", Kind: c.AttributeSystem, Type: c.TypeString, Required: true, Sensitive: true},
			{Name: "wecomUserid", Kind: c.AttributeBusiness, Type: c.TypeString, Required: true, Sensitive: true},
			{Name: "mainDepartmentId", Kind: c.AttributeReference, Type: c.TypeReference, Nullable: true},
			{Name: "departmentIds", Kind: c.AttributeBusiness, Type: c.TypeJSON, Shape: "array", Required: true, Sensitive: true},
		}, Relations: []c.Relation{{Name: "mainDepartment", Target: "department", Kind: "one", Via: "main_department_id"}, {Name: "account", Target: "account", Kind: "one", Via: "account_id", Required: true}}}
}
