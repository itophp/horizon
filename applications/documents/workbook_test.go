package documents

import (
	"context"
	"errors"
	"reflect"
	"testing"

	"horizon/foundation/ai/workbook"
	"horizon/foundation/kernel/capability/contracts"
)

func TestWorkbookRoundTrip(t *testing.T) {
	text := " =SUM(A2:A4) & <中文> "
	value, flag := 12.5, false
	data, err := writeWorkbook(t.Context(), []worksheetInput{
		{Name: "成本 & 收入", Rows: [][]workbookCell{{{Text: &text}, {}, {Number: &value}, {Boolean: &flag}}}},
		{Name: "汇总", Rows: [][]workbookCell{{{Text: &text}}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	first, err := workbook.Parse(t.Context(), data, "成本 & 收入")
	if err != nil {
		t.Fatal(err)
	}
	want := []workbook.Row{{Number: 1, Cells: []workbook.Cell{
		{Address: "A1", Type: "text", Value: text},
		{Address: "C1", Type: "number", Value: "12.5"},
		{Address: "D1", Type: "boolean", Value: "false"},
	}}}
	if !reflect.DeepEqual(first.Sheets, []string{"成本 & 收入", "汇总"}) || !reflect.DeepEqual(first.Rows, want) {
		t.Fatalf("unexpected workbook: %+v", first)
	}
	second, err := workbook.Parse(t.Context(), data, "汇总")
	if err != nil || len(second.Rows) != 1 || !reflect.DeepEqual(second.Rows[0].Cells, want[0].Cells[:1]) {
		t.Fatalf("unexpected second sheet: %+v (%v)", second, err)
	}
}

func TestWorkbookRejectsInvalidInputs(t *testing.T) {
	text, number := "=1+1", 2.0
	for _, tc := range []struct {
		name, reason, field string
		sheets              []worksheetInput
	}{
		{"no sheets", "minItems", "sheets", nil},
		{"invalid name", "worksheetName", "sheets[0].name", []worksheetInput{{Name: "A/B"}}},
		{"duplicate name", "duplicate", "sheets[1].name", []worksheetInput{{Name: "Sheet"}, {Name: "sheet"}}},
		{"ambiguous cell", "cellTypes", "sheets[0].rows[0][0]", []worksheetInput{{Name: "Sheet", Rows: [][]workbookCell{{{Text: &text, Number: &number}}}}}},
		{"too many cells", "maxItems", "sheets[0].rows[0]", []worksheetInput{{Name: "Sheet", Rows: [][]workbookCell{make([]workbookCell, maxColumns+1)}}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := writeWorkbook(t.Context(), tc.sheets)
			issue := contracts.IssueOf(err)
			if contracts.Code(err) != "invalid" || issue == nil || issue.Reason != tc.reason || issue.Field != tc.field {
				t.Fatalf("expected %s for %s, got %v (%+v)", tc.reason, tc.field, err, issue)
			}
		})
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := writeWorkbook(ctx, []worksheetInput{{Name: "Sheet"}}); !errors.Is(err, context.Canceled) {
		t.Fatalf("expected cancellation, got %v", err)
	}
}
