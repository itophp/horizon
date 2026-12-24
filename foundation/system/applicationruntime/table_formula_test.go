package applicationruntime

import (
	"testing"

	ar "horizon/foundation/kernel/applicationruntime"
)

func TestCompileTableFormula(t *testing.T) {
	fields := map[string]string{"quantity": "integer", "price": "number", "paid": "boolean", "title": "string"}
	for _, tc := range []struct {
		source, output, operation string
	}{
		{`ROUND([quantity] * [price], 2)`, "number", "ROUND"},
		{`IF([paid], CONCAT("Title [literal]: ", [title]), "Unpaid")`, "string", "IF"},
		{`COALESCE([price], 0) >= 10`, "boolean", ">="},
		{`null`, "string", "literal"},
	} {
		t.Run(tc.source, func(t *testing.T) {
			program, err := compileTableFormula(tc.source, tc.output, fields)
			if err != nil || program[len(program)-1].Op != tc.operation {
				t.Fatalf("unexpected program %#v: %v", program, err)
			}
		})
	}
	for _, source := range []string{`[unknown]`, `[price] + "5"`, `os.Exit(0)`, `IF(true, 1, "text")`, `1;2`, `[title]`, `[quantity) `} {
		if _, err := compileTableFormula(source, "number", fields); err == nil {
			t.Errorf("accepted invalid numeric formula %q", source)
		}
	}
}

func TestTableColumnConfigurationPolicy(t *testing.T) {
	policy := ar.TableColumnPolicy{
		Hideable: []string{"title"}, Formula: map[string]string{"quantity": "integer"},
		AI: &ar.TableColumnAI{Fields: []string{"title"}},
	}
	ai := dynamicTableColumn{ID: "risk", Name: "Risk", Kind: "ai", Prompt: "Assess the title", Output: "label", Labels: []string{"Low", "High"}}
	global := []dynamicTableColumn{ai}
	config := tableColumnConfig{Hidden: []string{"title", "global/risk"}, Columns: []dynamicTableColumn{
		{ID: "total", Name: "Total", Kind: "formula", Formula: "[quantity] * 2", Output: "number"},
	}}
	if err := validateTableColumnConfig(config, policy, "personal", global); err != nil {
		t.Fatal(err)
	}
	if err := validateTableColumnConfig(config, policy, "personal", nil); err == nil {
		t.Fatal("accepted a reference to an unknown shared column")
	}
	if _, err := checkedTableColumn(ai, ar.TableColumnPolicy{}); err != nil {
		t.Fatalf("creating an Agent column should not require a field source: %v", err)
	}
	var m Module
	for _, entry := range m.tableColumnEntries() {
		if entry.Definition.Name == tableColumnsSave || entry.Definition.Name == tableColumnsSaveGlobal {
			column := entry.Definition.Input.Properties["columns"].Items
			for _, property := range []string{"fields", "related"} {
				err := column.Validate(map[string]any{"id": "risk", "name": "Risk", "kind": "ai", "output": "text", "prompt": "Assess", property: []any{"private"}})
				if err == nil {
					t.Fatalf("%s accepted a caller-defined %s scope", entry.Definition.Name, property)
				}
			}
		}
	}
}
