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

// Keep legacy settings snapshots pinned to their original order-only action.
func workspaceMenuContent(active ar.Expression, version string) ar.Node {
	key := fieldPath("event.operationKey")
	panel := componentNode("menu-order-workbench", "menu-order-panel", "$"+menuOrderData, viewProps{
		"saveLabelKey": "governance:menusSave",
	}, ar.EventBinding{
		Event: "save", Action: "invoke", Target: "navigation.menu.order@1.0.0",
		IdempotencyKey: &key, Payload: objectValue(mapping("orders", fieldPath("event.orders"))),
	}, ar.EventBinding{Event: "saved", Action: "refresh", Target: menuOrderData})
	panel.Layout.Data = []ar.DataSpec{{ID: menuOrderData, Provider: "navigation-menu", EnabledWhen: &active, NonBlocking: true}}
	if version == "1.0.8" {
		component := componentOf(panel)
		component.Version = "1.1"
		component.Props = viewProps{}
		component.Events[0].Target = "navigation.menu.order@2.0.0"
		component.Events[0].Payload = objectValue(
			mapping("revision", fieldPath("event.revision")), mapping("orders", fieldPath("event.orders")),
			mapping("domains", fieldPath("event.domains")), mapping("groups", fieldPath("event.groups")),
		)
		return browserCard("menu-order-card", "governance:menusTab", "governance:placement.hint", panel)
	}
	return browserCard("menu-order-card", "governance:menusTab", "governance:menusHint", panel)
}
