package applicationruntime

import (
	"reflect"
	"testing"

	"horizon/foundation/kernel/capability/contracts"
)

func TestDefaultTableColumnPolicyUsesDisplayedProjectedScalars(t *testing.T) {
	definition := contracts.Definition{
		ReadOnly: true,
		Input:    contracts.Object(map[string]*contracts.Schema{"page": contracts.Int(1, 100)}),
		Output: contracts.Object(map[string]*contracts.Schema{
			"items": contracts.Array(contracts.Object(map[string]*contracts.Schema{
				"id": {Type: "integer"}, "title": {Type: "string"}, "private": {Type: "string"}, "unprojected": {Type: "string"},
			}), 0, 20),
		}, "items"),
		OutputAccess: []contracts.FieldAccess{{Path: "items[].private", Permission: "test.private.read"}},
	}
	component := &ComponentSpec{Kind: "content-table", Props: map[string]any{
		"columns": []map[string]any{
			{"labelKey": "list:title", "fields": []map[string]any{{"path": "title"}}},
			{"labelKey": "list:private", "fields": []map[string]any{{"path": "private"}}},
			{"labelKey": "list:missing", "fields": []map[string]any{{"path": "unprojected"}}},
		},
	}}
	provider := &Provider{ID: "paged", Pagination: "server",
		KeyField: "id", ResultPath: "items", Select: []string{"title", "private"},
	}
	policy := DefaultTableColumnPolicy(component, provider, definition)
	if !reflect.DeepEqual(policy.Hideable, []string{"list:title", "list:private", "list:missing"}) ||
		!reflect.DeepEqual(policy.Formula, map[string]string{"title": "string"}) || policy.AI != nil {
		t.Fatal(policy)
	}
	ai := DefaultTableColumnAI(component, provider, definition, policy.Formula)
	if ai == nil || !ai.List || ai.RowProvider != provider.ID || !reflect.DeepEqual(ai.Fields, []string{"title"}) {
		t.Fatal(ai)
	}
	provider.KeyField = "missing"
	if ai := DefaultTableColumnAI(component, provider, definition, policy.Formula); ai != nil {
		t.Fatal(ai)
	}
}
