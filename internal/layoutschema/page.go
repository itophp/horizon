// Package layoutschema describes the versioned layout portion of a V3 page.
// The CLI and generated Zod validators combine it with the structural page schema.
package layoutschema

import (
	"encoding/json"
	"fmt"
	"regexp"

	js "github.com/google/jsonschema-go/jsonschema"
	ar "horizon/foundation/kernel/applicationruntime"
)

type Target int

const (
	CLI Target = iota
	Zod
)

// Page embeds the layout props for the CLI. The Web target gets those
// definitions from its generated UI contract catalog.
func Page(target Target) (*js.Schema, error) {
	ref := func(name string) *js.Schema { return &js.Schema{Ref: "#/$defs/" + name} }
	object := func(properties map[string]*js.Schema, required ...string) *js.Schema {
		return &js.Schema{Type: "object", Properties: properties, Required: required}
	}
	literal := func(value string) *js.Schema { return &js.Schema{Type: "string", Enum: []any{value}} }
	layoutNode := func(name string) *js.Schema {
		return object(map[string]*js.Schema{"type": literal("layout"), "layout": ref(name)}, "type", "layout")
	}
	componentNode := func(name string) *js.Schema {
		component := object(map[string]*js.Schema{"content": ref(name)})
		if name == "CurrentPageLayout" {
			component.Properties["props"] = object(map[string]*js.Schema{ar.ComponentClassNameProp: ref("CurrentComponentClass")})
			component.Properties["bindings"] = &js.Schema{Type: "array", Items: object(map[string]*js.Schema{"target": ref("CurrentBindingTarget")})}
		}
		return object(map[string]*js.Schema{"type": literal("component"), "component": component}, "type", "component")
	}
	array := func(items *js.Schema) *js.Schema { return &js.Schema{Type: "array", Items: items} }
	forbidden := func() *js.Schema { return &js.Schema{Not: &js.Schema{}} }
	defs := map[string]*js.Schema{
		"CurrentComponentClass": excludeStrings(target, ar.ComponentOuterMarginPattern),
		"CurrentBindingTarget":  excludeStrings(target, "^"+regexp.QuoteMeta(ar.ComponentClassNameProp)+"$"),
		"LegacyLayoutFields": object(map[string]*js.Schema{
			"direction": forbidden(), "wrap": forbidden(), "justifyContent": forbidden(),
			"responsive": {Type: "object", AdditionalProperties: ref("LegacyLayoutFields")},
		}),
		"LegacyPageLayout": object(map[string]*js.Schema{
			"props": ref("LegacyLayoutFields"),
			"children": array(&js.Schema{AnyOf: []*js.Schema{
				layoutNode("LegacyPageLayout"), componentNode("LegacyPageLayout"),
			}}),
		}),
	}
	// A single component may occupy a container. Two or more children must
	// be layouts and must get their spacing from the container's base gap.
	single := array(&js.Schema{AnyOf: []*js.Schema{layoutNode("CurrentPageLayout"), componentNode("CurrentPageLayout")}})
	single.MaxItems = new(1)
	current := object(nil)
	current.AllOf = []*js.Schema{
		{AnyOf: []*js.Schema{
			object(map[string]*js.Schema{"children": single}),
			object(map[string]*js.Schema{
				"children": array(layoutNode("CurrentPageLayout")),
				"props":    object(map[string]*js.Schema{"gap": {Type: "string"}}, "gap"),
			}, "props"),
		}},
	}
	byKind := &js.Schema{}
	for _, contract := range ar.UIContracts() {
		if contract.Category != "layout" || contract.Version != ar.CurrentLayoutVersion {
			continue
		}
		name := "CurrentLayoutProps_" + contract.Name
		if target == CLI {
			var props js.Schema
			if err := json.Unmarshal([]byte(contract.PropsSchema), &props); err != nil {
				return nil, fmt.Errorf("layout %s: %w", contract.Name, err)
			}
			defs[name] = &props
		}
		byKind.AnyOf = append(byKind.AnyOf, object(map[string]*js.Schema{
			"kind": literal(contract.Name), "props": ref(name),
		}, "kind", "props"))
	}
	if len(byKind.AnyOf) == 0 {
		return nil, fmt.Errorf("missing layout contracts for %s", ar.CurrentLayoutVersion)
	}
	current.AllOf = append(current.AllOf, byKind)
	defs["CurrentPageLayout"] = current
	return &js.Schema{
		Defs: defs,
		AnyOf: []*js.Schema{
			object(map[string]*js.Schema{"layoutVersion": literal(""), "root": layoutNode("LegacyPageLayout")}, "root"),
			object(map[string]*js.Schema{"layoutVersion": literal(ar.CurrentLayoutVersion), "root": layoutNode("CurrentPageLayout")}, "layoutVersion", "root"),
		},
	}, nil
}

func excludeStrings(target Target, pattern string) *js.Schema {
	if target == CLI {
		return &js.Schema{Not: &js.Schema{Type: "string", Pattern: pattern}}
	}
	// Zod supports string patterns, but cannot import a nonempty JSON Schema
	// "not". The equivalent negative lookahead is supported by JavaScript.
	return &js.Schema{
		Types:   []string{"string", "number", "boolean", "object", "array", "null"},
		Pattern: `^(?![\s\S]*(?:` + pattern + `))[\s\S]*$`,
	}
}
