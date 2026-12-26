package registry

import (
	"context"
	"encoding/json"
	"testing"

	"horizon/foundation/kernel/capability/contracts"
)

func TestOptionalSnapshotPaging(t *testing.T) {
	d := definition("example.snapshot.read", "1.0.0")
	d.Input = contracts.Object(map[string]*contracts.Schema{"scope": contracts.Str(1, 8)}, "scope")
	d.Output = contracts.Object(map[string]*contracts.Schema{
		"items":   {Type: "array", Items: &contracts.Schema{Type: "integer"}},
		"details": {Type: "array", Items: &contracts.Schema{Type: "string"}},
		"total":   {Type: "integer"},
	}, "items", "details", "total")
	type snapshot struct {
		Items   []int64  `json:"items"`
		Details []string `json:"details"`
		Total   int      `json:"total"`
	}
	original := &snapshot{[]int64{1, 2, 9007199254740993}, []string{"one"}, 3}
	handler := contracts.Handler{Execute: func(ctx context.Context, in contracts.Input) (contracts.Output, error) {
		if len(in) != 1 || in["scope"] != "mine" {
			t.Fatalf("paging leaked into business inputs: %v", in)
		}
		return contracts.Output{Data: original, Summary: "authorized"}, nil
	}}
	entry := (Entry{Definition: d, Handler: handler}).WithListPaging()
	if d.Input.Properties["page"] != nil || d.Output.Properties["nextOffset"] != nil {
		t.Fatal("paging mutated shared schema")
	}
	in := contracts.Input{"scope": "mine"}
	if out, err := entry.Handler.Execute(t.Context(), in); err != nil || out.Data != original {
		t.Fatalf("unpaged result changed: %v", err)
	}
	for _, tc := range []struct {
		offset int
		want   string
	}{
		{0, `{"details":["one"],"items":[1,2],"nextOffset":2,"total":3}`},
		{2, `{"details":[],"items":[9007199254740993],"total":3}`},
		{99, `{"details":[],"items":[],"total":3}`},
	} {
		in["page"] = map[string]any{"offset": tc.offset, "limit": 2}
		if err := entry.Definition.Input.Validate(in); err != nil {
			t.Fatal(err)
		}
		out, err := entry.Handler.Execute(t.Context(), in)
		if err != nil || out.Summary != "authorized" || in["page"] == nil {
			t.Fatalf("page %d: %v", tc.offset, err)
		}
		raw, err := json.Marshal(out.Data)
		if err != nil || string(raw) != tc.want {
			t.Fatalf("page %d: %s %v", tc.offset, raw, err)
		}
	}
	for _, bad := range []map[string]any{{}, {"limit": 1}, {"offset": 0, "limit": 0}, {"offset": -1, "limit": 1}, {"offset": 0, "limit": 1, "extra": true}} {
		in["page"] = bad
		if entry.Definition.Input.Validate(in) == nil {
			t.Fatal("invalid page accepted", bad)
		}
	}
}
