package contracts

import (
	"encoding/json"
	"slices"
	"sort"
)

const MaxListFilters = 20

type ListFilter struct {
	Key       string `json:"key"`
	Condition string `json:"condition"`
	Value     any    `json:"value"`
}

type ListFilterRule struct {
	Value      *Schema
	Conditions []string
}

// ListFilters publishes the allowed key, condition and value combinations as
// part of the capability input schema, including for direct Gateway callers.
func ListFilters(rules map[string]ListFilterRule) *Schema {
	keys := make([]string, 0, len(rules))
	for key := range rules {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	alternatives := make([]*Schema, 0, len(keys))
	for _, key := range keys {
		rule := rules[key]
		alternatives = append(alternatives, Object(map[string]*Schema{
			"key": Enum(key), "condition": Enum(rule.Conditions...), "value": rule.Value,
		}, "key", "condition", "value"))
	}
	return Array(&Schema{AnyOf: alternatives}, 0, MaxListFilters)
}

// ListFilterValue returns the value contract for one declared field/condition.
func (s *Schema) ListFilterValue(key, condition string) *Schema {
	if s == nil || s.Type != "array" || s.Items == nil {
		return nil
	}
	for _, alternative := range s.Items.AnyOf {
		field, operation := alternative.Properties["key"], alternative.Properties["condition"]
		if field != nil && operation != nil && slices.Contains(field.Enum, key) && slices.Contains(operation.Enum, condition) {
			return alternative.Properties["value"]
		}
	}
	return nil
}

// ListFiltersJSON supplies a JSON array to parameterized database queries.
func ListFiltersJSON(in Input) (json.RawMessage, error) {
	value, exists := in["filters"]
	if !exists {
		return json.RawMessage("[]"), nil
	}
	raw, err := json.Marshal(value)
	if err != nil {
		return nil, Invalid("format", "input.filters", "JSON")
	}
	return raw, nil
}
