package attendance_test

import (
	"encoding/json"
	"strings"
	"testing"

	"horizon/applications/attendance"
	"horizon/applications/hr"
	ar "horizon/foundation/kernel/applicationruntime"
	"horizon/foundation/kernel/plugin"
)

func TestAttendanceRuntimeMenus(t *testing.T) {
	// The HR dependency registers the shared workforce month picker in deployment.
	if err := (hr.Plugin{}).Register(t.Context(), &plugin.Registrar{}); err != nil {
		t.Fatal(err)
	}
	legacy, current := attendance.LegacyRuntimeApplication(), attendance.RuntimeApplication()
	if legacy.Version != "1.0.0" || current.Version != "1.1.0" || len(legacy.Protocol.Pages) != 13 {
		t.Fatal("expected the fixed installation and the new attendance release")
	}
	if err := ar.ValidateProtocol(ar.Canonical(*legacy.Protocol)); err != nil {
		t.Fatalf("pinned attendance protocol: %v", err)
	}
	app := ar.Canonical(*current.Protocol)
	if err := ar.ValidateProtocol(app); err != nil {
		t.Fatal(err)
	}
	wants := []struct{ page, permission, first, second string }{
		{"attendance.self", ar.AuthenticatedPermission, "calendar", "report"},
		{"attendance.workbench", "attendance.workbench.open", "staff", "review"},
		{"attendance.settings", "attendance.settings.open", "rules", "sync"},
	}
	if len(app.Pages) != len(wants) || len(app.Navigation) != len(wants) {
		t.Fatalf("pages: %d, navigation: %d", len(app.Pages), len(app.Navigation))
	}
	for i, w := range wants {
		page := app.Pages[i]
		if page.ID != w.page || page.Permission != w.permission || app.Navigation[i].PageID != page.ID {
			t.Fatalf("unexpected page %s (%s)", page.ID, page.Permission)
		}
		tabs := page.Root.Layout.Children[1].Layout.Children[0].Component
		if tabs.Kind != "layout-tabs" || len(tabs.Content.Children) != 2 {
			t.Fatalf("%s has invalid tabs", w.page)
		}
		for j, id := range []string{w.first, w.second} {
			panel := tabs.Content.Children[j].Layout.Children[0].Component
			if panel.Kind != "layout-tab-panel" || panel.Props["tab"] != id {
				t.Fatalf("%s missing %s", w.page, id)
			}
		}
		for _, d := range page.Root.Layout.Data {
			if d.Provider != "" && (d.EnabledWhen == nil || !strings.HasPrefix(d.ID, "_")) {
				t.Errorf("%s: unscoped data %s", w.page, d.ID)
			}
		}
	}
	raw, err := json.Marshal(app)
	if err != nil {
		t.Fatal(err)
	}
	for _, blocked := range []string{"attendance.request.", "attendance.coverage.", "attendance.hourly.confirm", "attendance.monthly.confirm", "attendance.device.", "attendance.period.", "attendance.calendar.list", "attendance.calendar.save", "/requests", "/batches/", "previewId", "signature"} {
		if strings.Contains(string(raw), blocked) {
			t.Errorf("unexpected old surface %s", blocked)
		}
	}
	for _, want := range []string{"attendance.day.mine", "attendance.day.list", "attendance.report.confirm", "attendance.leave.shorten", "attendance.feedback.reply", "attendance.hrm.sync", "attendance.wecom.sync", "attendance.wecom.ruleSync", "attendance.policy.save", "attendance.policy.disable", "attendance.calendar.entries", "attendance.calendar.revise"} {
		if !strings.Contains(string(raw), want) {
			t.Errorf("missing %s", want)
		}
	}
}
