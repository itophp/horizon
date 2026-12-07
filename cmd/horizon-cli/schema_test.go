package main

import (
	"encoding/json"
	ar "horizon/foundation/kernel/applicationruntime"
	"horizon/internal/layoutschema"
	"os"
	"testing"
)

func TestPageLayoutContractMatchesRuntime(t *testing.T) {
	raw, err := os.ReadFile("../../internal/layoutschema/testdata/layouts.json")
	if err != nil {
		t.Fatal(err)
	}
	var cases []struct {
		Name, Version string
		Valid         bool
		Layout        json.RawMessage
	}
	if err := json.Unmarshal(raw, &cases); err != nil {
		t.Fatal(err)
	}
	guide, err := schemaFor("page")
	if err != nil {
		t.Fatal(err)
	}
	schema, err := guide.Schema.Resolve(nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range cases {
		t.Run(tc.Name, func(t *testing.T) {
			page := map[string]any{
				"schemaVersion": "3.0", "id": "sample", "route": "/sample", "titleKey": "sample:title", "permission": "sample.read",
				"root": map[string]any{"type": "layout", "layout": tc.Layout},
			}
			if tc.Version != "" {
				page["layoutVersion"] = tc.Version
			}
			wire, err := json.Marshal(map[string]any{"page": page, "providers": []ar.Provider{}})
			if err != nil {
				t.Fatal(err)
			}
			var value any
			if err := json.Unmarshal(wire, &value); err != nil {
				t.Fatal(err)
			}
			if err := schema.Validate(value); (err == nil) != tc.Valid {
				t.Errorf("CLI schema valid=%v, want %v: %v", err == nil, tc.Valid, err)
			}
			pageRaw, err := json.Marshal(page)
			if err != nil {
				t.Fatal(err)
			}
			if err = layoutschema.ValidatePage(pageRaw); err == nil {
				var typed ar.PageV3
				if err := json.Unmarshal(pageRaw, &typed); err != nil {
					t.Fatal(err)
				}
				err = ar.ValidateProtocol(ar.ApplicationV3{SchemaVersion: "3.0", ID: "sample", Source: "builtin", Permission: "sample.read", Pages: []ar.PageV3{typed}})
			}
			if (err == nil) != tc.Valid {
				t.Errorf("Go runtime valid=%v, want %v: %v", err == nil, tc.Valid, err)
			}
		})
	}
}

func TestSchemaGuidesDescribeRegisteredDefinitions(t *testing.T) {
	c, _, err := loadCatalog()
	if err != nil {
		t.Fatal(err)
	}
	for _, kind := range schemaKinds {
		t.Run(kind, func(t *testing.T) {
			guide, err := schemaFor(kind)
			if err != nil {
				t.Fatal(err)
			}
			if guide.Description == "" || len(guide.Rules) == 0 {
				t.Fatal("missing schema guidance")
			}
			for name, property := range guide.Schema.Properties {
				if property.Description == "" {
					t.Errorf("missing field description for %s", name)
				}
			}
			resolved, err := guide.Schema.Resolve(nil)
			if err != nil {
				t.Fatal(err)
			}
			count := 0
			for _, entry := range c.Items {
				if entry.Kind != kind {
					continue
				}
				raw, err := json.Marshal(entry.Definition)
				if err != nil {
					t.Fatal(err)
				}
				var document any
				if err = json.Unmarshal(raw, &document); err != nil {
					t.Fatal(err)
				}
				if err = resolved.Validate(document); err != nil {
					t.Errorf("%s@%s: %v", entry.ID, entry.Version, err)
				}
				count++
			}
			if count == 0 {
				t.Fatal("no registered definitions to validate")
			}
		})
	}
}
