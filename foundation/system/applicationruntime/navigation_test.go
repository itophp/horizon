package applicationruntime

import (
	"slices"
	"testing"

	genidentity "horizon/foundation/gen/identity"
	ar "horizon/foundation/kernel/applicationruntime"
	"horizon/foundation/system/identity"
	"horizon/foundation/system/navigation"
)

func TestNavigationCatalogUsesRuntimePageVisibility(t *testing.T) {
	const authenticated = ar.AuthenticatedPermission
	root := func(data ...ar.DataSpec) ar.Node {
		return ar.Node{Type: "layout", Layout: &ar.LayoutSpec{Data: data}}
	}
	app := ar.ApplicationV2{ID: "sample", Permission: authenticated, Protocol: &ar.ApplicationV3{
		Providers: []ar.Provider{
			{ID: "badge", Permission: authenticated},
			{ID: "private", Permission: "sample.private.read"},
		},
		Pages: []ar.PageV3{
			{ID: "list", Route: "/sample", TitleKey: "sample:list", Permission: authenticated, Root: root()},
			{ID: "detail", Route: "/sample/:id", Permission: authenticated, Root: root()},
			{ID: "restricted-page", Route: "/sample/restricted", Permission: "sample.private.read", Root: root()},
			{ID: "restricted-data", Route: "/sample/data", Permission: authenticated, Root: root(ar.DataSpec{ID: "records", Provider: "private"})},
		},
		Navigation: []ar.Navigation{
			{PageID: "list", LabelKey: "sample:list", Badge: &ar.NavigationBadge{Provider: "badge"}},
			{PageID: "restricted-page"},
			{PageID: "restricted-data"},
		},
	}, Messages: []ar.LocaleMessage{{Key: "sample:list", En: "Sample", ZhCN: "示例"}}}
	p := &identity.Principal{TenantID: "workspace", Account: &genidentity.AccountRecord{ID: 1}}
	m := Module{Applications: []ar.ApplicationV2{app}}
	got, err := m.NavigationCatalog(identity.WithPrincipal(t.Context(), p), p)
	if err != nil {
		t.Fatal(err)
	}
	var routes []string
	for _, route := range got.Routes {
		routes = append(routes, route.Route)
	}
	if !slices.Equal(routes, []string{"/sample", "/sample/:id"}) {
		t.Fatalf("expected only authorized list and detail routes: %+v", got.Routes)
	}
	if len(got.Items) != 1 || got.Items[0].BadgeSource == nil || got.Items[0].Label == nil || got.Routes[0].Title == nil {
		t.Fatalf("missing menu, badge or translation: %+v", got)
	}
	p.ActingOrganization.OrganizationID = 7
	var scoped navigation.Bootstrap
	m.appendNavigation(&scoped, app, p)
	if len(scoped.Items) != 1 || scoped.Items[0].BadgeSource != nil {
		t.Fatalf("organization binding should hide an unsupported badge provider: %+v", scoped.Items)
	}
}
