package navigation

import (
	"cmp"
	"fmt"

	ar "horizon/foundation/kernel/applicationruntime"
	"horizon/foundation/kernel/plugin"
)

// PositionContributor is optional for deployed plugins. A position can refer
// only to the contributor's own published navigation keys. Shared domain and
// group IDs intentionally have no dependency on any app's installation.
type PositionContributor interface {
	MenuPositions() map[string]MenuPosition
}

type Domain struct {
	ID, ZhCN, En, Icon, Workspace string
	Order                         int
}

func (d Domain) Group(id, zhCN, en string, order int, recommended bool) MenuPosition {
	return MenuPosition{
		Domain: d.ID, DomainOrder: d.Order, DomainIcon: d.Icon, Workspace: d.Workspace,
		DomainLabel: ar.LocaleMessage{Key: "navigation:domain." + d.ID, ZhCN: d.ZhCN, En: d.En},
		Group:       id, GroupOrder: order, Recommended: recommended,
		GroupLabel: ar.LocaleMessage{Key: "navigation:group." + d.ID + "." + id, ZhCN: zhCN, En: en},
	}
}

func SystemDomain() Domain {
	return Domain{ID: "system", ZhCN: "系统管理", En: "Administration", Icon: "settings", Workspace: "system", Order: 80}
}

func platformPositions() map[string]MenuPosition {
	system := SystemDomain()
	assistants := Domain{ID: "ai", ZhCN: "智能助手", En: "AI & knowledge", Icon: "sparkles", Workspace: "applications", Order: 60}
	return map[string]MenuPosition{
		"platform/applications":  system.Group("configuration", "系统配置", "Configuration", 20, false),
		"platform/settings":      system.Group("configuration", "系统配置", "Configuration", 20, false),
		"platform/ai-settings":   system.Group("configuration", "系统配置", "Configuration", 20, false),
		"platform/ai":            assistants.Group("workspace", "智能工作区", "Workspace", 10, true),
		"platform/knowledge":     assistants.Group("workspace", "智能工作区", "Workspace", 10, true),
		"platform/capabilities":  system.Group("advanced", "高级功能", "Advanced", 30, false),
		"platform/orchestration": system.Group("advanced", "高级功能", "Advanced", 30, false),
	}
}

// AttachPositions validates deployment metadata once. Positions never add
// entries to the projected catalog, including when their plugin is disabled.
func (m *Module) AttachPositions(plugins *plugin.Manager) error {
	positions := platformPositions()
	owners := map[string]string{}
	for _, app := range plugins.Catalog.Applications {
		if app.Protocol == nil {
			continue
		}
		for _, nav := range app.Protocol.Navigation {
			owners[app.ID+"/"+nav.PageID] = app.Source
		}
	}
	for _, p := range plugins.Plugins() {
		contributor, ok := p.(PositionContributor)
		if !ok {
			continue
		}
		manifest := p.Manifest()
		for key, pos := range contributor.MenuPositions() {
			if owners[key] != cmp.Or(manifest.Installation, manifest.ID) || pos.Domain == "" || pos.Group == "" ||
				pos.DomainLabel.En == "" || pos.DomainLabel.ZhCN == "" || pos.GroupLabel.En == "" || pos.GroupLabel.ZhCN == "" ||
				pos.DomainIcon == "" || (pos.Workspace != "system" && pos.Workspace != "applications") {
				return fmt.Errorf("plugin %s: invalid menu position for %q", manifest.ID, key)
			}
			if _, exists := positions[key]; exists {
				return fmt.Errorf("duplicate menu position for %q", key)
			}
			positions[key] = pos
		}
	}
	domains := map[string]MenuPosition{}
	groups := map[[2]string]MenuPosition{}
	for key, pos := range positions {
		if prior, ok := domains[pos.Domain]; ok && (prior.DomainLabel != pos.DomainLabel || prior.DomainIcon != pos.DomainIcon || prior.DomainOrder != pos.DomainOrder || prior.Workspace != pos.Workspace) {
			return fmt.Errorf("conflicting menu domain %q for %q", pos.Domain, key)
		}
		group := [2]string{pos.Domain, pos.Group}
		if prior, ok := groups[group]; ok && (prior.GroupLabel != pos.GroupLabel || prior.GroupOrder != pos.GroupOrder) {
			return fmt.Errorf("conflicting menu group %q for %q", group, key)
		}
		domains[pos.Domain], groups[group] = pos, pos
	}
	m.positions = positions
	return nil
}
