package navigation

import "horizon/foundation/kernel/capability/contracts"

func menuPlacementEntity() contracts.Entity {
	return contracts.Entity{
		Name: "runtime_menu_placement", Domain: "settings", Table: "runtime_menu_placements",
		Description: "Versioned tenant overrides for menu placement and group presentation.",
		Key:         "tenantId",
		Attributes: []contracts.Attribute{
			{Name: "tenantId", Kind: contracts.AttributeSystem, Type: contracts.TypeString, Required: true},
			{Name: "placements", Kind: contracts.AttributeBusiness, Type: contracts.TypeJSON, Shape: "object", Required: true},
			{Name: "revision", Kind: contracts.AttributeSystem, Type: contracts.TypeInteger, Required: true},
			{Name: "updatedBy", Kind: contracts.AttributeSystem, Type: contracts.TypeInteger, Required: true},
			{Name: "updatedAt", Kind: contracts.AttributeSystem, Type: contracts.TypeTimestamp, Required: true},
		},
	}
}
