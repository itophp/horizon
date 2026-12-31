package navigation

import (
	"context"
	"encoding/json"
	"errors"
	"strconv"

	"github.com/jackc/pgx/v5"
	"horizon/foundation/kernel/capability/contracts"
	"horizon/foundation/system/identity"
	"horizon/internal/repository/dbgen"
)

const menuPlacement = "runtime_menu_placement"

func menuPlacementDefinition() contracts.Definition {
	positions := func(fields map[string]*contracts.Schema, required ...string) *contracts.Schema {
		return &contracts.Schema{Type: "array", Items: contracts.Object(fields, required...)}
	}
	id, order, label := contracts.Str(1, 200), contracts.Int(0, 1000000), contracts.Str(1, 200)
	d := menuOrderDefinition()
	d.Version = "2.0.0"
	d.Title = "Place menus in domains and groups"
	d.Description = "Apply a revision-checked patch to the tenant's visible menu placements, domain labels and group order."
	d.Entity = menuPlacement
	d.Entities = append([]string{menuPlacement}, bootstrapDefinition().Reads...)
	d.Reads, d.Writes = d.Entities, []string{menuPlacement}
	d.AllowedOrigins = []contracts.Origin{contracts.OriginHumanUI, contracts.OriginAgent}
	d.Input = contracts.Object(map[string]*contracts.Schema{
		"revision": contracts.Str(1, 20),
		"orders": positions(map[string]*contracts.Schema{
			"key": id, "domain": id, "group": id, "sort": order,
		}, "key", "domain", "group", "sort"),
		"domains": positions(map[string]*contracts.Schema{
			"id": id, "zhCN": label, "en": label, "order": order,
			"icon": contracts.Enum("boxes", "dashboard", "users", "network", "mail", "sparkles", "book-open", "settings", "shield"),
		}, "id", "zhCN", "en", "order", "icon"),
		"groups": positions(map[string]*contracts.Schema{
			"id": id, "domain": id, "zhCN": label, "en": label, "order": order,
		}, "id", "domain", "zhCN", "en", "order"),
	}, "revision", "orders", "domains", "groups")
	return d
}

func loadPlacements(ctx context.Context, q *dbgen.Queries, tenant string) (placementConfig, int64, error) {
	cfg := placementConfig{
		Orders:  make(map[string]placedMenu),
		Domains: make(map[string]domainEdit),
		Groups:  make(map[string]map[string]groupEdit),
	}
	row, err := q.MenuPlacements(ctx, tenant)
	if errors.Is(err, pgx.ErrNoRows) {
		return cfg, 0, nil
	}
	if err != nil {
		return cfg, 0, err
	}
	err = json.Unmarshal(row.Placements, &cfg)
	return cfg, row.Revision, err
}

func (m *Module) applyPlacements(ctx context.Context, p *identity.Principal, items []MenuItem) (string, error) {
	if m.Pool == nil {
		return "0", nil
	}
	cfg, revision, err := loadPlacements(ctx, dbgen.New(m.Pool), p.TenantID)
	if err != nil {
		return "", err
	}
	cfg.project(items)
	return strconv.FormatInt(revision, 10), nil
}

func (m *Module) placeMenus(ctx context.Context, tx pgx.Tx, in contracts.Input) (contracts.Output, error) {
	p, err := identity.Current(ctx)
	if err != nil {
		return contracts.Output{}, err
	}
	if !p.Can("navigation.menu.read") {
		return contracts.Output{}, contracts.Problem("forbidden")
	}
	var patch placementPatch
	if err = contracts.Bind(in, &patch); err != nil {
		return contracts.Output{}, err
	}
	q := dbgen.New(tx)
	cfg, revision, err := loadPlacements(ctx, q, p.TenantID)
	if err != nil {
		return contracts.Output{}, err
	}
	if patch.Revision != strconv.FormatInt(revision, 10) {
		return contracts.Output{}, contracts.Problem("conflict")
	}
	catalog, err := m.visibleMenus(ctx, p, tx)
	if err != nil {
		return contracts.Output{}, err
	}
	if err := cfg.edit(catalog.Items, patch); err != nil {
		return contracts.Output{}, err
	}
	raw, err := json.Marshal(cfg)
	if err != nil {
		return contracts.Output{}, err
	}
	next, err := q.SaveMenuPlacements(ctx, dbgen.SaveMenuPlacementsParams{
		TenantID: p.TenantID, Placements: raw, UpdatedBy: p.Account.ID, ExpectedRevision: revision,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return contracts.Output{}, contracts.Problem("conflict")
	}
	if err != nil {
		return contracts.Output{}, err
	}
	count := len(patch.Orders) + len(patch.Domains) + len(patch.Groups)
	return contracts.Output{Data: map[string]any{"count": count}, Events: []contracts.Event{{
		Type: OrderedEvent, AggregateType: menuPlacement, AggregateID: p.TenantID,
		Payload: map[string]any{"count": count, "revision": next},
	}}}, nil
}
