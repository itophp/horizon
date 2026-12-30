package navigation

import "horizon/foundation/kernel/capability/contracts"

func homeLayoutEntity() contracts.Entity {
	return contracts.Entity{
		Name: homeLayoutEntityName, Domain: "settings", Table: "runtime_home_layouts", Key: "id",
		Description: "The ordered home widgets and sizes saved by one account for its current work identity.",
		Attributes: []contracts.Attribute{
			{Name: "id", Kind: contracts.AttributeSystem, Type: contracts.TypeInteger, Required: true},
			{Name: "tenantId", Kind: contracts.AttributeSystem, Type: contracts.TypeString, Required: true},
			{Name: "accountId", Kind: contracts.AttributeSystem, Type: contracts.TypeInteger, Required: true},
			{Name: "identityBindingId", Kind: contracts.AttributeSystem, Type: contracts.TypeString, Required: true},
			{Name: "actingOrganizationId", Kind: contracts.AttributeSystem, Type: contracts.TypeInteger, Required: true},
			{Name: "portal", Kind: contracts.AttributeSystem, Type: contracts.TypeString, Required: true},
			{Name: "items", Kind: contracts.AttributeBusiness, Type: contracts.TypeJSON, Shape: "array", Required: true,
				Description: "Widget key, version and size per entry. An empty array is a saved empty home."},
			{Name: "revision", Kind: contracts.AttributeSystem, Type: contracts.TypeInteger, Required: true},
		},
	}
}
