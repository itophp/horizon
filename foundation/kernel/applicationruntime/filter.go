package applicationruntime

import (
	"encoding/json"

	"horizon/foundation/kernel/capability/contracts"
)

type FilterExpression struct {
	Kind     string             `json:"kind"`
	Field    string             `json:"field,omitempty"`
	Operator string             `json:"operator,omitempty"`
	Value    string             `json:"value,omitempty"`
	Children []FilterExpression `json:"children,omitempty"`
}

// CompileFilter maps declared operations to native capability parameters. Logical
// OR requires a provider's native filter object; it is never emulated by SQL.
func CompileFilter(filter FilterExpression, provider Provider) (contracts.Input, error) {
	count := 0
	var validate func(FilterExpression, int) error
	validate = func(f FilterExpression, depth int) error {
		count++
		if count > 20 {
			return contracts.Invalid("maxItems", "filter.conditions", "20")
		}
		if depth > 2 {
			return contracts.Invalid("maximum", "filter.depth", "2")
		}
		if f.Kind == "and" || f.Kind == "or" {
			if len(f.Children) == 0 {
				return contracts.Invalid("minItems", "filter.children", "1")
			}
			if f.Kind == "or" && provider.FilterTarget == "" {
				return contracts.Invalid("runtime_filter_or", "filter.kind", "")
			}
			for _, child := range f.Children {
				if err := validate(child, depth+1); err != nil {
					return err
				}
			}
			return nil
		}
		if f.Kind != "condition" {
			return contracts.Invalid("enum", "filter.kind", "condition, and, or")
		}
		found := false
		for _, binding := range provider.QueryBindings {
			if binding.Field == f.Field && binding.Operator == f.Operator {
				found = true
			}
		}
		if !found {
			return contracts.Invalid("runtime_filter_binding", "filter.operator", "")
		}
		if !json.Valid([]byte(f.Value)) {
			return contracts.Invalid("format", "filter.value", "JSON")
		}
		return nil
	}
	if err := validate(filter, 0); err != nil {
		return nil, err
	}
	if provider.FilterTarget != "" {
		raw, err := json.Marshal(filter)
		if err != nil {
			return nil, err
		}
		var value map[string]any
		if err = json.Unmarshal(raw, &value); err != nil {
			return nil, err
		}
		return contracts.Input{provider.FilterTarget: value}, nil
	}
	out := contracts.Input{}
	var flatten func(FilterExpression) error
	flatten = func(f FilterExpression) error {
		if f.Kind == "and" {
			for _, child := range f.Children {
				if err := flatten(child); err != nil {
					return err
				}
			}
			return nil
		}
		for _, binding := range provider.QueryBindings {
			if binding.Field == f.Field && binding.Operator == f.Operator {
				if _, ok := out[binding.Target]; ok {
					return contracts.Invalid("duplicate", "filter.target", "")
				}
				var value any
				if err := json.Unmarshal([]byte(f.Value), &value); err != nil {
					return err
				}
				out[binding.Target] = value
				return nil
			}
		}
		return contracts.Invalid("runtime_filter_binding", "filter.operator", "")
	}
	if err := flatten(filter); err != nil {
		return nil, err
	}
	return out, nil
}
