package applicationruntime

import (
	"fmt"
	"slices"
	"strings"

	"horizon/foundation/kernel/capability/contracts"
)

func validateListFilterFields(provider Provider, input *contracts.Schema) error {
	if len(provider.Filters) == 0 {
		return nil
	}
	if len(provider.Filters) > contracts.MaxListFilters || input == nil {
		return fmt.Errorf("invalid filters")
	}
	keys, legacyQueries := map[string]bool{}, map[string]bool{}
	for _, field := range provider.Filters {
		if field.Key == "" || field.LabelKey == "" || keys[field.Key] ||
			field.LegacyQuery != "" && legacyQueries[field.LegacyQuery] ||
			!slices.Contains(field.Conditions, field.DefaultCondition) {
			return fmt.Errorf("invalid filter field %q", field.Key)
		}
		switch field.LegacyQuery {
		case "page", "pageSize", "beforeId", "cursorHistory", "sort":
			return fmt.Errorf("invalid legacy filter parameter %q", field.LegacyQuery)
		}
		if field.LegacyQuery == "" && field.LegacyCondition != "" ||
			field.LegacyQuery != "" && !slices.Contains(field.Conditions, legacyListFilterCondition(field)) {
			return fmt.Errorf("invalid legacy filter condition for %q", field.Key)
		}
		keys[field.Key] = true
		legacyQueries[field.LegacyQuery] = true
		conditions := map[string]bool{}
		for _, condition := range field.Conditions {
			value := input.Properties["filters"].ListFilterValue(field.Key, condition)
			if conditions[condition] || !validFilterValueType(field.ValueType, value) {
				return fmt.Errorf("invalid filter condition %q for %q", condition, field.Key)
			}
			conditions[condition] = true
			options := map[string]bool{}
			if (field.ValueType == "enum") != (len(field.Options) > 0) {
				return fmt.Errorf("invalid filter options for %q", field.Key)
			}
			for _, option := range field.Options {
				if option.LabelKey == "" || option.Value == "" || options[option.Value] || value.ValidateValue(option.Value) != nil {
					return fmt.Errorf("invalid filter option for %q", field.Key)
				}
				options[option.Value] = true
			}
			if condition == field.DefaultCondition && field.DefaultValue != nil &&
				(value.ValidateValue(field.DefaultValue) != nil ||
					field.ValueType == "enum" && !options[fmt.Sprint(field.DefaultValue)] ||
					field.ValueType == "string" && strings.TrimSpace(fmt.Sprint(field.DefaultValue)) == "") {
				return fmt.Errorf("invalid default filter value for %q", field.Key)
			}
		}
	}
	return validateListFilterMappings(provider.Filters, provider.Input, input)
}

func legacyListFilterCondition(field ListFilterField) string {
	if field.LegacyCondition != "" {
		return field.LegacyCondition
	}
	if field.ValueType == "string" && slices.Contains(field.Conditions, "contains") {
		return "contains"
	}
	return "eq"
}

func validateListFilterMappings(fields []ListFilterField, mappings []Mapping, input *contracts.Schema) error {
	if len(fields) == 0 {
		return nil
	}
	for _, mapping := range mappings {
		if mapping.Target == "filters" {
			return fmt.Errorf("filters are supplied by the list configuration")
		}
		if mapping.Value.Kind != "path" {
			continue
		}
		for _, field := range fields {
			if field.LegacyQuery == "" || mapping.Value.Path != "query."+field.LegacyQuery {
				continue
			}
			if input != nil && slices.Contains(input.Required, mapping.Target) {
				return fmt.Errorf("legacy filter parameter %q replaces required input %q", field.LegacyQuery, mapping.Target)
			}
			switch mapping.Target {
			case "page", "pageSize", "beforeId", "limit", "sort":
				return fmt.Errorf("legacy filter parameter %q replaces pagination or sort input %q", field.LegacyQuery, mapping.Target)
			}
		}
	}
	return nil
}

func validFilterValueType(kind string, value *contracts.Schema) bool {
	if value == nil {
		return false
	}
	switch kind {
	case "string":
		return value.Type == "string" && len(value.Enum) == 0 && value.Format == ""
	case "date":
		return value.Type == "string" && value.Format == "date"
	case "enum":
		return value.Type == "string" && len(value.Enum) > 0
	case "number":
		return value.Type == "integer" || value.Type == "number"
	case "boolean":
		return value.Type == "boolean"
	default:
		return false
	}
}
