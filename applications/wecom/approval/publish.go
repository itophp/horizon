package approval

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"horizon/applications/approval/port"
	"horizon/applications/wecom/channel"
	c "horizon/foundation/kernel/capability/contracts"
	"net/url"
	"reflect"
	"strconv"
	"strings"
	"unicode/utf8"
)

type publishedField = port.Field
type option = port.Option
type publicationBinding = port.Binding

var controls = map[string]string{
	"single": "Selector", "multi": "Selector", "textarea": "Textarea", "text": "Text", "number": "Number", "money": "Money", "file": "File", "image": "File", "date": "Date", "datetime": "Date", "table": "Table",
	"member": "Contact", "department": "Contact", "duration": "DateRange", "tips": "Tips", "location": "Location", "related": "RelatedApproval", "bank": "BankAccount",
	"vacation": "Vacation", "business_trip": "Attendance", "out": "Attendance", "overtime": "Attendance",
}
var attendanceTypes = map[string]int{"vacation": 1, "business_trip": 3, "out": 4, "overtime": 5}

func titleText(value string) []channel.Text { return []channel.Text{{Text: value, Lang: "zh_CN"}} }

func compilePublication(title string, fields []publishedField) (channel.Template, map[string]string, error) {
	if utf8.RuneCountInString(title) > 40 {
		return channel.Template{}, nil, c.Invalid("maxLength", "design.title", "40")
	}
	labels := map[string]bool{}
	attendance := false
	ids := map[string]string{}
	counts := map[string]int{}

	var build func([]publishedField, string, string) ([]channel.Field, error)
	build = func(rows []publishedField, prefix, source string) ([]channel.Field, error) {
		out := make([]channel.Field, 0, len(rows))

		for i, r := range rows {
			path := prefix + r.Key
			field := fmt.Sprintf("%s[%d]", source, i)
			kind := controls[r.Type]
			if kind == "" {
				return nil, c.Invalid("approvalControl", field, r.Type)
			}
			if labels[r.Label] || utf8.RuneCountInString(r.Label) > 40 {
				return nil, c.Invalid("approvalLabel", field+".label", "40")
			}
			labels[r.Label] = true
			if r.Type != "tips" && utf8.RuneCountInString(r.Hint) > 80 {
				return nil, c.Invalid("maxLength", field+".hint", "80")
			}
			if kind == "Attendance" || kind == "Vacation" {
				if attendance || prefix != "" || !r.Required || r.Print != nil && !*r.Print || r.Hint != "" || kind == "Attendance" && r.Label != map[string]string{"business_trip": "出差", "out": "外出", "overtime": "加班"}[r.Type] {
					return nil, c.Invalid("approvalAttendance", field, r.Type)
				}
				attendance = true
			}
			if kind == "Location" && r.Distance != 100 && r.Distance != 200 && r.Distance != 300 {
				return nil, c.Invalid("approvalDistance", field, "")
			}
			if (kind == "DateRange" || kind == "Attendance") && (r.Unit != "hour" && r.Unit != "day" || r.PerDaySeconds < 1 || r.PerDaySeconds > 86400) {
				return nil, c.Invalid("approvalPeriod", field, "")
			}
			if kind == "Tips" {
				u, err := url.Parse(r.LinkURL)
				if r.Required || strings.TrimSpace(r.Hint+r.LinkTitle) == "" || utf8.RuneCountInString(r.Hint+r.LinkTitle) > 800 || utf8.RuneCountInString(r.LinkURL) > 600 || (r.LinkURL == "") != (r.LinkTitle == "") || r.LinkURL != "" && (err != nil || u.Host == "" || u.Scheme != "https" && u.Scheme != "http") {
					return nil, c.Invalid("approvalTips", field, "")
				}
			}
			counts[kind]++
			ids[path] = fmt.Sprintf("%s-%d", kind, counts[kind])
			f := channel.Field{Type: r.Type, ID: ids[path], Title: titleText(r.Label), Required: r.Required, DateType: "day", Multiple: r.Multiple, Distance: r.Distance, Workdays: r.Workdays, PerDaySeconds: r.PerDaySeconds, Attendance: attendanceTypes[r.Type], UnPrint: r.Print != nil && !*r.Print}
			if kind == "Selector" {
				for _, o := range r.Options {
					f.Options = append(f.Options, channel.Option{Key: o.Key, Value: &channel.Text{Text: o.Label, Lang: "zh_CN"}})
				}
			}
			if r.Type == "datetime" || r.Unit == "hour" && (kind == "DateRange" || kind == "Attendance") {
				f.DateType = "hour"
			}
			if kind == "Tips" {
				f.Tip = r.Hint
				f.LinkTitle = r.LinkTitle
				f.LinkURL = r.LinkURL
			} else if r.Hint != "" {
				f.Placeholder = titleText(r.Hint)
			}
			if r.Type == "table" {
				var err error
				f.Children, err = build(r.Children, path+".", field+".children")
				if err != nil {
					return nil, err
				}
			}
			out = append(out, f)
		}
		return out, nil
	}
	controls, err := build(fields, "", "design.fields")
	if err != nil {
		return channel.Template{}, nil, err
	}
	template, err := channel.NewTemplate(titleText(title), controls)
	if err != nil {
		return channel.Template{}, nil, c.Invalid("approvalField", "design.fields", "")
	}
	return template, ids, nil
}

// A successful create without a readable binding must never trigger another create.
func sendPublication(ctx context.Context, provider channel.Provider, tmpl channel.Template, ids map[string]string, orgs []int64, reuse string) publicationBinding {
	b := publicationBinding{OrganizationIDs: orgs, Status: "unknown", Reason: "unknown"}
	verify := func(id string) bool {
		actual, err := provider.GetTemplate(ctx, id)
		if err != nil || !sameControls(tmpl.Content.Controls, actual.Content.Controls) {
			return false
		}
		for _, ctrl := range actual.Content.Controls {
			if ctrl.Property.Type != "Vacation" {
				continue
			}
			var config struct {
				List channel.VacationList `json:"vacation_list"`
			}
			if len(ctrl.Config) > 0 && json.Unmarshal(ctrl.Config, &config) != nil {
				return false
			}
			list := config.List.Item
			if len(list) == 0 && actual.Vacations != nil {
				list = actual.Vacations.Item
			}
			for _, o := range list {
				for _, name := range o.Name {
					if name.Lang == "zh_CN" && name.Text != "" && o.ID > 0 {
						b.Vacations = append(b.Vacations, option{Key: strconv.FormatInt(o.ID, 10), Label: name.Text})
						break
					}
				}
			}
			if len(b.Vacations) == 0 {
				return false
			}
		}
		return true
	}
	if reuse != "" {
		if !verify(reuse) {
			b.Status = "failed"
			b.Reason = "unavailable"
			return b
		}
		b.ExternalTemplateID = reuse
		b.Status = "active"
		b.Reason = ""
		b.FieldIDs = ids
		return b
	}
	id, err := provider.CreateTemplate(ctx, tmpl)
	if err != nil {
		switch {
		case errors.Is(err, channel.ErrRejected):
			b.Reason = "rejected"
		case errors.Is(err, channel.ErrCredentials):
			b.Reason = "credentials"
		case errors.Is(err, channel.ErrRateLimited):
			b.Reason = "rate_limited"
		case errors.Is(err, channel.ErrUnavailable):
			b.Reason = "unavailable"
		default:
			return b
		}
		b.Status = "failed"
		return b
	}
	if id == "" {
		return b
	}
	b.ExternalTemplateID = id
	if !verify(id) {
		return b
	}
	b.Status = "active"
	b.Reason = ""
	b.FieldIDs = ids
	return b
}
func sameControls(want, got []channel.Control) bool {
	if len(want) != len(got) {
		return false
	}
	byID := map[string]channel.Control{}
	for _, g := range got {
		byID[g.Property.ID] = g
	}
	for _, field := range want {
		g, ok := byID[field.Property.ID]
		if !ok || g.Property.Type != field.Property.Type || g.Property.Required != field.Property.Required {
			return false
		}
		delete(byID, field.Property.ID)
		if field.Property.Type != "Selector" && field.Property.Type != "Table" && field.Property.Type != "Vacation" && len(field.Config) > 2 {
			var wantConfig, gotConfig map[string]any
			if json.Unmarshal(field.Config, &wantConfig) != nil || json.Unmarshal(g.Config, &gotConfig) != nil || !matchesConfig(wantConfig, gotConfig) {
				return false
			}
		}
		if field.Property.Type == "Selector" {
			var expected, actual struct{ Selector channel.Selector }
			if json.Unmarshal(field.Config, &expected) != nil || json.Unmarshal(g.Config, &actual) != nil || !reflect.DeepEqual(expected, actual) {
				return false
			}
		}
		if field.Property.Type == "Table" {
			var a, b struct {
				Table struct{ Children []channel.Control }
			}
			if json.Unmarshal(field.Config, &a) != nil || json.Unmarshal(g.Config, &b) != nil || !sameControls(a.Table.Children, b.Table.Children) {
				return false
			}
		}
	}
	return true
}

// Template detail can add metadata, and only reports precision for attendance.
func matchesConfig(want, got map[string]any) bool {
	for key, value := range want {
		actual, ok := got[key]
		if !ok && (key == "official_holiday" || key == "perday_duration") {
			continue
		}
		if nested, ok := value.(map[string]any); ok {
			m, ok := actual.(map[string]any)
			if !ok || !matchesConfig(nested, m) {
				return false
			}
		} else if !reflect.DeepEqual(actual, value) {
			return false
		}
	}
	return true
}
