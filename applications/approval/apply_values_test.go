package approval

import (
	"encoding/json"
	"os"
	"testing"
	"time"

	c "horizon/foundation/kernel/capability/contracts"
)

func TestApplicationPurchaseEncoding(t *testing.T) {
	var fixture struct {
		PublishInput struct{ Design applyDesign }
		Binding      struct{ FieldIDs map[string]string }
		Draft        struct{ Values map[string]any }
	}
	raw, err := os.ReadFile("../../docs/approval-center-a01/purchase.json")
	if err != nil {
		t.Fatal(err)
	}
	if err = json.Unmarshal(raw, &fixture); err != nil {
		t.Fatal(err)
	}
	enc := applyEncoding{ids: fixture.Binding.FieldIDs, complete: true, zone: time.FixedZone("UTC+8", 8*3600)}
	values := fixture.Draft.Values
	values["delivery"] = "2026-01-01"
	contents, err := enc.encode(fixture.PublishInput.Design.Fields, values, "", "values")
	if err != nil {
		t.Fatal(err)
	}
	if enc.total() != "13600.00" || len(contents) != 4 || len(enc.files) != 1 || enc.files[0].ID != 501 || enc.files[0].Path != "values.quote[0]" {
		t.Fatalf("purchase encoding %v %v %v", contents, enc.total(), enc.files)
	}
	row := contents[1].Rows[0]
	if row[1].ID != "Number-1" || row[1].Number != "2" || row[2].ID != "Money-1" || row[2].Money != "6800.00" || contents[2].Date.Unix() != 1767196800 {
		t.Fatalf("unexpected field mappings: %+v", contents)
	}
	enc.files[0].Dest.ID = "media-file"
	if contents[3].Files[0].ID != "media-file" {
		t.Fatal("upload handle not bound to submission")
	}
}

func TestApplicationAmountAndValidation(t *testing.T) {
	columns := []applyField{{Key: "qty", Type: "number", CalcRole: "quantity", Required: true}, {Key: "price", Type: "money", CalcRole: "unitPrice", Required: true}}
	fields := []applyField{{Key: "lines", Type: "table", Children: columns, Required: true}, {Key: "file", Type: "file"}, {Key: "date", Type: "date"}}
	row := map[string]any{"rowId": "row1", "qty": float64(3), "price": "9007199254740993.01"}
	encode := func(complete bool, v map[string]any) (string, error) {
		e := applyEncoding{ids: map[string]string{"lines": "table", "lines.qty": "number", "lines.price": "money", "file": "file", "date": "date"}, zone: time.UTC, complete: complete}
		_, err := e.encode(fields, v, "", "values")
		return e.total(), err
	}
	if total, err := encode(true, map[string]any{"lines": []any{row}}); err != nil || total != "27021597764222979.03" {
		t.Fatal(total, err)
	}
	if _, err := encode(false, map[string]any{}); err != nil {
		t.Fatal(err)
	}
	for _, v := range []map[string]any{
		{},
		{"lines": []any{row, row}},
		{"lines": []any{row}, "injectedApprover": 123},
		{"lines": []any{map[string]any{"rowId": "r", "qty": 1, "price": "1/2"}}},
		{"lines": []any{map[string]any{"rowId": "r", "price": 0.12}}},
		{"lines": []any{row}, "file": []any{0.5}},
		{"lines": []any{row}, "date": "2025-02-29"},
	} {
		if _, err := encode(true, v); c.Code(err) != "invalid" {
			t.Errorf("accepted invalid values %v: %v", v, err)
		}
	}
}
