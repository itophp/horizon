package navigation

import (
	"cmp"
	"context"
	"slices"

	ar "horizon/foundation/kernel/applicationruntime"
	"horizon/foundation/kernel/capability/contracts"
	"horizon/foundation/system/identity"
	"horizon/internal/repository/dbgen"
)

// MenuPosition is a display path. It never replaces the owning application,
// the menu key, or the grants used to project the destination and its badge.
type MenuPosition struct {
	Domain      string           `json:"domain"`
	DomainLabel ar.LocaleMessage `json:"domainLabel"`
	DomainIcon  string           `json:"domainIcon"`
	DomainOrder int              `json:"domainOrder"`
	Group       string           `json:"group"`
	GroupLabel  ar.LocaleMessage `json:"groupLabel"`
	GroupOrder  int              `json:"groupOrder"`
	Workspace   string           `json:"workspace"`
	Recommended bool             `json:"recommended"`
}

func directoryDefinition() contracts.Definition {
	d := bootstrapDefinition()
	d.Version = BootstrapVersion
	d.Title = "Read grouped console navigation"
	d.Description = "Return the signed-in user's visible menu paths, personal shortcuts and Runtime routes."
	d.Entities = append(d.Entities, "runtime_menu_placement", menuVisit)
	d.Reads = d.Entities
	menu := d.Output.Properties["items"].Items
	text := &contracts.Schema{Type: "string"}
	number := &contracts.Schema{Type: "integer"}
	label := menu.Properties["label"]
	menu.Properties["applicationLabel"] = label
	menu.Properties["position"] = contracts.Object(map[string]*contracts.Schema{
		"domain": text, "domainLabel": label, "domainIcon": text, "domainOrder": number,
		"group": text, "groupLabel": label, "groupOrder": number, "workspace": {Type: "string", Enum: []string{"applications", "system"}}, "recommended": contracts.Bool(),
	}, "domain", "domainLabel", "domainIcon", "domainOrder", "group", "groupLabel", "groupOrder", "workspace", "recommended")
	menu.Required = append(menu.Required, "position")
	d.Output.Properties["shortcuts"] = contracts.Array(text, 0, shortcutLimit)
	d.Output.Properties["revision"] = text
	d.Output.Required = append(d.Output.Required, "shortcuts", "revision")
	return d
}

func (m *Module) readDirectory(ctx context.Context, _ contracts.Input) (contracts.Output, error) {
	p, err := identity.Current(ctx)
	if err != nil || p.Account.ID <= 0 || p.TenantID == "" {
		return contracts.Output{}, contracts.Problem("unauthenticated")
	}
	result, err := m.visibleMenus(ctx, p, m.Pool)
	if err != nil {
		return contracts.Output{}, err
	}
	result.Revision, err = m.applyPlacements(ctx, p, result.Items)
	if err != nil {
		return contracts.Output{}, err
	}
	sortMenus(result.Items)
	result.Shortcuts, err = m.shortcuts(ctx, p, result.Items)
	if err != nil {
		return contracts.Output{}, err
	}
	return bootstrapOutput(result)
}

// visibleMenus is shared by the directory and both transactional writes.
// A write must read the published catalog on its own transaction connection.
func (m *Module) visibleMenus(ctx context.Context, p *identity.Principal, db dbgen.DBTX) (Bootstrap, error) {
	if m.runtimeNavigation == nil {
		return Bootstrap{}, contracts.Problem("unavailable")
	}
	result, err := m.runtimeNavigation(ctx, p, db)
	if err != nil {
		return Bootstrap{}, err
	}
	// The old statistics URL is now a redirect. Agent usage remains a
	// workbench subpage, not an independently ranked console destination.
	result.Routes = slices.DeleteFunc(result.Routes, func(r Route) bool { return r.ApplicationID == "analytics" })
	result.Items = slices.DeleteFunc(result.Items, func(item MenuItem) bool { return item.ApplicationID == "analytics" || item.Route == "/ai/usage" })
	orders, err := m.menuOrderWith(ctx, p.TenantID, db)
	if err != nil {
		return Bootstrap{}, err
	}
	platform := append(PlatformMenus(), m.AdditionalMenus...)
	completeWithMenus(&result, orders, p.Can, platform)
	for i := range result.Items {
		item := &result.Items[i]
		position, declared := m.positions[item.Key]
		if !declared {
			// Existing tenant-authored menus have an application label but
			// no deployment placement. Keep them under their original owner.
			label := ar.LocaleMessage{Key: item.ApplicationLabelKey}
			if item.ApplicationLabel != nil {
				label = *item.ApplicationLabel
			}
			position = MenuPosition{Domain: "app." + item.ApplicationID, DomainLabel: label, DomainIcon: "boxes", DomainOrder: 100,
				Group: "pages", GroupLabel: ar.LocaleMessage{Key: "navigation:pages", En: "Pages", ZhCN: "功能页面"}, GroupOrder: 1, Workspace: "applications"}
		}
		item.Position = &position
	}
	return result, nil
}

func sortMenus(items []MenuItem) {
	slices.SortStableFunc(items, func(a, b MenuItem) int {
		x, y := a.Position, b.Position
		if order := cmp.Or(cmp.Compare(x.DomainOrder, y.DomainOrder), cmp.Compare(x.Domain, y.Domain),
			cmp.Compare(x.GroupOrder, y.GroupOrder), cmp.Compare(x.Group, y.Group)); order != 0 {
			return order
		}
		return compareMenuOrder(a, b)
	})
}
