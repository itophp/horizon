package navigation

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/jackc/pgx/v5"
	"horizon/foundation/kernel/capability/contracts"
	"horizon/foundation/system/identity"
	"horizon/internal/repository/dbgen"
)

// HomeSlot stores only a reference to a registered widget and its presentation.
type HomeSlot struct {
	Key     string `json:"key"`
	Version string `json:"version"`
	Size    string `json:"size"`
}

// HomeLayout is the current work identity's authorized view of its home page.
type HomeLayout struct {
	Revision string       `json:"revision"`
	Widgets  []HomeWidget `json:"widgets"`
	Items    []HomeSlot   `json:"items"`
	Defaults []HomeSlot   `json:"defaults"`
}

type homeState struct {
	owner      dbgen.HomeLayoutParams
	rowVersion int64
	stored     []HomeSlot
	widgets    []HomeWidget
	byKey      widgetIndex
}

type widgetIndex map[string]HomeWidget

func indexWidgets(widgets []HomeWidget) widgetIndex {
	index := make(widgetIndex, len(widgets))
	for _, w := range widgets {
		index[w.Key] = w
	}
	return index
}

func (m *Module) loadHome(ctx context.Context, p *identity.Principal, db dbgen.DBTX) (homeState, error) {
	widgets, err := m.visibleWidgets(ctx, p, db)
	if err != nil {
		return homeState{}, err
	}
	state := homeState{
		owner: dbgen.HomeLayoutParams{
			TenantID: p.TenantID, AccountID: p.Account.ID, IdentityBindingID: p.IdentityBindingID,
			ActingOrganizationID: p.ActingOrganization.OrganizationID, Portal: p.ActingOrganization.Portal,
		},
		widgets: widgets, byKey: indexWidgets(widgets),
	}
	row, err := dbgen.New(db).HomeLayout(ctx, state.owner)
	if errors.Is(err, pgx.ErrNoRows) {
		return state, nil
	}
	if err != nil {
		return homeState{}, err
	}
	state.rowVersion = row.Revision
	if err := json.Unmarshal(row.Items, &state.stored); err != nil {
		return homeState{}, err
	}
	return state, nil
}

// A catalog change can invalidate a draft even if the row was never edited.
// A draft also cannot be submitted after switching account or work identity.
func (s homeState) revision(rowVersion int64) string {
	return contracts.Digest(contracts.Input{"owner": s.owner, "revision": rowVersion, "widgets": s.widgets})
}

func (s homeState) visible(item HomeSlot) bool {
	w, ok := s.byKey[item.Key]
	return ok && item.Version == w.Version && slices.Contains(w.Sizes, item.Size)
}

func (m *Module) homeLayout(ctx context.Context, p *identity.Principal, db dbgen.DBTX) (HomeLayout, error) {
	state, err := m.loadHome(ctx, p, db)
	if err != nil {
		return HomeLayout{}, err
	}
	return state.layout(), nil
}

func (s homeState) layout() HomeLayout {
	layout := HomeLayout{
		Revision: s.revision(s.rowVersion), Widgets: s.widgets,
		Items: []HomeSlot{}, Defaults: []HomeSlot{},
	}
	for _, w := range s.widgets {
		if w.Order > 0 {
			layout.Defaults = append(layout.Defaults, HomeSlot{Key: w.Key, Version: w.Version, Size: w.DefaultSize})
		}
	}
	if s.rowVersion == 0 {
		layout.Items = slices.Clone(layout.Defaults)
		return layout
	}
	for _, item := range s.stored {
		if s.visible(item) {
			layout.Items = append(layout.Items, item)
		}
	}
	return layout
}

func (index widgetIndex) validate(submitted []HomeSlot) (map[string]bool, error) {
	seen := make(map[string]bool, len(submitted))
	for i, item := range submitted {
		w, ok := index[item.Key]
		if !ok {
			return nil, contracts.Problem("forbidden")
		}
		if seen[item.Key] {
			return nil, contracts.Invalid("duplicate", fmt.Sprintf("input.items[%d].key", i), "")
		}
		if item.Version != w.Version {
			return nil, contracts.Invalid("enum", fmt.Sprintf("input.items[%d].version", i), w.Version)
		}
		if !slices.Contains(w.Sizes, item.Size) {
			return nil, contracts.Invalid("enum", fmt.Sprintf("input.items[%d].size", i), strings.Join(w.Sizes, ", "))
		}
		seen[item.Key] = true
	}
	return seen, nil
}

func (s homeState) merge(submitted []HomeSlot) ([]HomeSlot, error) {
	seen, err := s.byKey.validate(submitted)
	if err != nil {
		return nil, err
	}
	// Replace the editable positions in order, retaining hidden slots for
	// reactivation. An explicit choice of a new version replaces the old one.
	items := make([]HomeSlot, 0, len(submitted))
	for _, old := range s.stored {
		if !s.visible(old) && !seen[old.Key] {
			items = append(items, old)
		} else if len(submitted) > 0 {
			items = append(items, submitted[0])
			submitted = submitted[1:]
		}
	}
	return append(items, submitted...), nil
}
