package approval

import (
	"reflect"
	"strings"
	"testing"

	c "horizon/foundation/kernel/capability/contracts"
)

func TestFormulaCalculation(t *testing.T) {
	fields := []applyField{
		{Key: "total", Type: "formula", Expression: "([price] * [count] + -0.01) / 2"},
		{Key: "recover", Type: "formula", Expression: "[third] * 3"},
		{Key: "third", Type: "formula", Expression: "2 / 3"},
		{Key: "negative", Type: "formula", Expression: "-[third]"},
		{Key: "zero", Type: "formula", Expression: "[count] - 1 - 2"},
		{Key: "fraction", Type: "formula", Expression: "1 / 128"},
		{Key: "missing", Type: "formula", Expression: "[optional] * 3 + 4"},
		{Key: "count", Type: "number"}, {Key: "price", Type: "money"}, {Key: "optional", Type: "number"},
	}
	if err := validateFormulaDefinitions(fields, "design.fields"); err != nil {
		t.Fatal(err)
	}
	out := map[string]any{}
	err := calculateFormulas(fields, map[string]any{"price": "9007199254740993.01", "count": 3}, out, "values", false)
	want := map[string]any{"total": "13510798882111489.51", "third": "0.67", "recover": "2", "negative": "-0.67", "zero": "0", "fraction": "0.0078125"}
	if err != nil || !reflect.DeepEqual(out, want) {
		t.Fatalf("unexpected formula results %v (%v)", out, err)
	}
}

func TestFormulaRejectsInvalidDefinitionsAndInputs(t *testing.T) {
	fields := []applyField{
		{Key: "x", Type: "formula"}, {Key: "y", Type: "formula", Expression: "[x]+2"},
		{Key: "phone", Type: "phone"}, {Key: "count", Type: "number"},
	}
	for _, expr := range []string{"", "[x]", "[y]", "[phone]", "[missing]", "(", "1)", "1 2", "[count]+", "0x1", "1.2.3", "eval(1)", "1/0"} {
		fields[0].Expression = expr
		if err := validateFormulaDefinitions(fields, "design.fields"); c.Code(err) != "invalid" {
			t.Fatalf("accepted invalid expression %q: %v", expr, err)
		}
	}
	fields[0].Expression = "1 / [count]"
	for _, test := range []struct {
		values map[string]any
		reason string
	}{
		{map[string]any{"count": 0}, "approvalFormulaZero"},
		{map[string]any{"x": "9", "count": 2}, "contractMismatch"},
		{map[string]any{"count": "bad"}, "contractMismatch"},
	} {
		err := calculateFormulas(fields, test.values, map[string]any{}, "values", false)
		if issue := c.IssueOf(err); issue == nil || issue.Reason != test.reason {
			t.Fatalf("wanted %s, got %v", test.reason, err)
		}
	}
	fields[0].Expression = strings.Repeat("-", 200) + "1"
	if issue := c.IssueOf(validateFormulaDefinitions(fields, "design.fields")); issue == nil || issue.Reason != "approvalFormulaLimit" {
		t.Fatalf("unbounded nesting: %v", issue)
	}
	rows := []applyField{{Key: "lines", Type: "table", Children: []applyField{{Key: "sub", Type: "formula", Expression: "[count]"}}}, {Key: "count", Type: "number"}}
	if err := validateFormulaDefinitions(rows, "design.fields"); c.Code(err) != "invalid" {
		t.Fatal("accepted a cross-row reference")
	}
}

func TestFormulaResultsAreReadOnlyAndRowScoped(t *testing.T) {
	fields := []applyField{{Key: "n", Type: "number"}, {Key: "double", Type: "formula", Required: true, Expression: "[n]*2"}}
	fields = append(fields, applyField{Key: "lines", Type: "table", Children: fields})
	first, second := map[string]any{"rowId": "a", "n": 4}, map[string]any{"rowId": "b", "n": 0}
	values := map[string]any{"n": 3, "lines": []any{first, second}}
	enc := applyEncoding{ids: map[string]string{"n": "n", "double": "d", "lines": "l", "lines.n": "ln", "lines.double": "ld"}}
	if _, err := enc.encode(fields, values, "", "values"); err != nil {
		t.Fatal(err)
	}
	want := map[string]any{"double": "6", "lines": []any{map[string]any{"rowId": "a", "double": "8"}, map[string]any{"rowId": "b", "double": "0"}}}
	if !reflect.DeepEqual(enc.computed, want) || values["double"] != nil || first["double"] != nil {
		t.Fatalf("draft or projection differs %v %v", values, enc.computed)
	}
	facts := enc.ruleValues(values)
	if facts["double"] != "6" || !reflect.DeepEqual(facts["lines"], values["lines"]) || values["double"] != nil {
		t.Fatal("formula evaluation changed row inputs or wrote through to the draft")
	}
	first["double"] = "999"
	if _, err := enc.encode(fields, values, "", "values"); c.Code(err) != "invalid" {
		t.Fatal("accepted client formula value")
	}
	delete(first, "double")
	enc.complete = true
	contents, err := enc.encode(fields, values, "", "values")
	if err != nil || contents[1].Text != "6" || contents[2].Rows[0][1].Text != "8" || values["double"] != "6" || second["double"] != "0" {
		t.Fatalf("snapshot and submission disagree %v %v %v", values, contents, err)
	}
	if _, err := enc.encode(fields, map[string]any{}, "", "values"); c.Code(err) != "invalid" {
		t.Fatal("accepted an empty required result")
	}
}
