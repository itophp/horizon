package navigation

import (
	"context"
	"testing"

	ar "horizon/foundation/kernel/applicationruntime"
	"horizon/foundation/kernel/capability/contracts"
	"horizon/foundation/kernel/plugin"
	"horizon/foundation/system/identity"
	"horizon/internal/repository/dbgen"
)

type widgetPlugin struct {
	plugin.Plugin
	widgets []WidgetContribution
}

func (p widgetPlugin) Manifest() plugin.Manifest         { return plugin.Manifest{ID: "sample"} }
func (p widgetPlugin) HomeWidgets() []WidgetContribution { return p.widgets }

func TestHomeWidgetRegistrationAndVisibility(t *testing.T) {
	ref := ar.Ref("sample.count")
	app := ar.ApplicationV2{ID: "sample", Source: "sample", Protocol: &ar.ApplicationV3{
		Providers:  []ar.Provider{{ID: "summary", Permission: ref.Name, Capability: ref}},
		Navigation: []ar.Navigation{{PageID: "index"}},
	}}
	d := contracts.Definition{Name: ref.Name, Version: ref.Version, Application: "sample", ReadOnly: true, Permission: ref.Name,
		Input: contracts.Object(map[string]*contracts.Schema{}), Output: contracts.Object(map[string]*contracts.Schema{"count": {Type: "integer"}}, "count")}
	c := WidgetContribution{HomeWidget: HomeWidget{Key: "sample.count", Version: "1", ApplicationID: "sample",
		Title: ar.LocaleMessage{Key: "sample.count", ZhCN: "汇总", En: "Summary"}, Renderer: "count", RendererVersion: "1.0",
		MenuKey: "sample/index", Sizes: []string{"half"}, DefaultSize: "half"},
		Provider: "summary", Capability: ref, Field: "count", Input: contracts.Input{}}
	src := HomeSource{Source: "sample", Providers: map[string]ar.CapabilityRef{"summary": ref}, Menus: map[string]bool{}}
	sources := func(context.Context, *identity.Principal, dbgen.DBTX) (map[string]HomeSource, error) {
		return map[string]HomeSource{"sample": src}, nil
	}
	m := New(nil)
	register := func(d contracts.Definition, widgets ...WidgetContribution) error {
		return m.AttachWidgets(plugin.New(widgetPlugin{widgets: widgets}), []ar.ApplicationV2{app}, map[string]contracts.Definition{d.Key(): d}, sources)
	}
	if register(d, c, c) == nil {
		t.Fatal("duplicate key accepted")
	}
	for name, mutate := range map[string]func(*WidgetContribution, *contracts.Definition){
		"foreign app":      func(w *WidgetContribution, _ *contracts.Definition) { w.ApplicationID = "elsewhere" },
		"foreign provider": func(_ *WidgetContribution, d *contracts.Definition) { d.Application = "elsewhere" },
		"provider version": func(w *WidgetContribution, _ *contracts.Definition) { w.Capability.Version = "9.0.0" },
		"write":            func(_ *WidgetContribution, d *contracts.Definition) { d.ReadOnly = false },
		"confidential summary": func(_ *WidgetContribution, d *contracts.Definition) {
			d.Output = contracts.Object(map[string]*contracts.Schema{"count": contracts.ConfidentialField(contracts.Int(0, 99))}, "count")
		},
		"mismatched permission": func(_ *WidgetContribution, d *contracts.Definition) { d.Permission = "" },
		"origin": func(_ *WidgetContribution, d *contracts.Definition) {
			d.AllowedOrigins = []contracts.Origin{contracts.OriginHumanUI}
		},
		"input":    func(w *WidgetContribution, _ *contracts.Definition) { w.Input = contracts.Input{"other": true} },
		"field":    func(w *WidgetContribution, _ *contracts.Definition) { w.Field = "other" },
		"renderer": func(w *WidgetContribution, _ *contracts.Definition) { w.RendererVersion = "unknown" },
		"size":     func(w *WidgetContribution, _ *contracts.Definition) { w.DefaultSize = "full" },
		"menu":     func(w *WidgetContribution, _ *contracts.Definition) { w.MenuKey = "private/index" },
	} {
		candidate, def := c, d
		mutate(&candidate, &def)
		if register(def, candidate) == nil {
			t.Errorf("invalid contribution accepted: %s", name)
		}
	}
	if err := register(d, c); err != nil {
		t.Fatal(err)
	}
	check := func(n int, menu string) {
		t.Helper()
		ws, err := m.visibleWidgets(t.Context(), nil, nil)
		if err != nil || len(ws) != n || (n == 1 && ws[0].MenuKey != menu) {
			t.Fatalf("visibility: %v %v", ws, err)
		}
	}
	check(1, "")
	src.Menus[c.MenuKey] = true
	check(1, c.MenuKey)
	src.Source = "other"
	check(0, "")
	src.Source = "sample"
	src.Providers["summary"] = ar.CapabilityRef{Name: ref.Name, Version: "2.0.0"}
	check(0, "")
	delete(src.Providers, "summary")
	check(0, "")
}

func TestHomeWidgetSummaryIsNarrowAndDistinguishesZeroFromFailure(t *testing.T) {
	count := WidgetContribution{HomeWidget: HomeWidget{Renderer: "count"}, Field: "count"}
	data, err := count.project(map[string]any{"count": 0, "other": "private"})
	if err != nil || data.Count == nil || *data.Count != 0 || data.Rows != nil {
		t.Fatal(data, err)
	}
	for _, bad := range []any{nil, "0", 1.5} {
		if _, err := count.project(map[string]any{"count": bad}); err == nil {
			t.Fatalf("accepted %v", bad)
		}
	}
	list := WidgetContribution{HomeWidget: HomeWidget{Renderer: "list"}, Field: "items", TitleField: "name"}
	for _, bad := range []any{nil, "no rows", []any{map[string]any{"value": 1}}} {
		if _, err := list.project(map[string]any{"items": bad}); err == nil {
			t.Fatalf("accepted %v", bad)
		}
	}
	data, err = list.project(map[string]any{"items": []any{}})
	if err != nil || data.Rows == nil || len(data.Rows) != 0 {
		t.Fatal(data, err)
	}
}
