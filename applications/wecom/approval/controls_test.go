package approval

import (
	"context"
	"encoding/json"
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
	for _, kind := range []string{"formula", "punch", "shift", "phone"} {
		_, _, err = compilePublication("Form", []publishedField{{Type: "table", Key: "items", Label: "Items", Children: []publishedField{{Type: kind}}}}, nil)
		if issue := c.IssueOf(err); issue == nil || issue.Reason != "approvalControl" || issue.Field != "design.fields[0].children[0]" || issue.Constraint != kind {
			t.Fatal(err)
		}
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
