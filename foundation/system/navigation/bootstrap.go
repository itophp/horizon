package navigation

import (
	"context"
	"encoding/json"
	"slices"

	ar "horizon/foundation/kernel/applicationruntime"
	"horizon/foundation/kernel/capability/contracts"
	"horizon/foundation/system/identity"
)

const BootstrapVersion = "3.0.0"

// Bootstrap carries the authorized navigation index without page definitions.
type Bootstrap struct {
	Items     []MenuItem `json:"items"`
	Routes    []Route    `json:"routes"`
	Revision  string     `json:"revision,omitempty"`
	Shortcuts []string   `json:"shortcuts,omitzero"`
}

type MenuItem struct {
	Key                 string            `json:"key"`
	ApplicationID       string            `json:"applicationId"`
	ApplicationLabelKey string            `json:"applicationLabelKey"`
	LabelKey            string            `json:"labelKey"`
	Icon                string            `json:"icon"`
	Route               string            `json:"route"`
	Sort                int               `json:"sort"`
	Label               *ar.LocaleMessage `json:"label,omitempty"`
	ApplicationLabel    *ar.LocaleMessage `json:"applicationLabel,omitempty"`
	Position            *MenuPosition     `json:"position,omitempty"`
	BadgeSource         *BadgeSource      `json:"badgeSource,omitempty"`
}

type BadgeSource struct {
	MetadataVersion string             `json:"metadataVersion"`
	Badge           ar.NavigationBadge `json:"badge"`
	Provider        BadgeProvider      `json:"provider"`
	Label           *ar.LocaleMessage  `json:"label,omitempty"`
}

type BadgeProvider struct {
	ID         string           `json:"id"`
	Capability ar.CapabilityRef `json:"capability"`
	Permission string           `json:"permission"`
	Input      []BadgeInput     `json:"input"`
	ResultPath string           `json:"resultPath"`
}

type BadgeInput struct {
	Target  string `json:"target"`
	Literal string `json:"literal"`
}

type Route struct {
	ApplicationID string            `json:"applicationId"`
	PageID        string            `json:"pageId"`
	Route         string            `json:"route"`
	TitleKey      string            `json:"titleKey"`
	Title         *ar.LocaleMessage `json:"title,omitempty"`
}

func runtimeCatalogEntities() []string {
	return []string{"runtime_application_head", "runtime_application_version", "runtime_application_state", "runtime_installation"}
}

func bootstrapDefinition() contracts.Definition {
	d := menuReadDefinition()
	d.Version = "2.0.0"
	d.Title = "Read console navigation"
	d.Description = "Return menus in display order and the signed-in account's authorized Runtime routes. Resolve page definitions only when needed."
	d.Permission = ""
	d.Authorization = contracts.AuthorizationAuthenticated
	d.Layer = contracts.LayerAtomic
	d.Entities = append(d.Entities, runtimeCatalogEntities()...)
	d.Reads = d.Entities
	d.AllowedOrigins = []contracts.Origin{contracts.OriginHumanUI, contracts.OriginAgent}
	d.Tags = []string{"navigation", "read", contracts.OrganizationScopedTag}
	d.Output = bootstrapSchema(d.Output.Properties["items"].Items)
	return d
}

func bootstrapSchema(menu *contracts.Schema) *contracts.Schema {
	text := &contracts.Schema{Type: "string"}
	object := func(properties map[string]*contracts.Schema, required ...string) *contracts.Schema {
		return contracts.Object(properties, required...)
	}
	list := func(items *contracts.Schema) *contracts.Schema { return &contracts.Schema{Type: "array", Items: items} }
	message := object(map[string]*contracts.Schema{"key": text, "en": text, "zhCN": text}, "key", "en", "zhCN")
	badge := object(map[string]*contracts.Schema{"provider": text, "field": text, "labelKey": text, "refreshAfter": list(text)}, "provider", "field", "labelKey")
	provider := object(map[string]*contracts.Schema{
		"id": text, "permission": text, "resultPath": text,
		"capability": object(map[string]*contracts.Schema{"name": text, "version": text}, "name", "version"),
		"input":      list(object(map[string]*contracts.Schema{"target": text, "literal": text}, "target", "literal")),
	}, "id", "permission", "resultPath", "capability", "input")
	menu.Properties["label"] = message
	menu.Properties["badgeSource"] = object(map[string]*contracts.Schema{
		"metadataVersion": text, "badge": badge, "provider": provider, "label": message,
	}, "metadataVersion", "badge", "provider")
	route := object(map[string]*contracts.Schema{
		"applicationId": text, "pageId": text, "route": text, "titleKey": text, "title": message,
	}, "applicationId", "pageId", "route", "titleKey")
	return object(map[string]*contracts.Schema{"items": list(menu), "routes": list(route)}, "items", "routes")
}

func (m *Module) readBootstrap(ctx context.Context, _ contracts.Input) (contracts.Output, error) {
	p, err := identity.Current(ctx)
	if err != nil || p.Account.ID <= 0 || p.TenantID == "" {
		return contracts.Output{}, contracts.Problem("unauthenticated")
	}
	if m.runtimeNavigation == nil {
		return contracts.Output{}, contracts.Problem("unavailable")
	}
	result, err := m.runtimeNavigation(ctx, p, m.Pool)
	if err != nil {
		return contracts.Output{}, err
	}
	var orders map[string]int
	if p.Can("navigation.menu.read") {
		orders, err = m.readMenuOrder(ctx, p.TenantID)
		if err != nil {
			return contracts.Output{}, err
		}
	}
	completeBootstrap(&result, orders, p.Can)
	// Keep the fixed 2.0.0 response free of fields introduced in 3.0.0.
	for i := range result.Items {
		result.Items[i].ApplicationLabel = nil
	}
	return bootstrapOutput(result)
}

func bootstrapOutput(result Bootstrap) (contracts.Output, error) {
	raw, err := json.Marshal(result)
	if err != nil {
		return contracts.Output{}, err
	}
	var data map[string]any
	if err := json.Unmarshal(raw, &data); err != nil {
		return contracts.Output{}, err
	}
	return contracts.Output{Data: data}, nil
}

func completeBootstrap(result *Bootstrap, orders map[string]int, can func(string) bool) {
	completeWithMenus(result, orders, can, PlatformMenus())
	slices.SortStableFunc(result.Items, compareMenuOrder)
}

func completeWithMenus(result *Bootstrap, orders map[string]int, can func(string) bool, platform []PlatformMenu) {
	menuRoutes := make(map[string]bool, len(result.Items))
	pageRoutes := make(map[string]bool, len(result.Routes))
	for _, route := range result.Routes {
		pageRoutes[route.Route] = true
	}
	result.Items = slices.DeleteFunc(result.Items, func(item MenuItem) bool {
		return item.ApplicationID == automationApplicationID || item.Route == runtimeProtocolRoute || hasRouteParam(item.Route)
	})
	for i := range result.Items {
		menuRoutes[result.Items[i].Route] = true
		result.Items[i].Sort = orders[result.Items[i].Key]
	}
	for _, menu := range platform {
		if menuRoutes[menu.Route] || (menu.RequiresRuntimePage && !pageRoutes[menu.Route]) || !slices.ContainsFunc(menu.Permissions, can) {
			continue
		}
		result.Items = append(result.Items, MenuItem{
			Key: menu.Key, ApplicationID: "platform", ApplicationLabelKey: "admin:nav.management",
			LabelKey: menu.LabelKey, Icon: menu.Icon, Route: menu.Route, Sort: orders[menu.Key],
		})
	}
}

func compareMenuOrder(left, right MenuItem) int {
	if left.Sort == right.Sort {
		return 0
	}
	if left.Sort == 0 || (right.Sort > 0 && left.Sort > right.Sort) {
		return 1
	}
	return -1
}
