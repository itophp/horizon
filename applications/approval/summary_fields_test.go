package approval

import (
	"encoding/json"
	"reflect"
	"testing"

	"horizon/applications/approval/port"
)

func TestSummaryFieldSelection(t *testing.T) {
	design := map[string]any{
		"templateCode": "request", "title": "Request", "organizationIds": []any{}, "branches": []any{},
		"fields": []any{
			map[string]any{"key": "purpose", "label": "Purpose", "type": "text", "required": false},
			map[string]any{"key": "payment", "label": "Payment", "type": "bank", "required": false},
			map[string]any{"key": "lines", "label": "Lines", "type": "table", "required": false, "children": []any{
				map[string]any{"key": "item", "label": "Item", "type": "text", "required": false},
			}},
		},
	}
	for _, keys := range [][]any{{"missing"}, {"payment"}, {"lines"}, {"item"}, {"lines.item"}, {"purpose", "purpose"}} {
		design["summaryFields"] = keys
		if err := validateSummaryFields(design); err == nil {
			t.Fatalf("accepted invalid selection %v", keys)
		}
	}
	design["summaryFields"] = []any{"purpose"}
	if err := designSchema().Validate(design); err != nil {
		t.Fatal(err)
	}
	if err := validateSummaryFields(design); err != nil {
		t.Fatal(err)
	}
	evidence, refs, err := suggestionInput(design, "")
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := evidence["design"].(map[string]any)["summaryFields"]; ok {
		t.Fatal("list visibility was sent to the model")
	}
	reply, err := json.Marshal(map[string]any{"design": design})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = decodeSuggestion(string(reply), design, "", refs); err == nil {
		t.Fatal("model changed the list projection")
	}
}

func TestApprovalSummaryUsesOnlySelectedVisibleFields(t *testing.T) {
	type obj = map[string]any
	s := instanceSnapshot{
		FieldIDs:  map[string]string{"note": "hidden"},
		Detail:    port.Detail{Form: map[string]port.FormState{"hidden": {Hidden: true}}},
		Vacations: []option{{Key: "1", Label: "Annual"}},
		Values: obj{
			"note": "redacted", "internal": "private", "reason": "Trip", "amount": "1234.5600", "quantity": float64(0),
			"category": "A", "tags": []any{"Y", "X"}, "stale": "unmapped",
			"leave": obj{"begin": "2026-05-20T08:00", "end": "2026-05-21T12:00", "leaveKey": "1"},
		},
	}
	design := obj{"fields": []any{
		obj{"key": "reason", "type": "text", "label": "Reason"},
		obj{"key": "note", "type": "text", "label": "Note"},
		obj{"key": "internal", "type": "text", "label": "Internal"},
		obj{"key": "amount", "type": "money", "label": "Cost"},
		obj{"key": "quantity", "type": "number", "label": "Count"},
		obj{"key": "category", "type": "single", "label": "Category", "options": []option{{Key: "A", Label: "Staff"}}},
		obj{"key": "tags", "type": "multi", "label": "Tags", "options": []option{{Key: "X", Label: "West"}, {Key: "Y", Label: "East"}}},
		obj{"key": "stale", "type": "single", "label": "Unknown option"},
		obj{"key": "leave", "type": "vacation", "label": "Leave"},
	}}
	read := func() []obj {
		t.Helper()
		raw, err := json.Marshal(design)
		if err != nil {
			t.Fatal(err)
		}
		items, err := approvalSummary(raw, s)
		if err != nil {
			t.Fatal(err)
		}
		return items
	}
	if items := read(); items == nil || len(items) != 0 {
		t.Fatalf("legacy design returned summary data %v", items)
	}
	design["summaryFields"] = []string{"note", "amount", "quantity", "category", "tags", "stale", "leave", "reason"}
	want := []obj{
		{"label": "Reason", "value": "Trip"},
		{"label": "Cost", "value": "1234.5600"},
		{"label": "Count", "value": "0"},
		{"label": "Category", "value": "Staff"},
		{"label": "Tags", "value": "East · West"},
		{"label": "Leave", "value": "Annual · 2026-05-20 08:00 – 2026-05-21 12:00"},
	}
	if items := read(); !reflect.DeepEqual(items, want) || s.Values["note"] != "redacted" {
		t.Fatalf("unexpected summary or modified snapshot %v", items)
	}
}

func TestSummaryOmitsSensitiveAndUnsupportedControls(t *testing.T) {
	for _, kind := range []string{"bank", "phone", "member", "department", "related", "location", "file", "image", "table", "tips", "formula", "shift", "punch", "other"} {
		if value := summaryValue(applyField{Type: kind}, "private", nil); value != "" {
			t.Fatalf("%s control returned a value", kind)
		}
	}
}
