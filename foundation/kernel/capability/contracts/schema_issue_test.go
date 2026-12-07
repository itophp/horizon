package contracts

import "testing"

func TestValidationIssueIdentifiesRuleWithoutEchoingInput(t *testing.T) {
	schema := Object(map[string]*Schema{
		"items": Array(Object(map[string]*Schema{"name": Str(1, 4)}, "name"), 1, 2),
	}, "items")
	for _, tc := range []struct {
		input Input
		want  ValidationIssue
	}{
		{Input{}, ValidationIssue{"required", "input.items", ""}},
		{Input{"items": "private-value"}, ValidationIssue{"type", "input.items", "array"}},
		{Input{"items": []any{}}, ValidationIssue{"minItems", "input.items", "1"}},
		{Input{"items": []any{1, 2, 3}}, ValidationIssue{"maxItems", "input.items", "2"}},
		{Input{"items": []any{map[string]any{}}}, ValidationIssue{"required", "input.items[0].name", ""}},
		{Input{"items": []any{map[string]any{"name": "ok"}, map[string]any{"name": "private-value"}}}, ValidationIssue{"maxLength", "input.items[1].name", "4"}},
		{Input{"items": []any{map[string]any{"name": "ok", "private-key": "private-value"}}}, ValidationIssue{"additionalProperties", "input.items[0]", ""}},
	} {
		err := schema.Validate(tc.input)
		issue := IssueOf(err)
		if Code(err) != "invalid" || issue == nil || *issue != tc.want {
			t.Errorf("want %#v, got %v (%#v)", tc.want, err, issue)
		}
	}
}
