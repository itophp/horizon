package navigation

import (
	"regexp"
	"strings"

	ar "horizon/foundation/kernel/applicationruntime"
	"horizon/foundation/kernel/capability/contracts"
)

// The tenant document can position entries but never contributes a page,
// route, permission, badge or application. Only the authorized projection can.
type placementConfig struct {
	Orders  map[string]placedMenu           `json:"orders"`
	Domains map[string]domainEdit           `json:"domains"`
	Groups  map[string]map[string]groupEdit `json:"groups"`
}

type placedMenu struct {
	Sort int `json:"sort"`
	// A moved menu remains in its destination even when the viewer cannot
	// see the plugin that originally supplied that group's labels.
	Target *MenuPosition `json:"target,omitempty"`
}

type placementPatch struct {
	Revision string
	Orders   []struct {
		Key, Domain, Group string
		Sort               int
	}
	Domains []domainEdit
	Groups  []groupEdit
}

type domainEdit struct {
	ID, En, ZhCN, Icon string
	Order              int
}
type groupEdit struct {
	Domain, ID, En, ZhCN string
	Order                int
}

type groupRef struct{ domain, group string }

func (cfg placementConfig) project(items []MenuItem) {
	for i, item := range items {
		pos := *item.Position
		if row, ok := cfg.Orders[item.Key]; ok {
			items[i].Sort = row.Sort
			if row.Target != nil {
				pos = *row.Target
				pos.Recommended = item.Position.Recommended
			}
		}
		if d, ok := cfg.Domains[pos.Domain]; ok {
			pos.DomainLabel = ar.LocaleMessage{Key: pos.DomainLabel.Key, En: d.En, ZhCN: d.ZhCN}
			pos.DomainIcon, pos.DomainOrder = d.Icon, d.Order
		}
		if g, ok := cfg.Groups[pos.Domain][pos.Group]; ok {
			pos.GroupLabel = ar.LocaleMessage{Key: pos.GroupLabel.Key, En: g.En, ZhCN: g.ZhCN}
			pos.GroupOrder = g.Order
		}
		items[i].Position = &pos
	}
}

// Newly authored IDs live under the tenant namespace. Existing domains and
// groups can be edited only when an authorized menu exposes them.
var tenantPositionID = regexp.MustCompile(`^custom-[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)

func (cfg placementConfig) edit(items []MenuItem, patch placementPatch) error {
	if len(patch.Orders)+len(patch.Domains)+len(patch.Groups) == 0 {
		return contracts.Invalid("required", "orders", "")
	}
	cfg.project(items)
	menus := map[string]MenuPosition{}
	domains := map[string]MenuPosition{}
	groups := map[groupRef]MenuPosition{}
	for _, item := range items {
		pos := *item.Position
		menus[item.Key] = pos
		domains[pos.Domain] = pos
		groups[groupRef{pos.Domain, pos.Group}] = pos
	}
	// A newly created domain or group must be used by an actual visible menu
	// in this change. Its workspace comes from the source, never client input.
	targets := map[groupRef]MenuPosition{}
	domainTargets := map[string]MenuPosition{}
	seen := map[string]bool{}
	for _, row := range patch.Orders {
		pos, ok := menus[row.Key]
		if !ok {
			return contracts.Problem("forbidden")
		}
		if seen[row.Key] {
			return contracts.Invalid("menuPlacement", "orders", "")
		}
		seen[row.Key] = true
		targets[groupRef{row.Domain, row.Group}], domainTargets[row.Domain] = pos, pos
	}
	seenDomains := map[string]bool{}
	for _, d := range patch.Domains {
		if seenDomains[d.ID] || strings.TrimSpace(d.En) == "" || strings.TrimSpace(d.ZhCN) == "" {
			return contracts.Invalid("menuPlacement", "domains", "")
		}
		seenDomains[d.ID] = true
		if _, exists := domains[d.ID]; !exists {
			source, used := domainTargets[d.ID]
			if _, taken := cfg.Domains[d.ID]; taken || !used || !tenantPositionID.MatchString(d.ID) {
				return contracts.Problem("forbidden")
			}
			domains[d.ID] = MenuPosition{Domain: d.ID, Workspace: source.Workspace}
		}
		cfg.Domains[d.ID] = d
	}
	seenGroups := map[groupRef]bool{}
	for _, g := range patch.Groups {
		ref := groupRef{g.Domain, g.ID}
		if seenGroups[ref] || strings.TrimSpace(g.En) == "" || strings.TrimSpace(g.ZhCN) == "" {
			return contracts.Invalid("menuPlacement", "groups", "")
		}
		seenGroups[ref] = true
		if _, exists := groups[ref]; !exists {
			d, visible := domains[g.Domain]
			_, used := targets[ref]
			if _, taken := cfg.Groups[g.Domain][g.ID]; taken || !visible || !used || !tenantPositionID.MatchString(g.ID) {
				return contracts.Problem("forbidden")
			}
			d.Group, d.GroupLabel = g.ID, ar.LocaleMessage{}
			groups[ref] = d
		}
		if cfg.Groups[g.Domain] == nil {
			cfg.Groups[g.Domain] = map[string]groupEdit{}
		}
		cfg.Groups[g.Domain][g.ID] = g
	}
	for _, row := range patch.Orders {
		target, ok := groups[groupRef{row.Domain, row.Group}]
		if !ok {
			return contracts.Problem("forbidden")
		}
		placement := cfg.Orders[row.Key]
		placement.Sort = row.Sort
		if from := menus[row.Key]; from.Domain != row.Domain || from.Group != row.Group {
			placement.Target = &target
		}
		cfg.Orders[row.Key] = placement
	}
	return nil
}
