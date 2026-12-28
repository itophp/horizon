package navigation

import "horizon/foundation/kernel/capability/contracts"

func menuVisitEntity() contracts.Entity {
	return contracts.Entity{
		Name: menuVisit, Domain: "settings", Table: "runtime_menu_visits", Key: "id",
		Description: "Daily activations of one visible menu for the signed-in account and active work identity.",
		Attributes: []contracts.Attribute{
			{Name: "id", Kind: contracts.AttributeSystem, Type: contracts.TypeInteger, Required: true},
			{Name: "tenantId", Kind: contracts.AttributeSystem, Type: contracts.TypeString, Required: true},
			{Name: "accountId", Kind: contracts.AttributeSystem, Type: contracts.TypeInteger, Required: true},
			{Name: "identityBindingId", Kind: contracts.AttributeSystem, Type: contracts.TypeString, Required: true},
			{Name: "actingOrganizationId", Kind: contracts.AttributeSystem, Type: contracts.TypeInteger, Required: true},
			{Name: "portal", Kind: contracts.AttributeSystem, Type: contracts.TypeString, Required: true},
			{Name: "visitedOn", Kind: contracts.AttributeSystem, Type: contracts.TypeDate, Required: true},
			{Name: "menuId", Kind: contracts.AttributeBusiness, Type: contracts.TypeString, Required: true},
			{Name: "visitCount", Kind: contracts.AttributeSystem, Type: contracts.TypeInteger, Required: true},
			{Name: "lastVisitedAt", Kind: contracts.AttributeSystem, Type: contracts.TypeTimestamp, Required: true},
		},
	}
}
