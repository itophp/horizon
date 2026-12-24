package applicationruntime

import (
	"encoding/json"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"

	"horizon/foundation/kernel/capability/contracts"
)

// TableColumnPolicy overrides the default hideable and formula fields and
// declares optional trusted AI bindings.
type TableColumnPolicy struct {
	Hideable []string          `json:"hideable"`
	Formula  map[string]string `json:"formula"`
	AI       *TableColumnAI    `json:"ai,omitempty"`
}

type TableColumnAI struct {
	AgentSlot        string            `json:"agentSlot,omitempty"`
	AgentRef         string            `json:"agentRef,omitempty"`
	FieldDefinitions map[string]string `json:"fieldDefinitions,omitempty"`
	Related          []AIDataInput     `json:"related,omitempty"`
	List             bool              `json:"list,omitempty"`
	Fields           []string          `json:"fields"`
	RowProvider      string            `json:"rowProvider"`
	RowInput         string            `json:"rowInput,omitempty"`
	Parent           string            `json:"parent,omitempty"`
	ParentRoute      string            `json:"parentRoute,omitempty"`
	ParentField      string            `json:"parentField,omitempty"`
}

var columnIdentifier = regexp.MustCompile(`^[a-zA-Z][a-zA-Z0-9_]{0,79}$`)

func TableSupportsColumnManagement(kind string) bool {
	switch kind {
	case "table-panel", "tree-table-panel", "card-grid-panel", "data-table", "content-table", "table":
		return true
	}
	return false
}

func TableColumnPolicyFor(component *ComponentSpec) (*TableColumnPolicy, error) {
	raw, ok := component.Props["columnManagement"]
	if !ok {
		return nil, nil
	}
	var policy TableColumnPolicy
	encoded, err := json.Marshal(raw)
	if err != nil || component.Kind != "table-panel" ||
		json.Unmarshal(encoded, &policy) != nil {
		return nil, fmt.Errorf("invalid columnManagement")
	}
	if policy.Hideable == nil {
		policy.Hideable = []string{}
	}
	if policy.Formula == nil {
		policy.Formula = map[string]string{}
	}
	return &policy, nil
}

// DefaultTableColumnPolicy derives options from the declared columns. Only
// rendered scalar fields in the trusted row schema can be used in formulas.
func DefaultTableColumnPolicy(component *ComponentSpec, provider *Provider, definition contracts.Definition) TableColumnPolicy {
	policy := TableColumnPolicy{Hideable: []string{}, Formula: map[string]string{}}
	var columns []struct {
		Name     string `json:"name"`
		LabelKey string `json:"labelKey"`
		Value    string `json:"value"`
		Fields   []struct {
			Path string `json:"path"`
		} `json:"fields"`
	}
	raw := component.Props["columns"]
	if component.Kind == "table" {
		raw = component.Props["options"]
	}
	encoded, err := json.Marshal(raw)
	if err != nil || json.Unmarshal(encoded, &columns) != nil {
		return policy
	}
	row := defaultTableRowSchema(component, provider, definition)
	addField := func(field string) {
		if row == nil || !columnIdentifier.MatchString(field) || columnFieldRestricted(definition, field) {
			return
		}
		property := row.Properties[field]
		if property != nil && columnScalar(property.Type, property.Type) {
			policy.Formula[field] = property.Type
		}
	}
	seen := map[string]bool{}
	for _, col := range columns {
		id := col.Name
		switch component.Kind {
		case "content-table":
			id = col.LabelKey
			for _, field := range col.Fields {
				addField(field.Path)
			}
		case "table":
			id = col.Value
			addField(id)
		default:
			addField(id)
		}
		if id != "" && !seen[id] {
			policy.Hideable = append(policy.Hideable, id)
			seen[id] = true
		}
	}
	return policy
}

// DefaultTableColumnAI uses the authorized row key or displayed scalar fields from
// the table's own read provider. The executor replays that provider for the row.
func DefaultTableColumnAI(component *ComponentSpec, provider *Provider, definition contracts.Definition, fields map[string]string) *TableColumnAI {
	if provider == nil || provider.ID == "" || (provider.Adapter != "" && provider.Adapter != "capability") ||
		!definition.ReadOnly || definition.Input == nil {
		return nil
	}
	row := defaultTableRowSchema(component, provider, definition)
	if row == nil || !columnID(row.Properties[provider.KeyField]) {
		return nil
	}
	// A row with no displayed scalar fields still has an authorized key.
	// Never substitute arbitrary fields from the provider's raw output.
	names := slices.Sorted(maps.Keys(fields))
	if len(names) == 0 {
		names = []string{provider.KeyField}
	}
	if validateTableAIFields(names, row, row, definition, definition) != nil {
		return nil
	}
	return &TableColumnAI{List: true, RowProvider: provider.ID, Fields: names}
}

// TableColumnRowsPath is the path into the raw capability output, before the
// provider's result path is applied by the renderer.
func TableColumnRowsPath(component *ComponentSpec, provider *Provider, output *contracts.Schema) string {
	path, _ := component.Props["rowsPath"].(string)
	if component.Kind == "data-table" {
		if result, err := schemaPath(output, provider.ResultPath); err == nil && result != nil && result.Type == "object" {
			path = "items"
		}
	}
	return strings.Trim(provider.ResultPath+"."+path, ".")
}

func defaultTableRowSchema(component *ComponentSpec, provider *Provider, definition contracts.Definition) *contracts.Schema {
	if provider == nil || definition.Output == nil {
		return nil
	}
	if component.Kind == "data-table" &&
		(component.Props["items"] != nil || slices.ContainsFunc(component.Bindings, func(m Mapping) bool { return m.Target == "items" })) {
		return nil
	}
	result, err := providerSchema(definition.Output, *provider)
	if err != nil {
		return nil
	}
	result, err = schemaPath(result, TableColumnRowsPath(component, provider, result))
	if err != nil || result == nil || result.Type != "array" {
		return nil
	}
	return result.Items
}

// TableColumnPanel resolves the row binding of a table inside a compound component.
func TableColumnPanel(component *ComponentSpec, props map[string]any) *ComponentSpec {
	props = maps.Clone(props)
	table := &ComponentSpec{ID: component.ID, Kind: "table-panel", Props: props}
	path, _ := props["rowsPath"].(string)
	if name, rest, _ := strings.Cut(path, "."); name != "" {
		table.Data = "$" + name
		if name == "primary" {
			table.Data = component.Data
		}
		props["rowsPath"] = rest
	}
	return table
}

func validateTableColumnPolicy(root Node, component *ComponentSpec, providers map[string]*Provider, definitions map[string]contracts.Definition) error {
	_, bindings := FindAIComponent(root, component.ID)
	if component.Kind == "page-tabs" {
		panels, err := decodeAI[[]map[string]any](component.Props["panels"])
		if err != nil {
			return err
		}
		for _, panel := range panels {
			props, ok := panel["props"].(map[string]any)
			if !ok {
				props = panel
			}
			if props["columnManagement"] == nil {
				continue
			}
			kind, _ := panel["type"].(string)
			if kind != "table" && kind != "tree-table" && kind != "cards" {
				return fmt.Errorf("column management requires a table panel")
			}
			table := TableColumnPanel(component, props)
			policy, err := TableColumnPolicyFor(table)
			if err != nil {
				return err
			}
			if policy.AI != nil && !policy.AI.List {
				return fmt.Errorf("nested AI columns require a list binding")
			}
			if err := ValidateBoundTableColumnPolicy(table, bindings, providers, definitions); err != nil {
				return err
			}
		}
		return nil
	}
	return ValidateBoundTableColumnPolicy(component, bindings, providers, definitions)
}

func ValidateBoundTableColumnPolicy(component *ComponentSpec, bindings map[string]DataSpec, providers map[string]*Provider, definitions map[string]contracts.Definition) error {
	policy, err := TableColumnPolicyFor(component)
	if err != nil || policy == nil {
		return err
	}
	list := providers[bindings[component.Data].Provider]
	if list == nil || list.KeyField == "" {
		return fmt.Errorf("columnManagement requires a bound list Provider")
	}

	listDefinition := definitions[list.Capability.Name+"@"+list.Capability.Version]
	if listDefinition.Output == nil {
		return fmt.Errorf("columnManagement requires a capability-backed list Provider")
	}
	listRow := defaultTableRowSchema(component, list, listDefinition)
	if listRow == nil {
		return fmt.Errorf("columnManagement requires a list of rows")
	}

	var columns []struct{ Name string }
	columnJSON, err := json.Marshal(component.Props["columns"])
	if err != nil || json.Unmarshal(columnJSON, &columns) != nil {
		return fmt.Errorf("invalid table columns")
	}
	seen := map[string]bool{}
	for _, name := range policy.Hideable {
		if seen[name] || !slices.ContainsFunc(columns, func(c struct{ Name string }) bool { return c.Name == name }) {
			return fmt.Errorf("unknown or duplicate hideable column %q", name)
		}
		seen[name] = true
	}
	for field, kind := range policy.Formula {
		property := listRow.Properties[field]
		if !columnIdentifier.MatchString(field) || property == nil || !columnScalar(property.Type, kind) ||
			columnFieldRestricted(listDefinition, field) {
			return fmt.Errorf("invalid formula field %q", field)
		}
	}
	if policy.AI == nil {
		return nil
	}

	ai := policy.AI
	if ai.List {
		binding := bindings[component.Data]
		requiresQueryInput := len(list.Input) != 0 || len(binding.Input) != 0 || list.Pagination == "server"
		if ai.RowProvider != list.ID || ai.RowInput != "" || ai.Parent != "" || ai.ParentRoute != "" || ai.ParentField != "" ||
			(requiresQueryInput && len(list.Filters) == 0) || binding.Transform.Kind != "" || !listDefinition.ReadOnly ||
			listDefinition.Input == nil || len(listDefinition.Input.Required) != 0 || !columnID(listRow.Properties[list.KeyField]) {
			return fmt.Errorf("AI column requires a read-only list binding with a numeric row identifier and supported query inputs")
		}
		return validateTableAIFields(ai.Fields, listRow, listRow, listDefinition, listDefinition)
	}
	rowProvider := providers[ai.RowProvider]
	parent := providers[bindings[ai.Parent].Provider]
	if rowProvider == nil || parent == nil || !columnIdentifier.MatchString(ai.ParentRoute) ||
		!columnIdentifier.MatchString(ai.ParentField) || !columnIdentifier.MatchString(ai.RowInput) {
		return fmt.Errorf("invalid AI column Provider binding")
	}
	rowDefinition := definitions[rowProvider.Capability.Name+"@"+rowProvider.Capability.Version]
	parentDefinition := definitions[parent.Capability.Name+"@"+parent.Capability.Version]
	if rowDefinition.Input == nil || parentDefinition.Input == nil || rowDefinition.Output == nil || parentDefinition.Output == nil ||
		!columnID(rowDefinition.Input.Properties[ai.RowInput]) ||
		!columnID(rowDefinition.Output.Properties[rowProvider.KeyField]) ||
		!columnID(parentDefinition.Output.Properties[parent.KeyField]) ||
		!columnID(rowDefinition.Output.Properties[ai.ParentField]) ||
		!columnID(listRow.Properties[ai.ParentField]) {
		return fmt.Errorf("AI column requires a numeric row and parent identifier")
	}
	parentMappings := bindings[ai.Parent].Input
	if len(parentMappings) == 0 {
		parentMappings = parent.Input
	}
	listMappings := bindings[component.Data].Input
	if len(listMappings) == 0 {
		listMappings = list.Input
	}
	if len(rowProvider.Select) > 0 && (!slices.Contains(rowProvider.Select, ai.ParentField) || !slices.Contains(rowProvider.Select, rowProvider.KeyField)) {
		return fmt.Errorf("AI column row Provider must select the row key and parent field")
	}
	if len(parent.Select) > 0 && !slices.Contains(parent.Select, parent.KeyField) {
		return fmt.Errorf("AI column parent Provider must select the parent key")
	}
	if !columnRouteMapped(parentMappings, ai.ParentRoute) ||
		!slices.ContainsFunc(listMappings, func(m Mapping) bool {
			return m.Target == ai.ParentField && m.Value.Kind == "path" && NormalizePath(m.Value.Path) == "route."+ai.ParentRoute
		}) {
		return fmt.Errorf("AI column requires table and parent Providers bound to the same route identifier")
	}
	for _, field := range ai.Fields {
		if len(rowProvider.Select) > 0 && !slices.Contains(rowProvider.Select, field) {
			return fmt.Errorf("invalid AI column input field %q", field)
		}
	}
	return validateTableAIFields(ai.Fields, rowDefinition.Output, listRow, rowDefinition, listDefinition)
}

func validateTableAIFields(fields []string, rowSchema, listRow *contracts.Schema, rowDefinition, listDefinition contracts.Definition) error {
	checked := map[string]bool{}
	for _, field := range fields {
		rowField, listField := rowSchema.Properties[field], listRow.Properties[field]
		if !columnIdentifier.MatchString(field) || checked[field] || rowField == nil || listField == nil ||
			!columnScalar(rowField.Type, listField.Type) ||
			columnFieldRestricted(rowDefinition, field) || columnFieldRestricted(listDefinition, field) {
			return fmt.Errorf("invalid AI column input field %q", field)
		}
		checked[field] = true
	}
	if len(checked) == 0 {
		return fmt.Errorf("invalid AI column input field count")
	}
	return nil
}

func columnID(s *contracts.Schema) bool {
	return s != nil && s.Type == "integer"
}

func columnRouteMapped(mappings []Mapping, route string) bool {
	return slices.ContainsFunc(mappings, func(m Mapping) bool {
		return m.Value.Kind == "path" && NormalizePath(m.Value.Path) == "route."+route
	})
}

func columnScalar(actual, expected string) bool {
	return (actual == "integer" || actual == "number") && (expected == "integer" || expected == "number") ||
		actual == expected && (actual == "string" || actual == "boolean")
}

func columnFieldRestricted(d contracts.Definition, field string) bool {
	return slices.ContainsFunc(d.OutputAccess, func(rule contracts.FieldAccess) bool {
		parts := strings.Split(strings.ReplaceAll(rule.Path, "[]", ""), ".")
		return parts[len(parts)-1] == field
	})
}
