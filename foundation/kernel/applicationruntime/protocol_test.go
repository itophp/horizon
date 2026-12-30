package applicationruntime_test

import (
	ar "horizon/foundation/kernel/applicationruntime"
	"horizon/foundation/kernel/capability/contracts"
	"slices"
	"strings"
	"testing"
)

func TestAssembleNavigationBadge(t *testing.T) {
	for _, tc := range []struct {
		name   string
		change func(*ar.ApplicationV3, *contracts.Definition)
		want   string
	}{
		{name: "valid static input"},
		{name: "old definition", change: func(app *ar.ApplicationV3, _ *contracts.Definition) {
			app.Navigation[0].Badge = nil
		}},
		{name: "missing provider", change: func(app *ar.ApplicationV3, _ *contracts.Definition) {
			app.Navigation[0].Badge.Provider = "missing"
		}, want: "provider, field and labelKey"},
		{name: "dynamic input", change: func(app *ar.ApplicationV3, _ *contracts.Definition) {
			app.Providers[0].Input = []ar.Mapping{ar.Bind("status", "query.status")}
		}, want: "static values"},
		{name: "noninteger output", change: func(_ *ar.ApplicationV3, definition *contracts.Definition) {
			definition.Output.Properties["count"] = &contracts.Schema{Type: "number"}
		}, want: "nonnegative integer"},
		{name: "forbidden origin", change: func(_ *ar.ApplicationV3, definition *contracts.Definition) {
			definition.AllowedOrigins = []contracts.Origin{contracts.OriginEvent}
		}, want: "low-risk browser reads"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			app := validApp()
			app.Permission = "test.capability"
			app.Pages[0].Permission = app.Permission
			app.Pages[0].Root.Layout.Data = nil
			app.Pages[0].Root.Layout.Children = nil
			app.Providers[0].KeyField = "count"
			app.Providers[0].Input = []ar.Mapping{ar.Const("status", `"pending"`)}
			app.Navigation = []ar.Navigation{{PageID: app.Pages[0].ID, LabelKey: "test:title", Badge: &ar.NavigationBadge{
				Provider: app.Providers[0].ID, Field: "count", LabelKey: "test:count",
			}}}
			definition := contracts.Definition{
				Name: app.Permission, Version: "1.0.0", Permission: "test:read",
				Risk: contracts.RiskLow, Approval: contracts.ApprovalAuto, ReadOnly: true,
				Input:  contracts.Object(map[string]*contracts.Schema{"status": contracts.Str(1, 20)}, "status"),
				Output: contracts.Object(map[string]*contracts.Schema{"count": contracts.Int(0, 9999)}, "count"),
			}
			if tc.change != nil {
				tc.change(&app, &definition)
			}
			apps, err := ar.Assemble([]ar.ApplicationV2{{
				Protocol: &app, ID: app.ID, Version: app.Version, Source: app.Source,
				SchemaVersion: app.SchemaVersion, RuntimeCompatibility: app.RuntimeCompatibility,
				Permission: app.Permission, Route: app.Route, LabelKey: app.LabelKey,
			}}, nil, []contracts.Definition{definition})
			if tc.want != "" {
				if err == nil || !strings.Contains(err.Error(), tc.want) {
					t.Fatalf("expected %q, got %v", tc.want, err)
				}
			} else if err != nil || (apps[0].Navigation[0].Badge == nil) != (app.Navigation[0].Badge == nil) {
				t.Fatalf("unexpected navigation projection: %v, %v", apps, err)
			}
		})
	}
}

func validApp() ar.ApplicationV3 {
	return ar.ApplicationV3{
		SchemaVersion: "3.0", ID: "test", Version: "1.0.0",
		Source: "test.source", RuntimeCompatibility: "3.0",
		LabelKey: "test:title", Permission: "test:read", Route: "/test",
		Pages: []ar.PageV3{{
			SchemaVersion: "3.0", ID: "test.page", Route: "/test",
			TitleKey: "test:title", Permission: "test:read",
			Root: ar.Node{
				Type: "layout",
				Layout: &ar.LayoutSpec{
					ID: "root", Kind: "grid",
					Props: ar.LayoutProps{Columns: "1fr", Gap: "16px"},
					Data: []ar.DataSpec{
						{ID: "items", Provider: "test.provider"},
					},
					Children: []ar.Node{
						{Type: "component", Component: &ar.ComponentSpec{
							ID: "table", Kind: "data-table", Version: "1.0",
							Data:  "$items",
							Props: map[string]any{"selectable": true},
						}},
					},
				},
			},
		}},
		Providers: []ar.Provider{
			{ID: "test.provider", Capability: ar.Ref("test.capability")},
		},
	}
}

func TestValidAppPasses(t *testing.T) {
	app := validApp()
	if err := ar.ValidateProtocol(app); err != nil {
		t.Fatal("valid app rejected:", err)
	}
}

func TestAuthenticatedPluginBindsOnlyDeclaredProviders(t *testing.T) {
	app := validApp()
	app.Permission = ar.AuthenticatedPermission
	app.Pages[0].Permission = app.Permission
	app.Providers[0].KeyField = "id"
	app.Providers[0].Permission = ar.AuthenticatedPermission
	wrapper := ar.ApplicationV2{
		Protocol: &app, ID: app.ID, Version: app.Version, Source: app.Source,
		SchemaVersion: app.SchemaVersion, RuntimeCompatibility: app.RuntimeCompatibility,
		Permission: app.Permission, Route: app.Route, LabelKey: app.LabelKey,
	}
	d := contracts.Definition{
		Name: "test.capability", Version: "1.0.0", ReadOnly: true,
		Authorization: contracts.AuthorizationAuthenticated, Tags: []string{contracts.AuthenticatedProviderTag},
		Input: contracts.Object(nil), Output: contracts.Object(map[string]*contracts.Schema{"id": contracts.Int(1, 10)}, "id"),
	}
	assemble := func() ([]ar.ApplicationV2, error) {
		return ar.Assemble([]ar.ApplicationV2{wrapper}, nil, []contracts.Definition{d})
	}
	apps, err := assemble()
	if err != nil || apps[0].Protocol.Providers[0].Permission != ar.AuthenticatedPermission {
		t.Fatalf("member provider was not bound: %v, %v", apps, err)
	}
	d.Authorization = ""
	if _, err = assemble(); err == nil {
		t.Fatal("provider tag alone exposed an undeclared capability")
	}
	d.Permission = "test:read"
	apps, err = assemble()
	if err != nil || apps[0].Protocol.Providers[0].Permission != d.Name {
		t.Fatalf("page overrode the provider's own grant: %v, %v", apps, err)
	}
}

func TestRejectsWrongSchemaVersion(t *testing.T) {
	app := validApp()
	app.SchemaVersion = "2.0"
	if err := ar.ValidateProtocol(app); err == nil {
		t.Fatal("wrong schema version accepted")
	}
}

func TestRejectsNonLayoutRoot(t *testing.T) {
	app := validApp()
	app.Pages[0].Root = ar.Node{Type: "component", Component: &ar.ComponentSpec{
		ID: "root", Kind: "text", Version: "1.0",
	}}
	if err := ar.ValidateProtocol(app); err == nil {
		t.Fatal("component root accepted")
	}
}

func TestRejectsMultipleComponentsInLayout(t *testing.T) {
	app := validApp()
	app.Pages[0].Root.Layout.Children = []ar.Node{
		{Type: "component", Component: &ar.ComponentSpec{ID: "c1", Kind: "text", Version: "1.0"}},
		{Type: "component", Component: &ar.ComponentSpec{ID: "c2", Kind: "text", Version: "1.0"}},
	}
	if err := ar.ValidateProtocol(app); err == nil {
		t.Fatal("two components in one layout accepted")
	}
}

func TestAllowsMultipleLayoutsInLayout(t *testing.T) {
	app := validApp()
	app.Pages[0].Root.Layout.Children = []ar.Node{
		{Type: "layout", Layout: &ar.LayoutSpec{ID: "l1", Kind: "grid"}},
		{Type: "layout", Layout: &ar.LayoutSpec{ID: "l2", Kind: "grid"}},
		{Type: "layout", Layout: &ar.LayoutSpec{ID: "l3", Kind: "stack"}},
	}
	if err := ar.ValidateProtocol(app); err != nil {
		t.Fatal("multiple layouts rejected:", err)
	}
}

func TestGridColumnPlacement(t *testing.T) {
	for _, tc := range []struct {
		name   string
		kind   string
		parent ar.LayoutProps
		child  ar.LayoutProps
		want   string
	}{
		{
			name:   "responsive grid and span",
			parent: ar.LayoutProps{GridColumns: new(12), Responsive: map[string]ar.LayoutProps{"lg": {GridColumns: new(24)}}},
			child:  ar.LayoutProps{ColumnSpan: new(6), Responsive: map[string]ar.LayoutProps{"lg": {ColumnSpan: new(18)}}},
		},
		{
			name:   "invalid track count",
			parent: ar.LayoutProps{GridColumns: new(16)},
			want:   "gridColumns must be 12 or 24",
		},
		{
			name:   "track count on stack",
			kind:   "stack",
			parent: ar.LayoutProps{GridColumns: new(12)},
			want:   "gridColumns requires a grid",
		},
		{
			name:   "conflicting template",
			parent: ar.LayoutProps{GridColumns: new(12), Columns: "1fr 1fr"},
			want:   "without columns or areas",
		},
		{
			name:   "legacy parent",
			parent: ar.LayoutProps{Columns: "1fr"},
			child:  ar.LayoutProps{ColumnSpan: new(1)},
			want:   "columnSpan requires a parent with gridColumns",
		},
		{
			name:   "zero span",
			parent: ar.LayoutProps{GridColumns: new(12)},
			child:  ar.LayoutProps{ColumnSpan: new(0)},
			want:   "columnSpan must be between 1 and 24",
		},
		{
			name:   "span exceeds parent at a breakpoint",
			parent: ar.LayoutProps{GridColumns: new(24), Responsive: map[string]ar.LayoutProps{"md": {GridColumns: new(12)}}},
			child:  ar.LayoutProps{ColumnSpan: new(18), Responsive: map[string]ar.LayoutProps{"lg": {ColumnSpan: new(8)}}},
			want:   "md: columnSpan 18 exceeds parent gridColumns 12",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			app := validApp()
			root := app.Pages[0].Root.Layout
			if tc.kind != "" {
				root.Kind = tc.kind
			}
			root.Props = tc.parent
			root.Children = []ar.Node{{Type: "layout", Layout: &ar.LayoutSpec{
				ID: "item", Kind: "stack", Props: tc.child, Children: root.Children,
			}}}
			err := ar.ValidateProtocol(app)
			if tc.want == "" && err != nil {
				t.Fatalf("valid grid rejected: %v", err)
			}
			if tc.want != "" && (err == nil || !strings.Contains(err.Error(), tc.want)) {
				t.Fatalf("expected %q, got %v", tc.want, err)
			}
		})
	}
}

func TestWithPageGrid(t *testing.T) {
	app := ar.ApplicationV2{Protocol: new(validApp()), DefinitionDigest: "published-digest"}
	source := app.Protocol.Pages[0].Root.Layout
	source.Kind = "stack"
	source.Props = ar.LayoutProps{Gap: "16px"}
	result := ar.WithPageGrid(app)
	root := result.Protocol.Pages[0].Root.Layout
	if root.ID != source.ID || root.Kind != "grid" || root.Props.GridColumns == nil || *root.Props.GridColumns != 12 || root.Props.Gap != "16px" {
		t.Fatalf("expected a 12-column page with its original spacing, got %+v", root)
	}
	region := root.Children[0].Layout
	if region == nil || region.Props.ColumnSpan == nil || *region.Props.ColumnSpan != 12 {
		t.Fatal("direct component should occupy a full-width region")
	}
	component, bindings := ar.FindAIComponent(result.Protocol.Pages[0].Root, "table")
	if component == nil || bindings["$items"].Provider != "test.provider" {
		t.Fatalf("page data binding did not survive the grid projection: %v", bindings)
	}
	if err := ar.ValidateProtocol(*result.Protocol); err != nil {
		t.Fatal(err)
	}
	if result.DefinitionDigest != app.DefinitionDigest || source.Kind != "stack" || source.Props.GridColumns != nil || source.Children[0].Component == nil {
		t.Fatal("grid projection changed the source snapshot")
	}
}

func TestWithPageGridPreservesExplicitLayout(t *testing.T) {
	app := ar.ApplicationV2{Protocol: new(validApp())}
	source := app.Protocol.Pages[0].Root.Layout
	source.Props.Columns = "2fr 1fr"
	root := ar.WithPageGrid(app).Protocol.Pages[0].Root.Layout
	if root.ID == source.ID || root.Children[0].Layout.Props.Columns != source.Props.Columns {
		t.Fatal("custom track layout was overwritten")
	}
	source.Props = ar.LayoutProps{GridColumns: new(24)}
	if authored := ar.WithPageGrid(app).Protocol.Pages[0].Root.Layout; authored != source {
		t.Fatal("authored 24-column grid was replaced")
	}
}

func TestRejectsUndefinedDataReference(t *testing.T) {
	app := validApp()
	app.Pages[0].Root.Layout.Children = []ar.Node{
		{Type: "component", Component: &ar.ComponentSpec{
			ID: "table", Kind: "data-table", Version: "1.0", Data: "$undefined",
		}},
	}
	if err := ar.ValidateProtocol(app); err == nil {
		t.Fatal("undefined data reference accepted")
	}
}

func TestAllowsAncestorDataReference(t *testing.T) {
	app := validApp()
	app.Pages[0].Root.Layout.Children = []ar.Node{
		{Type: "layout", Layout: &ar.LayoutSpec{
			ID: "child", Kind: "grid",
			Children: []ar.Node{
				{Type: "component", Component: &ar.ComponentSpec{
					ID: "table", Kind: "data-table", Version: "1.0", Data: "$items",
				}},
			},
		}},
	}
	if err := ar.ValidateProtocol(app); err != nil {
		t.Fatal("ancestor data reference rejected:", err)
	}
}

func TestRejectsUnknownLayoutKind(t *testing.T) {
	app := validApp()
	app.Pages[0].Root.Layout.Kind = "unknown"
	if err := ar.ValidateProtocol(app); err == nil {
		t.Fatal("unknown layout kind accepted")
	}
}

func TestRejectsUnknownProvider(t *testing.T) {
	app := validApp()
	app.Pages[0].Root.Layout.Data[0].Provider = "missing.provider"
	if err := ar.ValidateProtocol(app); err == nil {
		t.Fatal("unknown provider accepted")
	}
}

func TestRejectsInvalidEventAction(t *testing.T) {
	app := validApp()
	app.Pages[0].Root.Layout.Children = []ar.Node{
		{Type: "component", Component: &ar.ComponentSpec{
			ID: "btn", Kind: "button", Version: "1.0", Data: "$items",
			Events: []ar.EventBinding{{Event: "click", Action: "unknown", Target: "x"}},
		}},
	}
	if err := ar.ValidateProtocol(app); err == nil {
		t.Fatal("invalid event action accepted")
	}
}

func TestRejectsUnregisteredComponentContract(t *testing.T) {
	app := validApp()
	app.Pages[0].Root.Layout.Children[0].Component.Kind = "custom-view"
	if err := ar.ValidateProtocol(app); err == nil {
		t.Fatal("unregistered component accepted")
	}
}

func TestContentSlotsFollowRegisteredComponentContract(t *testing.T) {
	app := validApp()
	component := app.Pages[0].Root.Layout.Children[0].Component
	component.Kind = "dialog"
	component.Props = map[string]any{"titleKey": "runtime:design.preview"}
	component.Content = &ar.LayoutSpec{
		ID:   "dialog-body",
		Kind: "grid",
		Children: []ar.Node{{Type: "component", Component: &ar.ComponentSpec{
			ID: "message", Kind: "text", Version: "1.0",
		}}},
	}
	if err := ar.ValidateProtocol(app); err != nil {
		t.Fatal(err)
	}
	component.Kind = "text"
	if err := ar.ValidateProtocol(app); err == nil {
		t.Fatal("component without a content slot accepted nested layout")
	}
}

func TestRejectsUnsafeOrUnbudgetedStyleStrings(t *testing.T) {
	app := validApp()
	app.Pages[0].Root.Layout.Props.ClassName = "panel panel--primary"
	if err := ar.ValidateProtocol(app); err != nil {
		t.Fatal(err)
	}
	app.Pages[0].Root.Layout.Props.ClassName = "panel\"><script>"
	if err := ar.ValidateProtocol(app); err == nil {
		t.Fatal("unsafe layout class accepted")
	}
	app.Pages[0].Root.Layout.Props.ClassName = ""
	app.Pages[0].Root.Layout.Children[0].Component.Props["style"] = map[string]any{"color": "red"}
	if err := ar.ValidateProtocol(app); err == nil {
		t.Fatal("inline component style accepted")
	}
	delete(app.Pages[0].Root.Layout.Children[0].Component.Props, "style")
	app.Pages[0].Root.Layout.Props.Columns = strings.Repeat("1fr ", 501)
	if err := ar.ValidateProtocol(app); err == nil {
		t.Fatal("unbudgeted style string accepted")
	}
}

func TestRejectsMaxDepth(t *testing.T) {
	app := validApp()
	// Build a chain deeper than maxDepth (10)
	root := app.Pages[0].Root.Layout
	current := root
	for i := 0; i < 15; i++ {
		child := &ar.Node{Type: "layout", Layout: &ar.LayoutSpec{
			ID: "deep", Kind: "grid",
		}}
		current.Children = []ar.Node{*child}
		current = child.Layout
	}
	if err := ar.ValidateProtocol(app); err == nil {
		t.Fatal("max depth exceeded accepted")
	}
}

func TestValidNestedLayoutWithComponentPerLevel(t *testing.T) {
	app := validApp()
	app.Pages[0].Root.Layout.Children = []ar.Node{
		{Type: "layout", Layout: &ar.LayoutSpec{
			ID: "header", Kind: "grid", Props: ar.LayoutProps{Columns: "auto 1fr", Gap: "8px"},
			Children: []ar.Node{
				{Type: "component", Component: &ar.ComponentSpec{ID: "title", Kind: "text", Version: "1.0"}},
			},
		}},
		{Type: "layout", Layout: &ar.LayoutSpec{
			ID: "body", Kind: "grid", Props: ar.LayoutProps{Columns: "1fr 3fr", Gap: "16px"},
			Children: []ar.Node{
				{Type: "layout", Layout: &ar.LayoutSpec{ID: "sidebar", Kind: "sidebar"}},
				{Type: "layout", Layout: &ar.LayoutSpec{
					ID: "main", Kind: "grid",
					Children: []ar.Node{
						{Type: "component", Component: &ar.ComponentSpec{
							ID: "table", Kind: "data-table", Version: "1.0", Data: "$items",
						}},
					},
				}},
			},
		}},
	}
	if err := ar.ValidateProtocol(app); err != nil {
		t.Fatal("valid nested layout rejected:", err)
	}
}

func TestProtocolCapabilityReferencesUsePinnedComponentVersions(t *testing.T) {
	app := validApp()
	table := app.Pages[0].Root.Layout.Children[0].Component
	table.Props["detailCapability"] = "record.get"
	table.Props["detailVersion"] = "1.3.0"
	table.Props["delete"] = map[string]any{"capability": "record.remove", "version": "1.0.1"}
	table.Props["form"] = map[string]any{"capability": ar.Ref("record.create")}
	table.Events = []ar.EventBinding{
		{Action: "navigate", Target: "ignored.route@1.0.0"},
		{Action: "invoke", Target: "record.create@1.0.0"},
		{Action: "invoke", Target: "record.publish@2.0.0",
			Reauthenticate: &ar.Reauthentication{Capability: ar.Ref("record.verify")}},
	}
	shared := []ar.CapabilityRef{
		{Name: "record.get", Version: "1.3.0"}, {Name: "record.remove", Version: "1.0.1"},
		ar.Ref("record.create"), {Name: "record.publish", Version: "2.0.0"},
	}
	check := func(got []ar.CapabilityRef, extra ar.CapabilityRef) {
		t.Helper()
		if len(got) != len(shared)+1 {
			t.Fatalf("unexpected or duplicate references: %v", got)
		}
		for _, ref := range append(shared, extra) {
			if !slices.Contains(got, ref) {
				t.Errorf("missing %v from %v", ref, got)
			}
		}
	}
	// A consuming action owns its proof during candidate validation. A live
	// page also needs the proof reference to submit the bound form.
	check(ar.ProtocolCapabilityRefs(app), ar.Ref("test.capability"))
	check(ar.ProtocolPageCapabilityRefs(app.Pages[0]), ar.Ref("record.verify"))
}
