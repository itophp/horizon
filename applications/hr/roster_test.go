package hr

import (
	"os"
	"slices"
	"testing"

	"horizon/foundation/ai/workbook"
	c "horizon/foundation/kernel/capability/contracts"
)

func TestPersonnelMemberScopeAndOriginParity(t *testing.T) {
	for _, entry := range (Plugin{}).Entries() {
		d := entry.Definition
		if slices.Contains(d.Tags, "internal-only") {
			continue
		}
		member := slices.Contains([]string{reviewsName, evaluateName, selfGetName, selfRequestName, agMine, agDownloadMine}, d.Name)
		if (d.AuthorizationMode() == c.AuthorizationAuthenticated) != member {
			t.Errorf("unexpected member access to %s", d.Name)
		}
		if slices.Contains(d.Tags, c.TagPrivateContext) || d.AllowsOrigin(c.OriginHumanUI) != d.AllowsOrigin(c.OriginAgent) {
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
	actual := values["actualDate"]
	delete(values, "actualDate")
	if err = input.Validate(rows); err == nil {
		t.Fatal("workbook import must still require an arrival date")
	}
	values["actualDate"] = actual
	values["accountId"] = 23
	if err = input.Validate(rows); err == nil {
		t.Fatal("import must not accept account links from a workbook")
	}
}

func TestDirectoryEmployeeDateContracts(t *testing.T) {
	definitions := map[string]c.Definition{}
	for _, entry := range (Plugin{}).Entries() {
		definitions[entry.Definition.Name] = entry.Definition
	}
	for name, field := range map[string]*c.Schema{
		rosterName:       definitions[rosterName].Output.Properties["items"].Items.Properties["actualDate"],
		rosterExportName: definitions[rosterExportName].Output.Properties["items"].Items.Properties["actualDate"],
		staffGetName:     definitions[staffGetName].Output.Properties["actualDate"],
		payerListName:    definitions[payerListName].Output.Properties["unassigned"].Items.Properties["day"],
	} {
		for _, day := range []string{"", "2024-02-29"} {
			if err := field.ValidateValue(day); err != nil {
				t.Errorf("%s rejected %q: %v", name, day, err)
			}
		}
		if field.ValidateValue("2025-02-29") == nil {
			t.Errorf("%s accepted an invalid date", name)
		}
	}
	for name, field := range map[string]*c.Schema{
		confirmName:      definitions[confirmName].Input.Properties["actualDate"],
		rosterImportName: definitions[rosterImportName].Input.Properties["rows"].Items.Properties["values"].Properties["actualDate"],
		payerAssignName:  definitions[payerAssignName].Input.Properties["day"],
	} {
		if field.ValidateValue("") == nil {
			t.Errorf("%s accepted a blank date", name)
		}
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
