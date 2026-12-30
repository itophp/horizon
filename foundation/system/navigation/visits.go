package navigation

import (
	"context"
	"slices"
	"strconv"

	"github.com/jackc/pgx/v5"
	"horizon/foundation/kernel/capability/contracts"
	"horizon/foundation/system/identity"
	"horizon/internal/repository/dbgen"
)

const (
	menuVisit     = "runtime_menu_visit"
	visitedEvent  = "navigation.menu.visited"
	shortcutLimit = 8
)

func menuVisitDefinition() contracts.Definition {
	reads := bootstrapDefinition().Reads
	return contracts.Definition{
		Name: "navigation.menu.visit", Version: version, Title: "Record a menu visit",
		Description: "Count one activation of a visible menu for the signed-in account's personal shortcuts.",
		Domain:      "settings", Entity: menuVisit, Entities: append([]string{menuVisit}, reads...),
		Layer: contracts.LayerAtomic, Reads: reads, Writes: []string{menuVisit},
		Risk: contracts.RiskLow, Approval: contracts.ApprovalAuto,
		Idempotency:   contracts.Idempotency{Required: true, Scope: "tenant+account+operation+key"},
		SuccessEvents: []string{visitedEvent}, Executor: "go:navigation.menu.visit",
		Authorization:  contracts.AuthorizationAuthenticated,
		AllowedOrigins: []contracts.Origin{contracts.OriginHumanUI, contracts.OriginAgent},
		Tags:           []string{"navigation", "write", contracts.TagSessionRequired, contracts.OrganizationScopedTag},
		Input:          contracts.Object(map[string]*contracts.Schema{"key": contracts.Str(1, 200)}, "key"),
		Output:         contracts.Object(map[string]*contracts.Schema{"recorded": contracts.Bool()}, "recorded"),
	}
}

func (m *Module) visitMenu(ctx context.Context, tx pgx.Tx, in contracts.Input) (contracts.Output, error) {
	p, err := identity.Current(ctx)
	if err != nil || p.Account.ID <= 0 || p.TokenHash == "" {
		return contracts.Output{}, contracts.Problem("unauthenticated")
	}
	catalog, err := m.visibleMenus(ctx, p, tx)
	if err != nil {
		return contracts.Output{}, err
	}
	key := in["key"].(string)
	if !slices.ContainsFunc(catalog.Items, func(item MenuItem) bool { return item.Key == key }) {
		return contracts.Output{}, contracts.Problem("forbidden")
	}
	id, err := dbgen.New(tx).MenuVisitRecord(ctx, dbgen.MenuVisitRecordParams{
		TenantID: p.TenantID, AccountID: p.Account.ID, IdentityBindingID: p.IdentityBindingID,
		ActingOrganizationID: p.ActingOrganization.OrganizationID, Portal: p.ActingOrganization.Portal, MenuID: key,
	})
	if err != nil {
		return contracts.Output{}, err
	}
	return contracts.Output{
		Data:   map[string]any{"recorded": true},
		Events: []contracts.Event{{Type: visitedEvent, AggregateType: menuVisit, AggregateID: strconv.FormatInt(id, 10)}},
	}, nil
}

func (m *Module) shortcuts(ctx context.Context, p *identity.Principal, items []MenuItem) ([]string, error) {
	keys := make([]string, 0, shortcutLimit)
	if m.Pool != nil && len(items) != 0 {
		visible := make([]string, len(items))
		for i, item := range items {
			visible[i] = item.Key
		}
		var err error
		keys, err = dbgen.New(m.Pool).MenuVisitFrequent(ctx, dbgen.MenuVisitFrequentParams{
			TenantID: p.TenantID, AccountID: p.Account.ID, IdentityBindingID: p.IdentityBindingID,
			ActingOrganizationID: p.ActingOrganization.OrganizationID, Portal: p.ActingOrganization.Portal,
			MenuIds: visible, MaxResults: shortcutLimit,
		})
		if err != nil {
			return nil, err
		}
	}
	// SQL already restricts frequent menus to the current catalog. Fill only
	// vacant slots, taking recommended menus before the rest in display order.
	for _, recommended := range []bool{true, false} {
		for _, item := range items {
			if len(keys) == shortcutLimit {
				return keys, nil
			}
			if recommended == (item.Position != nil && item.Position.Recommended) && !slices.Contains(keys, item.Key) {
				keys = append(keys, item.Key)
			}
		}
	}
	return keys, nil
}
