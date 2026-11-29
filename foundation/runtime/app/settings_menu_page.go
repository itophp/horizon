package app

import (
	ar "horizon/foundation/kernel/applicationruntime"
	"horizon/foundation/system/navigation"
)

const menuOrderData = "_navigationMenus"

// workspaceMenuProviders binds the read projection and registers the trusted
// component contract for the ordering panel. The capability name is the
// permission point; Gateway rechecks every call.
func workspaceMenuProviders(version string) []ar.Provider {
	navigation.RegisterMenuUIContract()
	provider := ar.Provider{ID: "navigation-menu", Capability: ar.Ref("navigation.menu.read"), KeyField: "key", Pagination: "none"}
	if version != "1.0.6" {
		provider.ResultPath = "items"
	}
	return []ar.Provider{provider}
}

// workspaceMenuContent renders the ordering-only management list. Menu items
// come from the projected application catalog; the panel persists positions
// through the atomic ordering capability and never stores menu content.
func workspaceMenuContent(active ar.Expression) ar.Node {
	key := fieldPath("event.operationKey")
	panel := componentNode("menu-order-workbench", "menu-order-panel", "$"+menuOrderData, viewProps{
		"saveLabelKey": "governance:menusSave",
	}, ar.EventBinding{
		Event: "save", Action: "invoke", Target: "navigation.menu.order@1.0.0",
		IdempotencyKey: &key, Payload: objectValue(mapping("orders", fieldPath("event.orders"))),
	}, ar.EventBinding{Event: "saved", Action: "refresh", Target: menuOrderData})
	panel.Layout.Data = []ar.DataSpec{{ID: menuOrderData, Provider: "navigation-menu", EnabledWhen: &active, NonBlocking: true}}
	return browserCard("menu-order-card", "governance:menusTab", "governance:menusHint", panel)
}
