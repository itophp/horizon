package applicationruntime

import (
	"encoding/json"
	"strings"
	"testing"
	"unicode/utf8"

	"horizon/foundation/kernel/capability/contracts"
)

func TestMetadataFragmentSelection(t *testing.T) {
	type record struct {
		ID     uint64 `json:"id"`
		Name   string `json:"name"`
		Hidden string `json:"-"`
	}
	item := record{ID: 9007199254740993, Name: strings.Repeat("中文🧩\\\"", 2000), Hidden: "private"}
	source := map[string]any{"rows": []record{item}}
	page := map[string]any{"path": []string{"rows", "0"}}
	in := contracts.Input{"fragment": page}
	raw, err := json.Marshal(item)
	if err != nil {
		t.Fatal(err)
	}
	var combined strings.Builder
	for {
		data, e := metadataFragment(source, in)
		if e != nil {
			t.Fatal(e)
		}
		piece := data["fragment"].(map[string]any)
		text := piece["json"].(string)
		wire, e := json.Marshal(data)
		if e != nil || len(wire) > 10000 || !utf8.ValidString(text) || len(text) == 0 || piece["totalBytes"] != len(raw) {
			t.Fatal("invalid fragment", len(wire), e)
		}
		combined.WriteString(text)
		if piece["next"] == nil {
			break
		}
		page["cursor"] = piece["next"]
		if _, e = metadataFragment(map[string]any{"rows": []record{{ID: 1}}}, in); contracts.Code(e) != "conflict" {
			t.Fatal("cursor accepted for a different result", e)
		}
	}
	if combined.String() != string(raw) {
		t.Fatal("selected data changed in transit")
	}
	for _, path := range [][]string{{"rows", "0", "Hidden"}, {"rows", "-1"}, {"rows", "01"}, {"rows", "1"}, {"rows", "0", "id", "more"}} {
		if _, e := metadataFragment(source, contracts.Input{"fragment": map[string]any{"path": path}}); contracts.Code(e) != "not_found" {
			t.Fatalf("path %v: %v", path, e)
		}
	}
}

func TestMetadataFragmentUTF8Cursor(t *testing.T) {
	input := map[string]any{"path": []string{}}
	in := contracts.Input{"fragment": input}
	value := strings.Repeat("测", fragmentBytes)
	data, err := metadataFragment(value, in)
	if err != nil {
		t.Fatal(err)
	}
	cursor := data["fragment"].(map[string]any)["next"].(map[string]any)
	input["cursor"] = cursor
	for _, offset := range []int{2, len(value) + 2} {
		cursor["offset"] = offset
		if _, err = metadataFragment(value, in); contracts.Code(err) != "invalid" {
			t.Fatal("invalid offset", offset, err)
		}
	}
}
