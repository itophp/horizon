package approval

import (
	"context"
	"encoding/json"
	"reflect"
	"testing"
	"time"

	"horizon/applications/approval/port"
	"horizon/applications/wecom/channel"
	c "horizon/foundation/kernel/capability/contracts"
)

type controlProvider struct {
	channel.Provider
	template channel.Template
}

func (p controlProvider) GetTemplate(context.Context, string) (channel.Template, error) {
	return p.template, nil
}
func (p controlProvider) CreateTemplate(context.Context, channel.Template) (string, error) {
	return "new", nil
}

func TestOfficialControls(t *testing.T) {
	fields := []publishedField{
		{Type: "datetime"}, {Type: "member", Multiple: true}, {Type: "department"}, {Type: "location", Distance: 300},
		{Type: "tips", Hint: "read", LinkURL: "https://example.org", LinkTitle: "more"}, {Type: "related"}, {Type: "image"}, {Type: "bank"},
		{Type: "duration", Unit: "day", PerDaySeconds: 28800, Workdays: true},
	}
	for i := range fields {
		fields[i].Key = fields[i].Type
		fields[i].Label = fields[i].Type
	}
	form, ids, err := compilePublication("Travel", fields, nil)
	if err != nil {
		t.Fatal(err)
	}
	if ids["datetime"] != "Date-1" || ids["department"] != "Contact-2" || ids["image"] != "File-1" || ids["bank"] != "BankAccount-1" || ids["related"] != "RelatedApproval-1" {
		t.Fatal(ids)
	}
	rows := form.Content.Controls
	for i, want := range map[int]string{0: `{"date":{"type":"hour"}}`, 1: `{"contact":{"type":"multi","mode":"user"}}`, 2: `{"contact":{"type":"single","mode":"department"}}`, 3: `{"location":{"distance":300}}`, 6: `{"file":{"is_only_photo":1}}`, 8: `{"date_range":{"type":"halfday","official_holiday":1,"perday_duration":28800}}`} {
		var a, b map[string]any
		if json.Unmarshal([]byte(want), &a) != nil || json.Unmarshal(rows[i].Config, &b) != nil || !matchesConfig(a, b) {
			t.Fatalf("config %d: %s", i, rows[i].Config)
		}
	}
	if !sameControls(rows, rows) {
		t.Fatal("readback failed")
	}
	altered := append([]channel.Control{}, rows...)
	altered[0].Config = []byte(`{"date":{"type":"day"}}`)
	if sameControls(rows, altered) {
		t.Fatal("changed date precision")
	}
}

func TestUnknownControlsRejected(t *testing.T) {
	for _, kind := range []string{"unknown", "Formula", "PhoneNumber", "PunchCorrection"} {
		_, _, err := compilePublication("Form", []publishedField{{Type: kind, Key: "entry", Label: "Entry"}}, nil)
		if issue := c.IssueOf(err); issue == nil || issue.Reason != "approvalControl" || issue.Field != "design.fields[0]" || issue.Constraint != kind {
			t.Fatal(err)
		}
		_, _, err = compilePublication("Form", []publishedField{{Type: "table", Key: "items", Label: "Items", Children: []publishedField{{Type: kind}}}}, nil)
		if issue := c.IssueOf(err); issue == nil || issue.Reason != "approvalControl" || issue.Field != "design.fields[0].children[0]" || issue.Constraint != kind {
			t.Fatal(err)
		}
	}
}

type textControlProvider struct {
	controlProvider
	sent []channel.Content
}

func (p *textControlProvider) Submit(_ context.Context, s channel.Submission) (string, error) {
	p.sent = s.Contents
	return "accepted-1", nil
}

func TestTextControlsThroughPublicationAndSubmission(t *testing.T) {
	for _, tc := range []struct {
		input         port.Content
		control, text string
	}{
		{port.Content{Kind: "phone", Text: "+86 01234567890"}, "Text", "+86 01234567890"},
		{port.Content{Kind: "formula", Text: "0.00"}, "Text", "0.00"},
		{port.Content{Kind: "punch", Punch: &port.Punch{Time: "2026-01-02T08:04", Direction: "in", Reason: "忘记打卡"}}, "Textarea", "补卡时间：2026-01-02 08:04\n打卡方向：上班\n补卡原因：忘记打卡"},
		{port.Content{Kind: "shift", Shift: &port.Shift{Date: "2026-01-02", From: "早班", To: "晚班", Reason: "临时调整"}}, "Textarea", "调班日期：2026-01-02\n原班次：早班\n新班次：晚班\n调班原因：临时调整"},
	} {
		t.Run(tc.input.Kind, func(t *testing.T) {
			fields := []publishedField{
				{Key: "main", Type: tc.input.Kind, Label: "Main", Required: true, Hint: "Example"},
				{Key: "items", Type: "table", Label: "Items", Children: []publishedField{{Key: "line", Type: tc.input.Kind, Label: "Line"}}},
			}
			form, ids, err := compilePublication("Form", fields, nil)
			if err != nil {
				t.Fatal(err)
			}
			main := form.Content.Controls[0].Property
			var nested struct {
				Table struct {
					Children []channel.Control `json:"children"`
				} `json:"table"`
			}
			if err = json.Unmarshal(form.Content.Controls[1].Config, &nested); err != nil {
				t.Fatal(err)
			}
			line := nested.Table.Children[0].Property
			if main.Type != tc.control || main.ID != tc.control+"-1" || main.Required != 1 || chineseText(main.Placeholder) != "Example" ||
				line.Type != tc.control || line.ID != tc.control+"-2" || line.Required != 0 || ids["main"] != main.ID || ids["items.line"] != line.ID {
				t.Fatalf("incorrect text mapping: %+v, %+v", main, line)
			}
			provider := &textControlProvider{controlProvider: controlProvider{template: form}}
			if binding := sendPublication(t.Context(), provider, form, ids, []int64{1}, nil); binding.Status != "active" {
				t.Fatal(binding)
			}
			updated, retained, err := compilePublication("Form", []publishedField{fields[1], fields[0]}, ids)
			if err != nil || !reflect.DeepEqual(retained, ids) || !sameControls(form.Content.Controls[1:], updated.Content.Controls[:1]) {
				t.Fatalf("reordered fields lost IDs: %v, %v", retained, err)
			}
			nested.Table.Children[0].Property.Type = "Number"
			updated.Content.Controls[0].Config, err = json.Marshal(nested)
			if err != nil {
				t.Fatal(err)
			}
			if sameControls(form.Content.Controls[1:], updated.Content.Controls[:1]) {
				t.Fatal("readback accepted the wrong child control")
			}
			top, child := tc.input, tc.input
			top.ID, child.ID = main.ID, line.ID
			empty := port.Content{Kind: tc.input.Kind, ID: line.ID}
			p := plan{Provider: provider, values: []port.Content{top, {Kind: "table", ID: ids["items"], Rows: [][]port.Content{{child}, {empty}}}}}
			_, _, digest := p.DigestInput()
			if _, status, _ := p.Submit(t.Context()); status != "accepted" || !reflect.DeepEqual(digest, provider.sent) {
				t.Fatal("submission disagrees with preview")
			}
			rows := provider.sent[1].Value.Rows
			for id, item := range map[string]channel.Content{main.ID: provider.sent[0], line.ID: rows[0].List[0]} {
				if item.ID != id || item.Control != tc.control || !reflect.DeepEqual(item.Value, channel.Value{Text: tc.text}) {
					t.Fatalf("unexpected text payload: %+v", item)
				}
			}
			if item := rows[1].List[0]; item.ID != line.ID || item.Control != tc.control || !reflect.DeepEqual(item.Value, channel.Value{}) {
				t.Fatalf("incorrect empty cell: %+v", item)
			}
		})
	}
}

func TestAttendanceTextOmitsMissingParts(t *testing.T) {
	punch := port.Content{Kind: "punch", Punch: &port.Punch{Time: "2026-01-02T18:31", Direction: "out"}}
	shift := port.Content{Kind: "shift", Shift: &port.Shift{Date: "2026-01-02", From: "晚班", To: "早班", Reason: " "}}
	if attendanceText(punch) != "补卡时间：2026-01-02 18:31\n打卡方向：下班" || attendanceText(shift) != "调班日期：2026-01-02\n原班次：晚班\n新班次：早班" {
		t.Fatal("missing reason should not add an empty line")
	}
}

func TestAttendanceAndVacation(t *testing.T) {
	for kind, label := range map[string]string{"business_trip": "出差", "out": "外出", "overtime": "加班", "vacation": "请假"} {
		f := publishedField{Type: kind, Key: "period", Label: label, Required: true, Unit: "hour", PerDaySeconds: 28800}
		form, ids, err := compilePublication("Form", []publishedField{f}, nil)
		if err != nil {
			t.Fatal(err)
		}
		if _, _, err = compilePublication("Form", []publishedField{f, {Type: "vacation", Key: "other", Label: "other", Required: true}}, nil); err == nil {
			t.Fatal("mixed attendance")
		}
		if kind == "vacation" {
			unknown := sendPublication(t.Context(), controlProvider{template: form}, form, ids, []int64{1}, nil)
			if unknown.Status != "unknown" || unknown.ExternalTemplateID != "new" {
				t.Fatal("missing leave types must not activate")
			}
			form.Content.Controls[0].Config = []byte(`{"vacation_list":{"item":[{"id":7,"name":[{"lang":"zh_CN","text":"年假"}]}]}}`)
			binding := sendPublication(t.Context(), controlProvider{template: form}, form, ids, []int64{1}, &port.ExistingForm{ExternalTemplateID: "new"})
			if binding.Status != "active" || len(binding.Vacations) != 1 || binding.Vacations[0].Key != "7" {
				t.Fatal(binding)
			}
		}
		period := &port.TimeRange{Begin: time.Unix(7200, 0), End: time.Unix(10800, 0), Unit: "hour", LeaveKey: "7", LeaveLabel: "年假", Days: []port.Day{{Date: time.Unix(0, 0), Seconds: 3600}}}
		out := (mappedContacts{}).encode([]port.Content{{ID: ids["period"], Kind: kind, Range: period}})[0].Value
		att := out.Attendance
		if kind == "vacation" {
			att = out.Vacation["attendance"].(map[string]any)
			if out.Vacation["selector"] == nil {
				t.Fatal("missing leave option")
			}
		}
		if att["type"] != attendanceTypes[kind] || att["slice_info"] == nil || att["date_range"].(map[string]any)["new_duration"] != nil {
			t.Fatal(att)
		}
	}
}

func TestReadCalculatedTimeAndHiddenCells(t *testing.T) {
	var form []remoteControl
	if err := json.Unmarshal([]byte(`[{"control":"Vacation","id":"v","value":{"vacation":{"attendance":{"date_range":{"new_duration":90},"slice_info":{"duration":120}}}}},{"control":"Table","id":"t","value":{"children":[{"list":[{"control":"File","id":"f","hidden":1}]}]}}]`), &form); err != nil {
		t.Fatal(err)
	}
	states := controlState(form)
	if *states["v"].Seconds != 120 || !states["t"].Rows[0]["f"].Hidden {
		t.Fatal(states)
	}
}
