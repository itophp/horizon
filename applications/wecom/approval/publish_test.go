package approval

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"maps"
	"strings"
	"testing"

	"horizon/applications/approval/port"
	"horizon/applications/wecom/channel"
)

func TestSelectorContract(t *testing.T) {
	template, _, err := compilePublication("Leave", []publishedField{{Key: "kind", Label: "Kind", Type: "single", Options: []option{{Key: "a", Label: "Annual"}}}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	controls := template.Content.Controls
	if !strings.Contains(string(controls[0].Config), `"value":{"text":"Annual"`) {
		t.Fatal(string(controls[0].Config))
	}
	remote := append([]channel.Control(nil), controls...)
	remote[0].Config = json.RawMessage(`{"selector":{"type":"single","options":[{"key":"a","value":[{"lang":"zh_CN","text":"Annual"}]}]}}`)
	if !sameControls(controls, remote) {
		t.Fatal("option label lookup")
	}
	remote[0].Config = json.RawMessage(`{"selector":{"type":"single","options":[{"key":"b","value":[{"lang":"zh_CN","text":"Annual"}]}]}}`)
	if sameControls(controls, remote) {
		t.Fatal("changed key accepted")
	}
}

type publicationFailure struct {
	channel.Provider
	createErr, readErr error
	creates, reads     int
}

type updateProvider struct {
	channel.Provider
	form           channel.Template
	updates, reads int
}

func (p *updateProvider) UpdateTemplate(_ context.Context, id string, form channel.Template) error {
	p.updates++
	if id != "existing" {
		return channel.ErrRejected
	}
	p.form = form
	return nil
}

func (p *updateProvider) GetTemplate(_ context.Context, id string) (channel.Template, error) {
	p.reads++
	if id != "existing" {
		return channel.Template{}, channel.ErrUnavailable
	}
	// The update was acknowledged, but this is still the old field label.
	stale := append([]channel.Control(nil), p.form.Content.Controls...)
	stale[0].Property.Title = titleText("补卡日期")
	out := p.form
	out.Content.Controls = stale
	return out, nil
}

func TestUpdateRequiresFreshReadback(t *testing.T) {
	provider := &updateProvider{}
	conn := connection{Provider: provider}
	existing := &port.ExistingForm{ExternalTemplateID: "existing", Update: true, FieldIDs: map[string]string{"time": "Date-1"}}
	p, err := conn.Compile("补卡申请", []port.Field{{Key: "time", Label: "补卡时间", Type: "date", Required: true}}, existing)
	if err != nil {
		t.Fatal(err)
	}
	b := p.Publish(t.Context(), []int64{1})
	if provider.updates != 1 || provider.reads != 1 || b.Status != "unknown" || b.ExternalTemplateID != "existing" || b.FieldIDs != nil {
		t.Fatalf("stale readback after update: %+v", b)
	}
}

func TestChangedFormRetainsControlIDs(t *testing.T) {
	previous := map[string]string{"deleted": "Text-1", "reason": "Text-2", "rows": "Table-1", "rows.note": "Text-3", "when": "Text-4"}
	fields := []publishedField{
		{Key: "new", Label: "说明", Type: "text"},
		{Key: "rows", Label: "明细", Type: "table", Children: []publishedField{{Key: "note", Label: "备注", Type: "text"}}},
		{Key: "when", Label: "补卡时间", Type: "datetime"},
		{Key: "reason", Label: "补卡原因", Type: "text"},
	}
	form, ids, err := compilePublication("补卡申请", fields, previous)
	if err != nil {
		t.Fatal(err)
	}
	if len(ids) != 5 || ids["reason"] != "Text-2" || ids["new"] != "Text-5" || ids["rows"] != "Table-1" || ids["rows.note"] != "Text-3" || ids["when"] != "Date-1" {
		t.Fatalf("invalid field mapping: %v", ids)
	}
	if !sameControls(form.Content.Controls, form.Content.Controls) {
		t.Fatal("nested controls do not match")
	}
	_, reused, err := compilePublication("补卡申请", fields, ids)
	if err != nil || !maps.Equal(reused, ids) {
		t.Fatal("reusing the updated form renumbered its controls", err)
	}
}

func (p *publicationFailure) CreateTemplate(context.Context, channel.Template) (string, error) {
	p.creates++
	if p.createErr != nil {
		return "", p.createErr
	}
	return "created-template", nil
}

func (p *publicationFailure) GetTemplate(context.Context, string) (channel.Template, error) {
	p.reads++
	return channel.Template{}, p.readErr
}

func TestPublicationErrorStages(t *testing.T) {
	apiFailure := func(kind error, code int, token bool) error {
		return fmt.Errorf("https://example.invalid/?access_token=private-value: %w", &channel.APIError{Kind: kind, Code: code, TokenRequest: token})
	}
	for _, tc := range []struct {
		name, reuse               string
		createErr, readErr        error
		status, reason, id, stage string
		code, creates, reads      int
	}{
		{"token before create", "", apiFailure(channel.ErrRejected, 60020, true), nil, "failed", "rejected", "", "getToken", 60020, 1, 0},
		{"create", "", apiFailure(channel.ErrRejected, 301055, false), nil, "failed", "rejected", "", "createTemplate", 301055, 1, 0},
		{"read after create", "", nil, apiFailure(channel.ErrRateLimited, 45009, false), "unknown", "unknown", "created-template", "getTemplate", 45009, 1, 1},
		{"token before read", "", nil, apiFailure(channel.ErrCredentials, 40001, true), "unknown", "unknown", "created-template", "getToken", 40001, 1, 1},
		{"reuse", "existing-template", nil, apiFailure(channel.ErrRejected, 48002, false), "failed", "unavailable", "", "getTemplate", 48002, 0, 1},
		{"ambiguous write", "", channel.ErrUnknown, nil, "unknown", "unknown", "", "", 0, 1, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var logs bytes.Buffer
			previous := slog.Default()
			slog.SetDefault(slog.New(slog.NewJSONHandler(&logs, nil)))
			t.Cleanup(func() { slog.SetDefault(previous) })
			p := &publicationFailure{createErr: tc.createErr, readErr: tc.readErr}
			var existing *port.ExistingForm
			if tc.reuse != "" {
				existing = &port.ExistingForm{ExternalTemplateID: tc.reuse}
			}
			b := sendPublication(t.Context(), p, channel.Template{}, nil, []int64{1}, existing)
			if b.Status != tc.status || b.Reason != tc.reason || b.ExternalTemplateID != tc.id || p.creates != tc.creates || p.reads != tc.reads {
				t.Fatalf("outcome %s/%s, creates=%d reads=%d", b.Status, b.Reason, p.creates, p.reads)
			}
			if tc.stage == "" {
				if b.ChannelError != nil || logs.Len() != 0 {
					t.Fatal("unexpected API error for an ambiguous write")
				}
				return
			}
			if b.ChannelError == nil || b.ChannelError.Stage != tc.stage || b.ChannelError.Code != tc.code {
				t.Fatalf("incorrect channel error: %+v", b.ChannelError)
			}
			var entry map[string]any
			if json.Unmarshal(logs.Bytes(), &entry) != nil || entry["level"] != "WARN" || entry["stage"] != tc.stage || entry["errcode"] != float64(tc.code) {
				t.Fatal("expected one warning with stage and numeric code")
			}
			for key := range entry {
				switch key {
				case "time", "level", "msg", "stage", "errcode":
				default:
					t.Fatalf("unexpected log field %q", key)
				}
			}
			for _, private := range []string{"https://", "access_token", "private-value", "created-template", "existing-template"} {
				if strings.Contains(logs.String(), private) {
					t.Fatal("sensitive publication details leaked")
				}
			}
		})
	}
}
