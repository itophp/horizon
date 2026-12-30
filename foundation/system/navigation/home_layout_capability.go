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

const (
	homeLayoutEntityName = "runtime_home_layout"
	homeSavedEvent       = "navigation.home.saved"
)

func homeDependencies() []string {
	// Only the installed Runtime catalog is used, independently of menu order.
	return append([]string{homeLayoutEntityName}, runtimeCatalogEntities()...)
}

func homeSlotSchema() *contracts.Schema {
	return contracts.Object(map[string]*contracts.Schema{
		"key": contracts.Text(), "version": contracts.Text(), "size": contracts.Text(),
	}, "key", "version", "size")
}

func homeReadDefinition() contracts.Definition {
	reads := homeDependencies()
	items := &contracts.Schema{Type: "array", Items: homeSlotSchema()}
	return contracts.Definition{
		Name: "navigation.home.read", Version: version, Title: "Read personal home layout",
		Description: "Return the visible widget catalog, recommended layout and current layout for this work identity.",
		Domain:      "settings", Entity: homeLayoutEntityName, Entities: reads,
		Layer: contracts.LayerAtomic, Reads: reads, ReadOnly: true, TransientResult: true,
		Risk: contracts.RiskLow, Approval: contracts.ApprovalAuto, Executor: "go:navigation.home.read",
		Authorization:  contracts.AuthorizationAuthenticated,
		AllowedOrigins: []contracts.Origin{contracts.OriginHumanUI, contracts.OriginAgent},
		Tags:           []string{"navigation", "read", contracts.TagSessionRequired, contracts.OrganizationScopedTag},
		Input:          contracts.Object(map[string]*contracts.Schema{}),
		Output: contracts.Object(map[string]*contracts.Schema{
			"revision": contracts.Text(), "widgets": {Type: "array", Items: homeWidgetSchema()},
			"items": items, "defaults": items,
		}, "revision", "widgets", "items", "defaults"),
	}
}

func homeSaveDefinition() contracts.Definition {
	reads := homeDependencies()
	return contracts.Definition{
		Name: "navigation.home.save", Version: version, Title: "Save personal home layout",
		Description: "Save the order and sizes of visible widgets for this work identity if the layout and catalog are current.",
		Domain:      "settings", Entity: homeLayoutEntityName, Entities: reads,
		Layer: contracts.LayerAtomic, Reads: reads, Writes: []string{homeLayoutEntityName},
		Risk: contracts.RiskLow, Approval: contracts.ApprovalAuto, Executor: "go:navigation.home.save",
		Idempotency:    contracts.Idempotency{Required: true, Scope: "tenant+account+operation+key"},
		SuccessEvents:  []string{homeSavedEvent},
		Authorization:  contracts.AuthorizationAuthenticated,
		AllowedOrigins: []contracts.Origin{contracts.OriginHumanUI, contracts.OriginAgent},
		Tags:           []string{"navigation", "write", contracts.TagSessionRequired, contracts.OrganizationScopedTag},
		Input: contracts.Object(map[string]*contracts.Schema{
			"revision": contracts.Text(), "items": {Type: "array", Items: homeSlotSchema()},
		}, "revision", "items"),
		Output: contracts.Object(map[string]*contracts.Schema{"revision": contracts.Text()}, "revision"),
	}
}

func homePrincipal(ctx context.Context) (*identity.Principal, error) {
	p, err := identity.Current(ctx)
	if err != nil || p.Account.ID <= 0 || p.TokenHash == "" {
		return nil, contracts.Problem("unauthenticated")
	}
	return p, nil
}

func (m *Module) readHome(ctx context.Context, _ contracts.Input) (contracts.Output, error) {
	p, err := homePrincipal(ctx)
	if err != nil {
		return contracts.Output{}, err
	}
	layout, err := m.homeLayout(ctx, p, m.Pool)
	if err != nil {
		return contracts.Output{}, err
	}
	return homeOutput(layout)
}

func homeOutput(value any) (contracts.Output, error) {
	raw, err := json.Marshal(value)
	if err != nil {
		return contracts.Output{}, err
	}
	var data map[string]any
	if err := json.Unmarshal(raw, &data); err != nil {
		return contracts.Output{}, err
	}
	return contracts.Output{Data: data}, nil
}

func (m *Module) saveHome(ctx context.Context, tx pgx.Tx, in contracts.Input) (contracts.Output, error) {
	p, err := homePrincipal(ctx)
	if err != nil {
		return contracts.Output{}, err
	}
	var edit struct {
		Revision string     `json:"revision"`
		Items    []HomeSlot `json:"items"`
	}
	if err := contracts.Bind(in, &edit); err != nil {
		return contracts.Output{}, err
	}
	state, err := m.loadHome(ctx, p, tx)
	if err != nil {
		return contracts.Output{}, err
	}
	if edit.Revision != state.revision(state.rowVersion) {
		return contracts.Output{}, contracts.Problem("conflict")
	}
	items, err := state.merge(edit.Items)
	if err != nil {
		return contracts.Output{}, err
	}
	raw, err := json.Marshal(items)
	if err != nil {
		return contracts.Output{}, err
	}
	owner := state.owner
	saved, err := dbgen.New(tx).SaveHomeLayout(ctx, dbgen.SaveHomeLayoutParams{
		TenantID: owner.TenantID, AccountID: owner.AccountID, IdentityBindingID: owner.IdentityBindingID,
		ActingOrganizationID: owner.ActingOrganizationID, Portal: owner.Portal,
		Items: raw, ExpectedRevision: state.rowVersion,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return contracts.Output{}, contracts.Problem("conflict")
	}
	if err != nil {
		return contracts.Output{}, err
	}
	return contracts.Output{
		Data:   map[string]any{"revision": state.revision(saved.Revision)},
		Events: []contracts.Event{{Type: homeSavedEvent, AggregateType: homeLayoutEntityName, AggregateID: strconv.FormatInt(saved.ID, 10)}},
	}, nil
}
