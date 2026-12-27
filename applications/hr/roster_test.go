package hr

import (
	"os"
	"slices"
	"testing"

	"horizon/foundation/ai/workbook"
	c "horizon/foundation/kernel/capability/contracts"
)

func TestPersonnelPrivateContext(t *testing.T) {
	for _, entry := range (Plugin{}).Entries() {
		d := entry.Definition
		if slices.Contains(d.Tags, "internal-only") {
			continue
		}
		member := slices.Contains([]string{reviewsName, evaluateName, selfGetName, selfRequestName, agMine, agDownloadMine}, d.Name)
		if (d.AuthorizationMode() == c.AuthorizationAuthenticated) != member {
			t.Errorf("unexpected member access to %s", d.Name)
		}
		if slices.Contains(d.Tags, c.TagPrivateContext) != (d.Name != listName) {
			t.Errorf("unexpected model access policy for %s", d.Name)
		}
	}
}

func TestHRRosterTemplateMatchesImport(t *testing.T) {
	page := rosterImportPage()
	component := page.Root.Layout.Children[1].Layout.Children[0].Component
	raw, err := os.ReadFile("../../apps/web/public" + component.Props["templatePath"].(string))
	if err != nil {
		t.Fatal(err)
	}
	sheet, err := workbook.Parse(t.Context(), raw, "")
	if err != nil {
		t.Fatal(err)
	}
	fields := rosterImportFields()
	if len(sheet.Rows) < 2 || len(sheet.Rows[0].Cells) != len(fields) {
		t.Fatalf("incomplete template: %+v", sheet.Rows)
	}
	headers := component.Props["headers"].(object)
	for i, col := range sheet.Rows[0].Cells {
		if headers[col.Value] != fields[i].Name {
			t.Fatalf("unrecognized header at %s", col.Address)
		}
	}
	input := Plugin{}.rosterImportEntry().Definition.Input
	values := object{}
	for i, cell := range sheet.Rows[1].Cells {
		field := fields[i]
		if field.Reference != "" {
			// Choice fields are resolved through the authorized directory.
			values[field.Name] = i + 1
		} else {
			values[field.Name] = cell.Value
		}
	}
	rows := c.Input{"rows": []any{object{"rowId": 1, "values": values}}}
	if err = input.Validate(rows); err != nil {
		t.Fatal(err)
	}
	values["accountId"] = 23
	if err = input.Validate(rows); err == nil {
		t.Fatal("import must not accept account links from a workbook")
	}
}

func TestHRRosterFilters(t *testing.T) {
	schema, fields := rosterFilters()
	for _, field := range fields {
		for _, op := range field.Conditions {
			if schema.ListFilterValue(field.Key, op) == nil {
				t.Fatalf("missing %s %s", field.Key, op)
			}
		}
	}
	if schema.ListFilterValue("ownerId", "eq") != nil || schema.ListFilterValue("status", "contains") != nil {
		t.Fatal("unexpected filter exposed")
	}
}
