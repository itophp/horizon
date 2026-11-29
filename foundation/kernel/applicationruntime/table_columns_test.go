package applicationruntime

import (
	"reflect"
	"testing"

	"horizon/foundation/kernel/capability/contracts"
)

func TestDefaultTableColumnPolicyUsesDisplayedProjectedScalars(t *testing.T) {
	definition := contracts.Definition{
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
	policy := DefaultTableColumnPolicy(component, &Provider{
		KeyField: "id", ResultPath: "items", Select: []string{"title", "private"},
	}, definition)
	if !reflect.DeepEqual(policy.Hideable, []string{"list:title", "list:private", "list:missing"}) ||
		!reflect.DeepEqual(policy.Formula, map[string]string{"title": "string"}) || policy.AI != nil {
		t.Fatal(policy)
	}
}
