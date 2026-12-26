package approval

import (
	"encoding/json"
	"os"
	"reflect"
	"strings"
	"testing"
)

func TestSuggestionScope(t *testing.T) {
	raw, err := os.ReadFile("../../docs/approval-center-a01/purchase.json")
	if err != nil {
		t.Fatal(err)
	}
	var fixture struct {
		PublishInput struct{ Design map[string]any }
	}
	if err = json.Unmarshal(raw, &fixture); err != nil {
		t.Fatal(err)
	}
	original := fixture.PublishInput.Design
	original["groupName"], original["icon"] = "Office", "package"
	if err = designSchema().Validate(original); err != nil {
		t.Fatal(err)
	}
	branches := original["branches"].([]any)
	id := branches[0].(map[string]any)["id"].(string)
	if _, _, err = suggestionInput(original, "forged"); err == nil {
		t.Fatal("unknown selection accepted")
	}
	evidence, refs, err := suggestionInput(original, id)
	if err != nil {
		t.Fatal(err)
	}
	draft := evidence["design"].(map[string]any)
	if draft["groupName"] != nil || draft["icon"] != nil {
		t.Fatal("template presentation included in model evidence")
	}
	selected := draft["branches"].([]any)
	if len(selected) != 1 || draft["organizationIds"].([]any)[0] == float64(11) {
		t.Fatal("selection or directory aliases leaked")
	}
	draft["title"] = "out of scope"
	reply := func() string {
		data, err := json.Marshal(map[string]any{"design": draft})
		if err != nil {
			t.Fatal(err)
		}
		return string(data)
	}
	result, err := decodeSuggestion(reply(), original, id, refs)
	if err != nil || !reflect.DeepEqual(original, result.Data.(map[string]any)["design"]) {
		t.Fatalf("unexpected branch merge %v %v", result, err)
	}
	selected[0].(map[string]any)["id"] = "other"
	if _, err = decodeSuggestion(reply(), original, id, refs); err == nil {
		t.Fatal("wrong branch accepted")
	}
	selected[0].(map[string]any)["id"] = id
	draft["organizationIds"] = []any{987654}
	if _, err = decodeSuggestion(reply(), original, id, refs); err == nil {
		t.Fatal("invented identity accepted")
	}
	draft["secret"] = "hidden"
	if err = designSchema().Validate(draft); err == nil {
		t.Fatal("unexpected input accepted")
	}
}

func TestRemovedApproversRejectedByEditorAndSuggestions(t *testing.T) {
	for _, selector := range []string{"organization_manager", "self", "chosen", "field_member", "tag", "department_tag"} {
		t.Run(selector, func(t *testing.T) {
			node := map[string]any{"selector": selector, "mode": "single"}
			branch := map[string]any{"id": "a", "when": map[string]any{"organizationId": 11, "departmentId": 12}, "nodes": []any{node}, "cc": []any{}}
			design := map[string]any{"templateCode": "buka", "title": "Clock correction", "organizationIds": []any{11}, "fields": []any{}, "branches": []any{branch}}
			if err := designSchema().Validate(design); err == nil {
				t.Fatal("retired approver accepted in template")
			}
			reply, err := json.Marshal(map[string]any{"design": design})
			if err != nil {
				t.Fatal(err)
			}
			if _, err = decodeSuggestion(string(reply), design, "", aliases{}); err == nil {
				t.Fatal("retired approver accepted from model")
			}
		})
	}
}

func TestExtendedEditorDraft(t *testing.T) {
	raw := `{"templateCode":"purchase","title":"Purchase","organizationIds":[11],"fields":[{"key":"delivery","type":"single","label":"Delivery","required":true,"options":[{"key":"air","label":"Air"}],"print":false}],"branches":[{"id":"a","when":{"organizationId":11,"departmentId":12},"nodes":[{"selector":"multi_account","mode":"sequential","members":[{"selector":"account","accountId":803}]}],"cc":[]}]}`
	var design map[string]any
	if err := json.Unmarshal([]byte(raw), &design); err != nil {
		t.Fatal(err)
	}
	for _, kind := range []string{"text", "textarea", "number", "money", "formula", "date", "datetime", "duration", "single", "multi", "member", "department", "location", "file", "image", "related", "table", "tips", "phone", "bank", "vacation", "business_trip", "out", "overtime", "punch", "shift"} {
		item := map[string]any{"key": "field", "label": "Field", "required": true, "type": kind}
		if kind == "table" {
			item["children"] = []any{}
		}
		design["fields"] = []any{item}
		if err := designSchema().Validate(design); err != nil {
			t.Fatalf("%s: %v", kind, err)
		}
	}
	if err := json.Unmarshal([]byte(raw), &design); err != nil {
		t.Fatal(err)
	}
	evidence, refs, err := suggestionInput(design, "")
	if err != nil {
		t.Fatal(err)
	}
	reply, err := json.Marshal(map[string]any{"design": evidence["design"]})
	if err != nil || strings.Contains(string(reply), "803") {
		t.Fatal("member ID leaked")
	}
	result, err := decodeSuggestion(string(reply), design, "", refs)
	if err != nil || !reflect.DeepEqual(result.Data.(map[string]any)["design"], design) {
		t.Fatalf("extended design roundtrip %v", err)
	}
}
