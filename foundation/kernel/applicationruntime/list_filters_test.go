package applicationruntime

import (
	"testing"

	"horizon/foundation/kernel/capability/contracts"
)

func TestConfiguredListFiltersFollowCapabilityContract(t *testing.T) {
	input := contracts.Object(map[string]*contracts.Schema{"filters": contracts.ListFilters(map[string]contracts.ListFilterRule{
		"score":   {Conditions: []string{"gte", "lte"}, Value: contracts.Int(0, 10)},
		"enabled": {Conditions: []string{"eq"}, Value: contracts.Bool()},
	})})
	provider := Provider{Filters: []ListFilterField{
		{Key: "score", LabelKey: "test:score", ValueType: "number", Conditions: []string{"gte"}, DefaultCondition: "gte", DefaultValue: 0},
		{Key: "enabled", LabelKey: "test:enabled", ValueType: "boolean", Conditions: []string{"eq"}, DefaultCondition: "eq", DefaultValue: false},
	}}
	if err := validateListFilterFields(provider, input); err != nil {
		t.Fatal(err)
	}
	provider.Filters[0].DefaultValue = "0"
	if err := validateListFilterFields(provider, input); err == nil {
		t.Fatal("accepted a string default for an integer")
	}
	provider.Filters[0].DefaultValue = 0
	provider.Filters[0].Conditions = []string{"gte", "contains"}
	if err := validateListFilterFields(provider, input); err == nil {
		t.Fatal("accepted an operator that the capability does not support")
	}
}

func TestLegacyFilterConditionAndRequiredInput(t *testing.T) {
	input := contracts.Object(map[string]*contracts.Schema{
		"projectId": contracts.Int(1, 100),
		"filters": contracts.ListFilters(map[string]contracts.ListFilterRule{
			"score": {Conditions: []string{"gte", "lte"}, Value: contracts.Int(0, 10)},
		}),
	}, "projectId")
	field := ListFilterField{
		Key: "score", LabelKey: "test:score", ValueType: "number",
		Conditions: []string{"gte", "lte"}, DefaultCondition: "lte", LegacyQuery: "minimum", LegacyCondition: "gte",
	}
	provider := Provider{Filters: []ListFilterField{field}, Input: []Mapping{Bind("projectId", "route.id")}}
	if err := validateListFilterFields(provider, input); err != nil {
		t.Fatal(err)
	}
	if err := validateListFilterMappings(provider.Filters, []Mapping{Bind("projectId", "query.minimum")}, input); err == nil {
		t.Fatal("accepted a legacy alias that removes the required project scope")
	}
	provider.Filters[0].LegacyCondition = "eq"
	if err := validateListFilterFields(provider, input); err == nil {
		t.Fatal("accepted a legacy condition outside the configured conditions")
	}
}

func TestFilterSchemaSupportsBoundedExpressions(t *testing.T) {
	schema := contracts.Object(map[string]*contracts.Schema{"filter": FilterSchema()}, "filter")
	leaf := map[string]any{"kind": "condition", "field": "name", "operator": "eq", "value": `"Sam"`}
	group := func(child any) map[string]any { return map[string]any{"kind": "and", "children": []any{child}} }
	for _, value := range []any{leaf, group(leaf), group(group(leaf))} {
		if err := schema.Validate(contracts.Input{"filter": value}); err != nil {
			t.Fatal(err)
		}
	}
	for _, value := range []any{group(group(group(leaf))), map[string]any{}, map[string]any{"kind": "or", "children": []any{}}, map[string]any{"kind": "condition", "unknown": true}} {
		if err := schema.Validate(contracts.Input{"filter": value}); err == nil {
			t.Fatalf("invalid filter accepted: %v", value)
		}
	}
}
