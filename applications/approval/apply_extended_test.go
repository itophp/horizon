package approval

import (
	"horizon/applications/approval/port"
	c "horizon/foundation/kernel/capability/contracts"
	"testing"
	"time"
)

func TestPhoneAndAttendanceDisplayFields(t *testing.T) {
	type obj = map[string]any
	const phone = "+86 (010) 0012-3456"
	fields := []applyField{{Key: "phone", Type: "phone"}, {Key: "punch", Type: "punch"}, {Key: "shift", Type: "shift"}}
	enc := applyEncoding{ids: map[string]string{"phone": "Text-1", "punch": "Textarea-1", "shift": "Textarea-2"}}
	values := obj{"phone": phone, "punch": obj{"time": "2026-12-20T00:05", "direction": "in"}, "shift": obj{"date": "2026-12-20", "from": "早班", "to": "晚班", "reason": "换班"}}
	contents, err := enc.encode(fields, values, "", "values")
	if err != nil || len(contents) != 3 || contents[0].Kind != "phone" || contents[0].Text != phone || contents[1].Punch.Time != "2026-12-20T00:05" || contents[2].Shift.To != "晚班" {
		t.Fatalf("lost structured fields %v %v", contents, err)
	}
	partial := obj{"shift": obj{"date": "2026-12-20"}, "punch": obj{"direction": "out"}}
	if _, err = enc.encode(fields, partial, "", "values"); err != nil {
		t.Fatal(err)
	}
	enc.complete = true
	for _, invalid := range []obj{
		partial, {"shift": obj{"date": "2026-12-20", "from": "白班"}},
		{"punch": obj{"time": "2026-02-29T08:22", "direction": "in"}},
		{"punch": obj{"time": "2026-12-20T08:22", "direction": "late"}},
		{"shift": obj{"date": "2026-12-20", "from": "A", "to": "B", "control": "Text"}},
		{"phone": "123\n456"}, {"phone": 123}, {"phone": "++"}, {"phone": "abc"},
	} {
		if _, err := enc.encode(fields, invalid, "", "values"); c.Code(err) != "invalid" {
			t.Fatalf("invalid form accepted %v", invalid)
		}
	}
}

func TestPeriodValidation(t *testing.T) {
	type obj = map[string]any
	enc := applyEncoding{ids: map[string]string{"x": "Vacation-1"}, complete: true, zone: time.FixedZone("UTC+8", 8*3600)}
	f := applyField{Type: "vacation", Key: "x", Required: true, Options: []option{{Key: "7", Label: "Holiday"}}}
	input := obj{"unit": "day", "begin": "2026-01-01T00:00", "end": "2026-01-01T12:00", "leaveKey": "7", "seconds": 86400}
	check := func(want string) {
		t.Helper()
		result, err := enc.encode([]applyField{f}, obj{"x": input}, "", "values")
		if want == "" {
			if err != nil || len(result) != 1 || result[0].Range.Begin.Unix() != 1767196800 {
				t.Fatalf("unexpected encoding %v %v", result, err)
			}
			return
		}
		if issue := c.IssueOf(err); issue == nil || issue.Reason != want {
			t.Fatalf("expected %q got %v", want, err)
		}
	}
	check("")
	input["leaveKey"] = "999"
	check("approvalVacation")
	input["leaveKey"] = "7"
	input["end"] = "2026-01-01T11:30"
	check("approvalPeriod")
	input["end"] = "2026-01-01T12:00"
	delete(input, "seconds")
	day := obj{"date": "2026-01-01", "seconds": 43200}
	input["days"] = []any{day}
	check("")
	day["seconds"] = 1
	check("approvalPeriod")
	delete(input, "days")
	delete(input, "unit")
	delete(input, "leaveKey")
	f.Type = "overtime"
	f.Unit = "hour"
	input["seconds"] = 3600
	input["end"] = "2026-01-09T00:00"
	check("approvalPeriod")
}

func TestHiddenAndCalculatedValues(t *testing.T) {
	type obj = map[string]any
	n := int64(1800)
	s := instanceSnapshot{FieldIDs: map[string]string{"lines": "t", "lines.upload": "file", "period": "duration", "note": "hidden"},
		Detail: port.Detail{Form: map[string]port.FormState{"t": {Rows: []map[string]port.FormState{{"file": {Hidden: true}}}}, "duration": {Seconds: &n}, "hidden": {Hidden: true}}}}
	fields := []any{obj{"type": "table", "key": "lines", "children": []any{obj{"type": "file", "key": "upload"}}}, obj{"type": "duration", "key": "period"}, obj{"type": "text", "key": "note"}}
	cell := obj{"upload": []any{1}}
	v := obj{"lines": []any{cell}, "period": obj{}, "note": "hidden"}
	result := applyFormState(fields, v, s.FieldIDs, s.Detail.Form, "")
	if len(result) != 2 || v["note"] != nil || cell["upload"] != nil || v["period"].(obj)["seconds"] != n || !s.hiddenFile("values.lines[0].upload[0]") || s.hiddenFile("values.lines[1].upload[0]") {
		t.Fatal("unsafe form projection")
	}
}

func TestContactAndLocationInput(t *testing.T) {
	type obj = map[string]any
	enc := applyEncoding{ids: map[string]string{"x": "Contact-1"}, complete: true}
	check := func(kind string, value any) {
		if _, err := enc.encode([]applyField{{Key: "x", Type: kind}}, obj{"x": value}, "", "values"); err == nil {
			t.Fatal(kind)
		}
	}
	check("member", []any{float64(1), float64(2)})
	check("department", []any{"external-id"})
	check("location", obj{"latitude": "91", "longitude": "1", "address": "A", "title": "A", "time": 1})
	check("bank", obj{"accountType": 2, "accountName": "Test", "accountNumber": "001", "bank": obj{"bankAlias": "Test"}, "remote": true})
	check("tips", "spoofed")
}
