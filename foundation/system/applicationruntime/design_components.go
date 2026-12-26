package applicationruntime

import (
	"encoding/json"
	"slices"
	"strings"

	ar "horizon/foundation/kernel/applicationruntime"
	"horizon/foundation/kernel/capability/contracts"
)

func refKey(ref ar.CapabilityRef) string { return ref.Name + "@" + ref.Version }

func (c designer) readView(app *ar.ApplicationV3, page ar.PageV3, intent designIntent, d contracts.Definition, id, title string, labels map[string]string) (ar.Provider, ar.ComponentSpec, error) {
	var provider ar.Provider
	var comp ar.ComponentSpec
	if !designID.MatchString(intent.Provider) {
		return provider, comp, designIssue("provider")
	}
	if app != nil {
		for _, existing := range app.Providers {
			if existing.ID == intent.Provider && refKey(existing.Capability) != d.Key() {
				return provider, comp, designIssue("provider")
			}
		}
	}
	entity, ok := c.entities[d.Entity]
	items, total := d.Output.Properties["items"], d.Output.Properties["total"]
	if !ok || items == nil || items.Type != "array" || items.Items == nil || items.Items.Type != "object" ||
		!slices.Contains(d.Output.Required, "items") || total == nil || total.Type != "integer" || !slices.Contains(items.Items.Required, entity.Key) ||
		items.Items.Properties[entity.Key] == nil {
		return provider, comp, designIssue("pagination")
	}
	key, exists := entity.Attribute(entity.Key)
	rowKey := items.Items.Properties[entity.Key]
	if !exists || key.Nullable || key.Sensitive || rowKey.UIOnly || rowKey.Confidential ||
		(rowKey.Type != "integer" && rowKey.Type != "string") {
		return provider, comp, designIssue("pagination")
	}
	columns := []map[string]any{}
	for _, field := range intent.Fields {
		property := items.Items.Properties[field]
		attr, _ := entity.Attribute(field)
		if property == nil || attr.Sensitive || property.UIOnly || property.Confidential || !slices.Contains([]string{"string", "integer", "number", "boolean"}, property.Type) {
			return provider, comp, designIssue("field")
		}
		columns = append(columns, map[string]any{"name": field, "labelKey": labels[field]})
	}
	var mappings []ar.Mapping
	mapped := map[string]bool{}
	for _, key := range []string{"page", "pageSize"} {
		prop := d.Input.Properties[key]
		// The initial page omits page from the URL. Only pageSize is
		// supplied unconditionally by the Runtime resolver.
		if prop == nil || prop.Type != "integer" || prop.UIOnly ||
			key == "page" && (slices.Contains(d.Input.Required, key) || prop.ValidateValue(1) != nil) ||
			key == "pageSize" && prop.ValidateValue(20) != nil {
			return provider, comp, designIssue("pagination")
		}
		mapped[key] = true
		mappings = append(mappings, ar.Bind(key, "query."+id+"_"+key))
	}
	for _, input := range intent.Inputs {
		prop := d.Input.Properties[input.Target]
		attr, _ := entity.Attribute(input.Target)
		if mapped[input.Target] || prop == nil || prop.Confidential || prop.UIOnly || attr.Sensitive {
			return provider, comp, designIssue("mapping")
		}
		mapped[input.Target] = true
		switch input.From {
		case "constant":
			if input.Source != "" || input.Field != "" || input.Value == "" || len(prop.Enum) == 0 || prop.ValidateValue(input.Value) != nil ||
				attr.Kind == contracts.AttributeReference {
				return provider, comp, designIssue("constant")
			}
			value, err := json.Marshal(input.Value)
			if err != nil {
				return provider, comp, err
			}
			mappings = append(mappings, ar.Const(input.Target, string(value)))
		case "provider":
			if app == nil || input.Value != "" {
				return provider, comp, designIssue("mapping")
			}
			mapping, err := c.reference(*app, page, entity, input, prop)
			if err != nil {
				return provider, comp, err
			}
			mappings = append(mappings, mapping)
		default:
			return provider, comp, designIssue("mapping")
		}
	}
	for _, required := range d.Input.Required {
		if !mapped[required] {
			return provider, comp, designIssue("required")
		}
	}
	provider = ar.Provider{ID: id, Adapter: "capability", Capability: ar.CapabilityRef{Name: d.Name, Version: d.Version}, Permission: d.Authority(), Input: mappings, KeyField: entity.Key, Pagination: "server", PageSize: 20}
	if app == nil {
		provider.ID = intent.Provider
	}
	comp = ar.ComponentSpec{ID: id, Kind: "table-panel", Version: "1.0", Data: "$" + id, Props: map[string]any{
		"panelHeading": map[string]any{"titleKey": title}, "columns": columns, "keyField": entity.Key, "rowsPath": "items", "totalPath": "total", "search": false,
		"serverPage": true, "serverSearch": true, "pageParam": id + "_page", "pageSizeParam": id + "_pageSize", "defaultPageSize": 20,
	}}
	return provider, comp, nil
}

// The Web resolver evaluates provider inputs in parallel. A detail's output
// key can be bound only when it is the same key the page already passes from
// its route. A similarly named field, optional result or list is not proof.
func (c designer) reference(app ar.ApplicationV3, page ar.PageV3, entity contracts.Entity, source designSource, target *contracts.Schema) (ar.Mapping, error) {
	var none ar.Mapping
	attribute, ok := entity.Attribute(source.Target)
	if !ok || attribute.Kind != contracts.AttributeReference {
		return none, designIssue("relation")
	}
	for _, provider := range app.Providers {
		if provider.ID != source.Source {
			continue
		}
		def, ok := c.bindings[refKey(provider.Capability)]
		other := c.entities[def.Entity]
		key, exists := other.Attribute(source.Field)
		if !ok || !def.ReadOnly || !exists || key.Nullable || key.Sensitive || source.Field != other.Key || provider.KeyField != other.Key || provider.ResultPath != "" ||
			!slices.Contains(def.Output.Required, source.Field) || !slices.Contains(def.Input.Required, source.Field) {
			return none, designIssue("relation")
		}
		out, in := def.Output.Properties[source.Field], def.Input.Properties[source.Field]
		if out == nil || in == nil || out.Type != target.Type || in.Type != target.Type || out.UIOnly || in.UIOnly || len(target.Enum) > 0 ||
			!slices.ContainsFunc(entity.Relations, func(r contracts.Relation) bool {
				return r.Kind == "one" && r.Target == other.Name && r.Via == attribute.DatabaseColumn()
			}) {
			return none, designIssue("relation")
		}
		path, ok := detailRoute(page.Root.Layout, provider, source.Field)
		if !ok || path == "" || !slices.Contains(strings.Split(page.Route, "/"), ":"+strings.TrimPrefix(path, "route.")) {
			return none, designIssue("relation")
		}
		return ar.Bind(source.Target, path), nil
	}
	return none, designIssue("relation")
}

// A prior proposal may have wrapped the original detail layout. Only follow
// unconditional layout scopes, never component content or conditional reads.
// Multiple occurrences of a provider must agree on the same route parameter.
func detailRoute(layout *ar.LayoutSpec, provider ar.Provider, field string) (string, bool) {
	if layout == nil || layout.Visible != nil {
		return "", true
	}
	var path string
	for _, data := range layout.Data {
		if data.Provider != provider.ID || data.Transform.Kind != "" || data.EnabledWhen != nil {
			continue
		}
		mappings := data.Input
		if len(mappings) == 0 {
			mappings = provider.Input
		}
		for _, mapping := range mappings {
			if mapping.Target != field {
				continue
			}
			value := mapping.Value
			if value.Kind != "path" || !strings.HasPrefix(value.Path, "route.") || path != "" && path != value.Path {
				return "", false
			}
			path = value.Path
		}
	}
	for _, child := range layout.Children {
		nested, ok := detailRoute(child.Layout, provider, field)
		if !ok || path != "" && nested != "" && path != nested {
			return "", false
		}
		if nested != "" {
			path = nested
		}
	}
	return path, true
}

// A form is an explicit, manually submitted binding. No capability is called
// during design. References, secrets and state transitions require their own
// dedicated renderer and cannot be turned into free-text fields.
func (c designer) form(intent designIntent, d contracts.Definition, id, title string, labels map[string]string) (ar.ComponentSpec, error) {
	var none ar.ComponentSpec
	if intent.Provider != "" || len(intent.Inputs) > 0 || d.Input.AdditionalProperties || d.Input.HasConfidentialFields() {
		return none, designIssue("form")
	}
	for _, required := range d.Input.Required {
		if !slices.Contains(intent.Fields, required) {
			return none, designIssue("required")
		}
	}
	cmd := ar.Command{ActionType: "capability", Capability: ar.CapabilityRef{Name: d.Name, Version: d.Version}, Permission: d.Authority()}
	for _, name := range intent.Fields {
		property := d.Input.Properties[name]
		attr, ok := c.entities[d.Entity].Attribute(name)
		if !ok || attr.Kind != contracts.AttributeBusiness || attr.Sensitive || property == nil || property.UIOnly ||
			len(property.Enum) > 0 || !slices.Contains([]string{"string", "number", "integer", "boolean"}, property.Type) {
			return none, designIssue("field")
		}
		kind := property.Type
		if kind == "string" {
			kind = "text"
		}
		if property.Format == "date" {
			kind = "date"
		} else if property.Format != "" {
			return none, designIssue("field")
		}
		field := ar.FieldV2{Name: name, LabelKey: labels[name], Type: property.Type, Component: kind, ComponentVersion: "2.0", Required: slices.Contains(d.Input.Required, name), Minimum: property.Minimum, Maximum: property.Maximum}
		if property.MinLength != nil {
			field.MinLength = *property.MinLength
		}
		if property.MaxLength != nil {
			field.MaxLength = *property.MaxLength
		}
		cmd.Fields = append(cmd.Fields, field)
		cmd.Input = append(cmd.Input, ar.Bind(name, "form."+name))
	}
	form := ar.FormV2{ID: id, LabelKey: title, Create: cmd}
	return ar.ComponentSpec{ID: id, Kind: "record-form-panel", Version: "1.0", Props: map[string]any{"form": form, "mode": "create", "titleKey": title}}, nil
}
