package navigation

import (
	"context"
	"encoding/json"
	"regexp"
	"slices"
	"sort"
	"strings"

	"github.com/jackc/pgx/v5"
	"horizon/foundation/kernel/capability/contracts"
	"horizon/foundation/system/identity"
	"horizon/internal/repository/dbgen"
)

const version = "1.0.0"

// Event published when a tenant saves a new menu order.
const OrderedEvent = "navigation.menu.ordered"

// menuKeyPattern bounds persisted identifiers to the application/page form the
// read projection emits; ordering data for anything else stays out.
var menuKeyPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._/-]{0,199}$`)

const maxOrders = 200

// These Runtime pages have separate entry points in the console.
const (
	automationApplicationID = "automation"
	runtimeProtocolRoute    = "/runtime-protocol"
)

func menuReadDefinition() contracts.Definition {
	row := contracts.Object(map[string]*contracts.Schema{
		"key":                 {Type: "string"},
		"applicationId":       {Type: "string"},
		"applicationLabelKey": {Type: "string"},
		"labelKey":            {Type: "string"},
		"icon":                {Type: "string"},
		"route":               {Type: "string"},
		"sort":                {Type: "integer"},
	}, "key", "applicationId", "applicationLabelKey", "labelKey", "icon", "route", "sort")
	return contracts.Definition{
		Name: "navigation.menu.read", Version: version, Title: "Read managed menus",
		Description: "Return the sidebar menus the signed-in account can see, in their effective order. Only the persisted ordering is tenant data.",
		Domain:      "settings", Entity: "runtime_menu_order", Permission: "settings:read",
		Layer: contracts.LayerOrchestration, Entities: []string{"runtime_menu_order"}, Reads: []string{"runtime_menu_order"},
		Risk: contracts.RiskLow, Approval: contracts.ApprovalAuto, ReadOnly: true,
		TransientResult: true, Executor: "go:navigation.menu.read",
		Tags:   []string{"navigation", "read", "agent"},
		Input:  contracts.Object(map[string]*contracts.Schema{}),
		Output: contracts.Object(map[string]*contracts.Schema{"items": {Type: "array", Items: row}}, "items"),
	}
}

func menuOrderDefinition() contracts.Definition {
	return contracts.Definition{
		Name: "navigation.menu.order", Version: version, Title: "Save the menu order",
		Description: "Persist one display position per menu identifier. Menu items that have no stored position keep the catalog default order; no menu content is stored.",
		Domain:      "settings", Entity: "runtime_menu_order", Permission: "settings:read",
		Layer: contracts.LayerAtomic, Entities: []string{"runtime_menu_order"}, Writes: []string{"runtime_menu_order"},
		Risk: contracts.RiskLow, Approval: contracts.ApprovalAuto,
		Idempotency:   contracts.Idempotency{Required: true, Scope: "tenant+operation+key"},
		SuccessEvents: []string{OrderedEvent},
		Executor:      "go:navigation.menu.order",
		Tags:          []string{"navigation", "write"},
		Input: contracts.Object(map[string]*contracts.Schema{
			"orders": contracts.Array(contracts.Object(map[string]*contracts.Schema{
				"key":  contracts.Str(1, 200),
				"sort": contracts.Int(1, 1000000),
			}, "key", "sort"), 1, maxOrders),
		}, "orders"),
		Output: contracts.Object(map[string]*contracts.Schema{"count": {Type: "integer"}}, "count"),
	}
}

// catalogPage is one projected page referenced by an application navigation.
type catalogPage struct {
	ID    string `json:"id"`
	Route string `json:"route"`
}

// catalogApplication mirrors the projected application.runtime.list item. The
// projection already filtered applications and pages by the caller's grants,
// so the management page lists exactly what the sidebar can show.
type catalogApplication struct {
	ID         string       `json:"id"`
	LabelKey   string       `json:"labelKey"`
	Navigation []catalogNav `json:"navigation"`
	Protocol   *struct {
		Pages []catalogPage `json:"pages"`
	} `json:"protocol"`
}

// pages returns the projected protocol pages; a missing protocol means the
// application contributed no V3 pages and therefore no menu routes.
func (a catalogApplication) pages() []catalogPage {
	if a.Protocol == nil {
		return nil
	}
	return a.Protocol.Pages
}

type catalogNav struct {
	PageID   string `json:"pageId"`
	LabelKey string `json:"labelKey"`
	Icon     string `json:"icon"`
}

func (m *Module) readMenus(ctx context.Context, _ contracts.Input) (contracts.Output, error) {
	p, err := identity.Current(ctx)
	if err != nil {
		return contracts.Output{}, err
	}
	if m.invoke == nil {
		return contracts.Output{}, contracts.Problem("unavailable")
	}
	result, err := m.invoke(ctx, "application.runtime.list", "1.0.0", contracts.Input{})
	if err != nil {
		return contracts.Output{}, err
	}
	if result.Status != contracts.StatusSucceeded {
		if result.ErrorCode != "" {
			return contracts.Output{}, result.Problem()
		}
		return contracts.Output{}, contracts.Problem("unavailable")
	}
	raw, err := json.Marshal(result.Data)
	if err != nil {
		return contracts.Output{}, contracts.Problem("internal")
	}
	var catalog catalogEnvelope
	if err := json.Unmarshal(raw, &catalog); err != nil {
		return contracts.Output{}, contracts.Problem("internal")
	}
	orders, err := m.readMenuOrder(ctx, p.TenantID)
	if err != nil {
		return contracts.Output{}, err
	}
	return contracts.Output{Data: map[string]any{"items": mergeMenuItems(catalog.Items, orders, p.Can)}}, nil
}

func (m *Module) readMenuOrder(ctx context.Context, tenantID string) (map[string]int, error) {
	return m.menuOrderWith(ctx, tenantID, m.Pool)
}

func (m *Module) menuOrderWith(ctx context.Context, tenantID string, db dbgen.DBTX) (map[string]int, error) {
	orders := map[string]int{}
	if m.Pool != nil {
		rows, err := dbgen.New(db).MenuOrderList(ctx, tenantID)
		if err != nil {
			return nil, err
		}
		for _, row := range rows {
			orders[row.MenuID] = int(row.SortValue)
		}
	}
	return orders, nil
}

// catalogEnvelope is the projected application.runtime.list payload.
type catalogEnvelope struct {
	Items []catalogApplication `json:"items"`
}

// mergeMenuItems projects the catalog navigation into the effective order:
// menus with a persisted position first (ascending), catalog defaults after,
// keeping the catalog sequence inside each group.
func mergeMenuItems(catalog []catalogApplication, orders map[string]int, can func(string) bool) []map[string]any {
	items := []map[string]any{}
	pageRoutes := map[string]bool{}
	menuRoutes := map[string]bool{}
	appendMenu := func(key, applicationID, applicationLabel, label, icon, route string) {
		items = append(items, map[string]any{
			"key": key, "applicationId": applicationID, "applicationLabelKey": applicationLabel,
			"labelKey": label, "icon": defaultIcon(icon), "route": route, "sort": orders[key],
		})
		menuRoutes[route] = true
	}
	for _, application := range catalog {
		if application.ID == automationApplicationID || application.ID == "" {
			continue
		}
		routes := map[string]string{}
		for _, page := range application.pages() {
			routes[page.ID] = page.Route
			pageRoutes[page.Route] = true
		}
		for _, nav := range application.Navigation {
			route, ok := routes[nav.PageID]
			if !ok || route == "" || route == runtimeProtocolRoute || hasRouteParam(route) {
				continue
			}
			appendMenu(application.ID+"/"+nav.PageID, application.ID, application.LabelKey, nav.LabelKey, nav.Icon, route)
		}
	}
	for _, menu := range PlatformMenus() {
		if menuRoutes[menu.Route] || (menu.RequiresRuntimePage && !pageRoutes[menu.Route]) || !slices.ContainsFunc(menu.Permissions, can) {
			continue
		}
		appendMenu(menu.Key, "platform", "admin:nav.management", menu.LabelKey, menu.Icon, menu.Route)
	}
	sort.SliceStable(items, func(i, j int) bool {
		left, right := items[i]["sort"].(int), items[j]["sort"].(int)
		return left > 0 && (right <= 0 || left < right)
	})
	return items
}

// orderMenus replaces the tenant ordering with the submitted positions in one
// transaction. The ordering table stays a pure identifier-to-position map:
// unknown keys are harmless to store and never render menu content anywhere.
func (m *Module) orderMenus(ctx context.Context, tx pgx.Tx, in contracts.Input) (contracts.Output, error) {
	p, err := identity.Current(ctx)
	if err != nil {
		return contracts.Output{}, err
	}
	raw, err := json.Marshal(in["orders"])
	if err != nil {
		return contracts.Output{}, contracts.Invalid("format", "orders", "JSON")
	}
	var submitted []struct {
		Key  string `json:"key"`
		Sort int64  `json:"sort"`
	}
	if json.Unmarshal(raw, &submitted) != nil {
		return contracts.Output{}, contracts.Invalid("type", "orders", "array")
	}
	seen := map[string]bool{}
	keys := make([]string, 0, len(submitted))
	for _, order := range submitted {
		if !menuKeyPattern.MatchString(order.Key) || order.Sort < 1 || order.Sort > 1000000 || seen[order.Key] {
			return contracts.Output{}, contracts.Invalid("menuOrder", "", "")
		}
		seen[order.Key] = true
		keys = append(keys, order.Key)
	}
	slices.Sort(keys)
	q := dbgen.New(tx)
	for _, order := range submitted {
		if err = q.MenuOrderUpsert(ctx, dbgen.MenuOrderUpsertParams{
			TenantID: p.TenantID, MenuID: order.Key, SortValue: int32(order.Sort), UpdatedBy: p.Account.ID,
		}); err != nil {
			return contracts.Output{}, err
		}
	}
	if err = q.MenuOrderDeleteMissing(ctx, dbgen.MenuOrderDeleteMissingParams{TenantID: p.TenantID, Column2: keys}); err != nil {
		return contracts.Output{}, err
	}
	return contracts.Output{Data: map[string]any{"count": len(submitted)}, Events: []contracts.Event{{
		Type: OrderedEvent, AggregateType: "runtime_menu_order", AggregateID: p.TenantID,
		Payload: map[string]any{"count": len(submitted)},
	}}}, nil
}

// hasRouteParam reports dynamic routes; the sidebar never shows them.
func hasRouteParam(route string) bool {
	for _, segment := range strings.Split(strings.Trim(route, "/"), "/") {
		if strings.HasPrefix(segment, ":") {
			return true
		}
	}
	return false
}

func defaultIcon(icon string) string {
	if icon == "" {
		return "boxes"
	}
	return icon
}
