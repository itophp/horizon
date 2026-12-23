package identityapp

import "horizon/foundation/kernel/capability/contracts"

func reportingEntity(supervisor bool) contracts.Entity {
	e := contracts.Entity{Name: "identity_department_manager", Domain: "identity", Table: "identity_department_managers", Key: "id", Description: "Account responsible for one tenant department.",
		Attributes: []contracts.Attribute{
			{Name: "id", Kind: contracts.AttributeSystem, Type: contracts.TypeInteger, Required: true},
			{Name: "departmentId", Kind: contracts.AttributeReference, Type: contracts.TypeReference, Required: true},
		},
		Relations: []contracts.Relation{{Name: "department", Target: "department", Kind: "one", Via: "department_id", Required: true}},
	}
	account := func(name, column string) {
		e.Attributes = append(e.Attributes, contracts.Attribute{Name: name + "Id", Kind: contracts.AttributeReference, Type: contracts.TypeReference, Required: true})
		e.Relations = append(e.Relations, contracts.Relation{Name: name, Target: "account", Kind: "one", Via: column, Required: true})
	}
	if supervisor {
		e.Name = "identity_assignment_supervisor"
		e.Table = "identity_assignment_supervisors"
		e.Description = "Direct supervisor of a specific department assignment."
		account("account", "account_id")
		account("supervisorAccount", "supervisor_account_id")
	} else {
		account("managerAccount", "manager_account_id")
	}
	return e
}
