package navigation

import "horizon/foundation/kernel/capability/contracts"

// menuOrderEntity mirrors runtime_menu_orders: one persisted display position
// per menu identifier. The table stores no menu content; menu items come from
// the application catalog at runtime.
func menuOrderEntity() contracts.Entity {
	return contracts.Entity{
		Name:        "runtime_menu_order",
		Domain:      "settings",
		Table:       "runtime_menu_orders",
		Description: "A tenant display position for one application-provided menu identifier; stores no menu content.",
		Key:         "id",
		Attributes: []contracts.Attribute{
			{Name: "id", Kind: contracts.AttributeSystem, Type: contracts.TypeInteger, Required: true},
			{Name: "tenantId", Kind: contracts.AttributeSystem, Type: contracts.TypeString, Required: true},
			{Name: "menuId", Kind: contracts.AttributeBusiness, Type: contracts.TypeString, Required: true,
				Description: "Stable menu identifier in application/page form."},
			{Name: "sortValue", Kind: contracts.AttributeBusiness, Type: contracts.TypeInteger, Required: true,
				Description: "Ascending display position; items without a row keep the catalog default order."},
			{Name: "updatedBy", Kind: contracts.AttributeSystem, Type: contracts.TypeInteger, Required: true},
			{Name: "updatedAt", Kind: contracts.AttributeSystem, Type: contracts.TypeTimestamp, Required: true},
		},
	}
}
