package applicationruntime

import (
	"testing"

	ar "horizon/foundation/kernel/applicationruntime"
	"horizon/foundation/kernel/capability/contracts"
)

func TestDesignDetailRouteRequiresOneUnconditionalKey(t *testing.T) {
	provider := ar.Provider{ID: "detail", Input: []ar.Mapping{ar.Bind("id", "route.id")}}
	guard := ar.Literal("true")
	node := func(data ar.DataSpec) ar.Node {
		return ar.Node{Type: "layout", Layout: &ar.LayoutSpec{Data: []ar.DataSpec{data}}}
	}
	detail := node(ar.DataSpec{Provider: provider.ID})
	other := node(ar.DataSpec{Provider: provider.ID, Input: []ar.Mapping{ar.Bind("id", "route.other")}})
	guarded := node(ar.DataSpec{Provider: provider.ID})
	guarded.Layout.Visible = &guard
	for _, tc := range []struct {
		name        string
		nodes       []ar.Node
		want        string
		unambiguous bool
	}{
		{"nested", []ar.Node{detail}, "route.id", true},
		{"overridden mapping", []ar.Node{other}, "route.other", true},
		{"same key", []ar.Node{detail, detail}, "route.id", true},
		{"ambiguous", []ar.Node{detail, other}, "", false},
		{"non route", []ar.Node{node(ar.DataSpec{Provider: provider.ID, Input: []ar.Mapping{ar.Bind("id", "query.id")}})}, "", false},
		{"conditional layout", []ar.Node{guarded}, "", true},
		{"conditional data", []ar.Node{node(ar.DataSpec{Provider: provider.ID, EnabledWhen: &guard})}, "", true},
		{"transformed", []ar.Node{node(ar.DataSpec{Provider: provider.ID, Transform: ar.Path("data.related")})}, "", true},
		{"component content", []ar.Node{{Type: "component", Component: &ar.ComponentSpec{Content: detail.Layout}}}, "", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, ok := detailRoute(&ar.LayoutSpec{Children: tc.nodes}, provider, "id")
			if got != tc.want || ok != tc.unambiguous {
				t.Fatalf("route = %q, unambiguous = %v", got, ok)
			}
		})
	}
}

func TestDesignReadViewRequiresStableKeyAndFirstPage(t *testing.T) {
	intent := designIntent{Provider: "records", Fields: []string{"name"}}
	for _, tc := range []string{"valid", "nullable key", "sensitive key", "optional key", "missing key", "required page", "start at two", "small page size", "no total"} {
		t.Run(tc, func(t *testing.T) {
			entity := contracts.Entity{Name: "record", Key: "id", Attributes: []contracts.Attribute{{Name: "id", Nullable: tc == "nullable key", Sensitive: tc == "sensitive key"}}}
			row := contracts.Object(map[string]*contracts.Schema{"id": contracts.Int(1, 100), "name": contracts.Str(1, 20)}, "id", "name")
			d := contracts.Definition{Entity: entity.Name, ReadOnly: true, Input: contracts.Object(map[string]*contracts.Schema{"page": contracts.Int(1, 100), "pageSize": contracts.Int(1, 100)}),
				Output: contracts.Object(map[string]*contracts.Schema{"items": {Type: "array", Items: row}, "total": contracts.Int(0, 100)}, "items")}
			switch tc {
			case "optional key":
				row.Required = []string{"name"}
			case "missing key":
				delete(row.Properties, "id")
			case "required page":
				d.Input.Required = []string{"page"}
			case "start at two":
				d.Input.Properties["page"] = contracts.Int(2, 100)
			case "small page size":
				d.Input.Properties["pageSize"] = contracts.Int(1, 10)
			case "no total":
				delete(d.Output.Properties, "total")
			}
			compiler := designer{entities: map[string]contracts.Entity{entity.Name: entity}}
			_, _, err := compiler.readView(nil, ar.PageV3{}, intent, d, "records", "title", map[string]string{"name": "recordName"})
			if (err == nil) != (tc == "valid") {
				t.Fatalf("unexpected pagination verdict: %v", err)
			}
		})
	}
}
