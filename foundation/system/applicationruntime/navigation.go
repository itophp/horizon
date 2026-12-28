package applicationruntime

import (
	"context"
	"slices"

	ar "horizon/foundation/kernel/applicationruntime"
	"horizon/foundation/system/identity"
	"horizon/foundation/system/navigation"
	"horizon/internal/repository/dbgen"
)

// NavigationCatalog is the read model used by navigation.menu.read. It shares
// the Runtime visibility rules and never projects page layouts or actions.
func (m *Module) NavigationCatalog(ctx context.Context, principal *identity.Principal) (navigation.Bootstrap, error) {
	return m.NavigationCatalogWith(ctx, principal, m.Pool)
}

// HomeSources checks the effective tenant snapshot on the caller's connection.
// A visible provider and a navigable destination are independent privileges.
func (m *Module) HomeSources(ctx context.Context, p *identity.Principal, db dbgen.DBTX) (map[string]navigation.HomeSource, error) {
	apps, err := m.enabledCatalogWith(ctx, p, db, "")
	if err != nil {
		return nil, err
	}
	index := make(map[string]navigation.HomeSource, len(apps))
	for _, app := range apps {
		if app.Protocol == nil || !canOpenRuntime(p, app.Permission) {
			continue
		}
		row := navigation.HomeSource{Source: app.Source, Providers: map[string]ar.CapabilityRef{}, Menus: map[string]bool{}}
		for _, provider := range app.Protocol.Providers {
			ref := provider.Capability
			def, ok := m.Definitions[ref.Name+"@"+ref.Version]
			if ok && def.ReadOnly && provider.Permission == def.Authority() && provider.ResultPath == "" && len(provider.Select) == 0 && m.protocolProviderVisible(provider, p) {
				row.Providers[provider.ID] = ref
			}
		}
		var catalog navigation.Bootstrap
		m.appendNavigation(&catalog, app, p)
		for _, item := range catalog.Items {
			row.Menus[item.Key] = true
		}
		index[app.ID] = row
	}
	return index, nil
}

// NavigationCatalogWith lets a menu write recheck visibility in its own
// transaction without reserving another connection from the pool.
func (m *Module) NavigationCatalogWith(ctx context.Context, principal *identity.Principal, db dbgen.DBTX) (navigation.Bootstrap, error) {
	result := navigation.Bootstrap{Items: []navigation.MenuItem{}, Routes: []navigation.Route{}}
	sources, err := m.enabledCatalogWith(ctx, principal, db, "")
	if err != nil {
		return result, err
	}
	for _, source := range sources {
		m.appendNavigation(&result, source, principal)
	}
	return result, nil
}

// A platform page with independently authorized tabs uses the same any-of
// rule as its menu. A page with a specific permission keeps that permission.
func canOpenRuntimePage(principal *identity.Principal, page ar.PageV3) bool {
	if !canOpenRuntime(principal, page.Permission) {
		return false
	}
	if page.Permission == ar.AuthenticatedPermission {
		for _, menu := range navigation.PlatformMenus() {
			if menu.RequiresRuntimePage && menu.Route == page.Route {
				return slices.ContainsFunc(menu.Permissions, principal.Can)
			}
		}
	}
	return true
}

func (m *Module) appendNavigation(result *navigation.Bootstrap, source ar.ApplicationV2, principal *identity.Principal) {
	if source.Protocol == nil || !canOpenRuntime(principal, source.Permission) {
		return
	}
	providers := map[string]ar.Provider{}
	allowedProviders := map[string]bool{}
	for _, provider := range source.Protocol.Providers {
		if m.protocolProviderVisible(provider, principal) {
			providers[provider.ID] = provider
			allowedProviders[provider.ID] = true
		}
	}
	messages := map[string]*ar.LocaleMessage{}
	for _, message := range source.Messages {
		messages[message.Key] = &message
	}
	routes := map[string]string{}
	for _, page := range source.Protocol.Pages {
		if !canOpenRuntimePage(principal, page) || !protocolLayoutAccessible(page.Root, allowedProviders) {
			continue
		}
		routes[page.ID] = page.Route
		result.Routes = append(result.Routes, navigation.Route{
			ApplicationID: source.ID, PageID: page.ID, Route: page.Route,
			TitleKey: page.TitleKey, Title: messages[page.TitleKey],
		})
	}
	for _, nav := range source.Protocol.Navigation {
		route := routes[nav.PageID]
		if route == "" {
			continue
		}
		item := navigation.MenuItem{
			Key: source.ID + "/" + nav.PageID, ApplicationID: source.ID,
			ApplicationLabelKey: source.LabelKey, ApplicationLabel: messages[source.LabelKey], LabelKey: nav.LabelKey,
			Label: messages[nav.LabelKey], Icon: nav.Icon, Route: route,
		}
		if nav.Badge != nil {
			if provider, ok := providers[nav.Badge.Provider]; ok {
				input := make([]navigation.BadgeInput, 0, len(provider.Input))
				for _, binding := range provider.Input {
					input = append(input, navigation.BadgeInput{Target: binding.Target, Literal: binding.Value.Literal})
				}
				item.BadgeSource = &navigation.BadgeSource{
					MetadataVersion: source.MetadataVersion, Badge: *nav.Badge,
					Provider: navigation.BadgeProvider{ID: provider.ID, Capability: provider.Capability,
						Permission: provider.Permission, Input: input, ResultPath: provider.ResultPath},
					Label: messages[nav.Badge.LabelKey],
				}
			}
		}
		result.Items = append(result.Items, item)
	}
}
