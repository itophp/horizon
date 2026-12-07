package applicationruntime_test

import (
	"encoding/json"
	"regexp"
	"testing"

	ar "horizon/foundation/kernel/applicationruntime"
)

func TestCurrentComponentLeavesOuterMarginsToItsContainer(t *testing.T) {
	pattern := regexp.MustCompile(ar.ComponentOuterMarginPattern)
	for _, tc := range []struct {
		class  string
		margin bool
	}{
		{"card-surface mb-4 shadow", true}, {"-mt-2", true}, {"sm:hover:-mx-4", true},
		{"ms-auto", true}, {"lg:mb-[12px]!", true}, {"scroll-mt-8 my-card", false},
		{"space-y-2 p-4 panel", false},
	} {
		if got := pattern.MatchString(tc.class); got != tc.margin {
			t.Errorf("margin pattern on %q = %v", tc.class, got)
		}
	}
	app := validApp()
	component := app.Pages[0].Root.Layout.Children[0].Component
	component.Props["className"] = "mb-4"
	if err := ar.ValidateProtocol(app); err != nil {
		t.Fatal("published margin rejected:", err)
	}
	app.Pages[0].LayoutVersion = ar.CurrentLayoutVersion
	if err := ar.ValidateProtocol(app); err == nil {
		t.Fatal("new static outer margin accepted")
	}
	component.Props["className"] = "scroll-mt-4"
	component.Props["record"] = map[string]any{"className": "mb-4"}
	if err := ar.ValidateProtocol(app); err != nil {
		t.Fatal("unrelated class or nested data blocked:", err)
	}
}

func TestLayoutVersionValidatesSpacingAndStackAtEachBreakpoint(t *testing.T) {
	for _, tc := range []struct {
		name, version, kind string
		props               ar.LayoutProps
		valid               bool
	}{
		{"legacy spacing", "", "grid", ar.LayoutProps{Gap: "10px", Padding: "14px"}, true},
		{"legacy responsive stack field", "", "stack", ar.LayoutProps{Responsive: map[string]ar.LayoutProps{"lg": {Wrap: "wrap"}}}, false},
		{"unknown version", "1.2", "stack", ar.LayoutProps{}, false},
		{"row controls", "1.1", "stack", ar.LayoutProps{Direction: "row", Wrap: "wrap", JustifyContent: "space-between", Align: "end", Gap: "4px 8px", Padding: "0 12px 16px 0px", Responsive: map[string]ar.LayoutProps{"sm": {Direction: "column", Gap: "0", Padding: "32px"}}}, true},
		{"grid align", "1.1", "grid", ar.LayoutProps{Justify: "stretch", Align: "center", Responsive: map[string]ar.LayoutProps{"xl": {Columns: "auto 1fr", Rows: "auto", Width: "reading"}}}, true},
		{"unknown token", "1.1", "grid", ar.LayoutProps{Gap: "14px"}, false},
		{"three gaps", "1.1", "grid", ar.LayoutProps{Gap: "4px 8px 12px"}, false},
		{"fifth inset", "1.1", "grid", ar.LayoutProps{Padding: "0 4px 8px 12px 16px"}, false},
		{"unknown breakpoint", "1.1", "grid", ar.LayoutProps{Responsive: map[string]ar.LayoutProps{"xxl": {Gap: "16px"}}}, false},
		{"nested breakpoint", "1.1", "stack", ar.LayoutProps{Responsive: map[string]ar.LayoutProps{"lg": {Responsive: map[string]ar.LayoutProps{"sm": {Gap: "4px"}}}}}, false},
		{"wrong kind", "1.1", "grid", ar.LayoutProps{Responsive: map[string]ar.LayoutProps{"md": {Direction: "row"}}}, false},
		{"wrong axis", "1.1", "stack", ar.LayoutProps{Justify: "center"}, false},
		{"unsupported wrap", "1.1", "stack", ar.LayoutProps{Wrap: "wrap-reverse"}, false},
		{"legacy class", "1.1", "grid", ar.LayoutProps{ClassName: "p-2"}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			app := validApp()
			app.Pages[0].LayoutVersion = tc.version
			root := app.Pages[0].Root.Layout
			root.Kind, root.Props = tc.kind, tc.props
			if err := ar.ValidateProtocol(app); (err == nil) != tc.valid {
				t.Fatalf("valid=%v, err=%v", tc.valid, err)
			}
		})
	}
}

func TestCurrentLayoutOwnsSiblingGapInsideComponentContent(t *testing.T) {
	app := validApp()
	app.Pages[0].LayoutVersion = ar.CurrentLayoutVersion
	root := app.Pages[0].Root.Layout
	content := &ar.LayoutSpec{ID: "panels", Kind: "stack"}
	root.Children[0].Component.Kind = "card"
	root.Children[0].Component.Content = content
	if err := ar.ValidateProtocol(app); err != nil {
		t.Fatal(err)
	}
	content.Children = []ar.Node{{Type: "layout", Layout: &ar.LayoutSpec{ID: "one", Kind: "grid"}}, {Type: "layout", Layout: &ar.LayoutSpec{ID: "two", Kind: "grid"}}}
	if err := ar.ValidateProtocol(app); err == nil {
		t.Fatal("missing content gap accepted")
	}
	content.Props.Gap = "0"
	if err := ar.ValidateProtocol(app); err != nil {
		t.Fatal(err)
	}
	content.Children[1] = ar.Node{Type: "component", Component: &ar.ComponentSpec{ID: "mixed", Kind: "text", Version: "1.0"}}
	if err := ar.ValidateProtocol(app); err == nil {
		t.Fatal("component mixed with sibling layout accepted")
	}
}

func TestAuthoredLayoutUpgradeAndRetainedPages(t *testing.T) {
	previous := validApp()
	candidate := ar.Canonical(previous)
	if err := ar.RequireCurrentPageLayouts(nil, &candidate); err == nil {
		t.Fatal("new application accepted unversioned layout")
	}
	candidate.Pages[0].Root.Layout.Children[0].Component.Props["labelKey"] = "test:label"
	if err := ar.RequireCurrentPageLayouts(&previous, &candidate); err != nil {
		t.Fatal("non-layout edit rejected:", err)
	}
	candidate.Pages[0].Root.Layout.Children[0].Component.Props["className"] = "mb-4"
	if err := ar.RequireCurrentPageLayouts(&previous, &candidate); err == nil {
		t.Fatal("legacy outer margin edit bypassed layout upgrade")
	}
	delete(candidate.Pages[0].Root.Layout.Children[0].Component.Props, "className")
	component := candidate.Pages[0].Root.Layout.Children[0].Component
	component.Bindings = []ar.Mapping{ar.Const("className", `"mb-4"`)}
	if err := ar.RequireCurrentPageLayouts(&previous, &candidate); err == nil {
		t.Fatal("new dynamic class binding bypassed layout upgrade")
	}
	if err := ar.ValidateProtocol(candidate); err != nil {
		t.Fatal("existing embedded class binding rejected in legacy reader:", err)
	}
	candidate.Pages[0].LayoutVersion = ar.CurrentLayoutVersion
	if err := ar.ValidateProtocol(candidate); err == nil {
		t.Fatal("dynamic class binding accepted in a current layout")
	}
	component.Bindings = []ar.Mapping{ar.Const("labelKey", `"test:title"`)}
	if err := ar.ValidateProtocol(candidate); err != nil {
		t.Fatal("ordinary component binding rejected:", err)
	}
	candidate.Pages[0].LayoutVersion = ""
	candidate.Pages[0].Root.Layout.Children[0].Component.Content = &ar.LayoutSpec{ID: "nested", Kind: "stack"}
	if err := ar.RequireCurrentPageLayouts(&previous, &candidate); err == nil {
		t.Fatal("edited unversioned nested layout accepted")
	}
	candidate.Pages[0].LayoutVersion = ar.CurrentLayoutVersion
	if err := ar.RequireCurrentPageLayouts(&previous, &candidate); err != nil {
		t.Fatal(err)
	}
	published := ar.Canonical(candidate)
	candidate.Pages[0].LayoutVersion = ""
	if err := ar.RequireCurrentPageLayouts(&published, &candidate); err == nil {
		t.Fatal("layout version downgrade accepted")
	}
	candidate = ar.Canonical(previous)
	added := candidate.Pages[0]
	added.ID = "second"
	candidate.Pages = append(candidate.Pages, added)
	if err := ar.RequireCurrentPageLayouts(&previous, &candidate); err == nil {
		t.Fatal("unversioned new page in existing app accepted")
	}
}

func TestCurrentRootStackSurvivesPlatformGrid(t *testing.T) {
	app := validApp()
	app.Pages[0].LayoutVersion = ar.CurrentLayoutVersion
	root := app.Pages[0].Root.Layout
	root.Kind, root.Props = "stack", ar.LayoutProps{Direction: "row", Wrap: "wrap"}
	result := ar.WithPageGrid(ar.ApplicationV2{Protocol: &app})
	page := result.Protocol.Pages[0]
	child := page.Root.Layout.Children[0].Layout
	if page.Root.Layout.Kind != "grid" || child.Kind != "stack" || child.Props.Direction != "row" || child.Props.Wrap != "wrap" {
		t.Fatalf("lost authored stack: %+v", child)
	}
	if err := ar.ValidateProtocol(*result.Protocol); err != nil {
		t.Fatal(err)
	}
	if root.Props.ColumnSpan != nil || app.Pages[0].Root.Layout != root {
		t.Fatal("presentation mutated the stored page")
	}
}

func TestDesignerDiscoversTheExecutedLayoutContract(t *testing.T) {
	layouts := map[string]bool{}
	for _, contract := range ar.UIContracts() {
		if contract.Category != "layout" || contract.Version != ar.CurrentLayoutVersion {
			continue
		}
		schema, err := json.Marshal(ar.LayoutPropsSchema(contract.Name))
		if err != nil || contract.PropsSchema != string(schema) {
			t.Fatalf("layout contract %s drift: %v", contract.Name, err)
		}
		raw, err := json.Marshal(contract)
		if err != nil || len(raw) > 20000 {
			t.Fatalf("layout contract %s exceeds the discovery budget", contract.Name)
		}
		layouts[contract.Name] = true
	}
	if len(layouts) != 5 {
		t.Fatalf("layout contracts: %v", layouts)
	}
}
