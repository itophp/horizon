package applicationruntime

import (
	"fmt"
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
	identity := DefaultTableColumnAI(component, provider, definition, nil)
	if identity == nil || !reflect.DeepEqual(identity.Fields, []string{"id"}) {
		t.Fatalf("expected only the authorized key without displayed scalars: %+v", identity)
	}
	protected := definition
	protected.OutputAccess = []contracts.FieldAccess{{Path: "items[].id", Permission: "test.key.read"}}
	if DefaultTableColumnAI(component, provider, protected, nil) != nil {
		t.Fatal("restricted key exposed to Agent")
	}
	provider.KeyField = "missing"
	if ai := DefaultTableColumnAI(component, provider, definition, policy.Formula); ai != nil {
		t.Fatal(ai)
	}
}

func TestExplicitTableColumnAIUsesConfiguredPagedList(t *testing.T) {
	provider := &Provider{
		ID: "rows", KeyField: "id", Capability: Ref("example.record.list"),
		Pagination: "server", PageSize: 20, Input: []Mapping{Bind("page", "query.page")},
		Filters: []ListFilterField{{Key: "title", ValueType: "string", Conditions: []string{"contains"}, DefaultCondition: "contains"}},
	}
	definition := contracts.Definition{
		ReadOnly: true,
		Input: contracts.Object(map[string]*contracts.Schema{
			"page": contracts.Int(1, 100),
			"filters": contracts.ListFilters(map[string]contracts.ListFilterRule{
				"title": {Value: contracts.Str(1, 120), Conditions: []string{"contains"}},
			}),
		}),
		Output: contracts.Object(map[string]*contracts.Schema{
			"items": contracts.Array(contracts.Object(map[string]*contracts.Schema{
				"id": contracts.Int(1, 100), "title": contracts.Text(),
			}, "id", "title"), 0, 100),
		}, "items"),
	}
	component := &ComponentSpec{Kind: "table-panel", Data: "$rows", Props: map[string]any{
		"rowsPath": "items", "columns": []map[string]string{{"name": "title"}},
		"columnManagement": TableColumnPolicy{AI: &TableColumnAI{List: true, RowProvider: provider.ID, Fields: []string{"title"}}},
	}}
	bindings := map[string]DataSpec{"$rows": {Provider: provider.ID}}
	providers := map[string]*Provider{provider.ID: provider}
	definitions := map[string]contracts.Definition{"example.record.list@1.0.0": definition}
	if err := ValidateBoundTableColumnPolicy(component, bindings, providers, definitions); err != nil {
		t.Fatal(err)
	}
	data := bindings["$rows"]
	data.Transform = Path("data.items")
	bindings["$rows"] = data
	if err := ValidateBoundTableColumnPolicy(component, bindings, providers, definitions); err == nil {
		t.Fatal("accepted a list whose rows are transformed before display")
	}
}

func TestColumnAgentReceivesEveryAuthorizedScalar(t *testing.T) {
	properties := map[string]*contracts.Schema{"id": contracts.Int(1, 100)}
	var columns []map[string]string
	for i := 0; i < 25; i++ {
		name := fmt.Sprintf("value%02d", i)
		properties[name] = contracts.Text()
		columns = append(columns, map[string]string{"name": name})
	}
	d := contracts.Definition{ReadOnly: true, Input: contracts.Object(nil),
		Output:       contracts.Array(contracts.Object(properties), 0, 100),
		OutputAccess: []contracts.FieldAccess{{Path: "items[].value00", Permission: "test.private.read"}},
	}
	table := &ComponentSpec{Kind: "table-panel", Props: map[string]any{"columns": columns}}
	provider := &Provider{ID: "results", KeyField: "id"}
	policy := DefaultTableColumnPolicy(table, provider, d)
	ai := DefaultTableColumnAI(table, provider, d, policy.Formula)
	if ai == nil || len(ai.Fields) != 24 || ai.Fields[0] != "value01" || ai.Fields[23] != "value24" {
		t.Fatalf("expected all authorized fields without truncation, got %+v", ai)
	}
}
