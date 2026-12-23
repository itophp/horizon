package approval

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"horizon/applications/approval/port"
	"horizon/applications/wecom/channel"
	c "horizon/foundation/kernel/capability/contracts"
	"reflect"
)

type publishedField = port.Field
type option = port.Option
type publicationBinding = port.Binding

var controls = map[string]string{"single": "Selector", "multi": "Selector", "textarea": "Textarea", "text": "Text", "number": "Number", "money": "Money", "file": "File", "date": "Date", "table": "Table"}

func titleText(value string) []channel.Text { return []channel.Text{{Text: value, Lang: "zh_CN"}} }

func compilePublication(title string, fields []publishedField) (channel.Template, map[string]string, error) {
	ids := map[string]string{}
	counts := map[string]int{}

	var build func([]publishedField, string) ([]channel.Field, error)
	build = func(rows []publishedField, prefix string) ([]channel.Field, error) {
		out := make([]channel.Field, 0, len(rows))

		for _, r := range rows {
			path := prefix + r.Key
			kind := controls[r.Type]
			if kind == "" {
				return nil, c.Invalid("approvalControl", "design.fields", r.Type)
			}
			counts[kind]++
			ids[path] = fmt.Sprintf("%s-%d", kind, counts[kind])
			f := channel.Field{Type: r.Type, ID: ids[path], Title: titleText(r.Label), Required: r.Required, DateType: "day", UnPrint: r.Print != nil && !*r.Print}
			if kind == "Selector" {
				for _, o := range r.Options {
					f.Options = append(f.Options, channel.Option{Key: o.Key, Value: &channel.Text{Text: o.Label, Lang: "zh_CN"}})
				}
			}
			if r.Hint != "" {
				f.Placeholder = titleText(r.Hint)
			}
			if r.Type == "table" {
				var err error
				f.Children, err = build(r.Children, path+".")
				if err != nil {
					return nil, err
				}
			}
			out = append(out, f)
		}
		return out, nil
	}
	controls, err := build(fields, "")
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
	if reuse != "" {
		actual, err := provider.GetTemplate(ctx, reuse)
		if err != nil || !sameControls(tmpl.Content.Controls, actual.Content.Controls) {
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
	actual, err := provider.GetTemplate(ctx, id)
	if err != nil || !sameControls(tmpl.Content.Controls, actual.Content.Controls) {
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
