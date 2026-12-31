package hr

import (
	"reflect"
	"strings"
	"testing"
)

func TestProfileKeepsProjectsSeparateFromEmployment(t *testing.T) {
	work := []any{object{"employer": "Example", "responsibility": "Plan\nBuild"}}
	previous := object{"experience": work}
	profile := object{"experience": work, "projects": []any{
		object{"start": "2025-01", "end": "2025-12", "projectName": "Pilot", "role": "Engineer", "description": strings.Repeat("工", 3000)},
		object{"projectName": "Expansion"},
	}}
	schema := profileSchema()
	for _, p := range []object{previous, profile} {
		if err := schema.Validate(p); err != nil {
			t.Fatal(err)
		}
	}
	for _, invalid := range []object{
		{"projects": []any{object{"employer": "Example"}}},
		{"experience": []any{object{"projectName": "Pilot"}}},
		{"projects": []any{object{"description": strings.Repeat("工", 3001)}}},
	} {
		if schema.Validate(invalid) == nil {
			t.Fatal("accepted misplaced or oversized project fields")
		}
	}
	review := func(p object) object { return reviewEvidence(p, nil, "2026-01-01", "zh-CN") }
	if approvalChanged(previous, profile) || !reflect.DeepEqual(review(previous), review(profile)) {
		t.Fatal("projects changed the approval or AI review inputs")
	}
}
