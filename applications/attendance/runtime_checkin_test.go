package attendance_test

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"

	"horizon/applications/attendance"
	"horizon/applications/hr"
	ar "horizon/foundation/kernel/applicationruntime"
	"horizon/foundation/kernel/plugin"
)

func TestLocalRulesReplacePolicyTabAndHaveOnlyOneWriter(t *testing.T) {
	previous := attendance.RuntimeApplication()
	before, err := json.Marshal(previous)
	if err != nil {
		t.Fatal(err)
	}
	if err = (hr.Plugin{}).Register(t.Context(), &plugin.Registrar{}); err != nil {
		t.Fatal(err)
	}
	if err = (attendance.Plugin{}).Register(t.Context(), &plugin.Registrar{}); err != nil {
		t.Fatal(err)
	}
	next := attendance.RuleRuntimeApplication()
	app := ar.Canonical(*next.Protocol)
	if err = ar.ValidateProtocol(app); err != nil {
		t.Fatal(err)
	}
	after, err := json.Marshal(attendance.RuntimeApplication())
	if err != nil {
		t.Fatal(err)
	}
	if previous.Version != "1.1.0" || next.Version != "1.2.1" || app.Version != next.Version || !bytes.Equal(before, after) || bytes.Contains(after, []byte("checkinRules")) {
		t.Fatal("pinned settings must not acquire new routes")
	}
	if len(app.Navigation) != len(previous.Protocol.Navigation) || len(app.Pages) != len(previous.Protocol.Pages)+5 {
		t.Fatal("unexpected top-level menu")
	}
	lists := 0
	for _, provider := range app.Providers {
		switch provider.Capability.Name {
		case "attendance.checkinRule.list":
			lists++
			if provider.ID != "attendance.rules.checkins" || provider.Pagination != "server" {
				t.Fatalf("expected a paged provider in the rules tab, got %s", provider.ID)
			}
		case "attendance.policy.list", "attendance.policy.jobs":
			t.Fatalf("legacy rule provider %s is still mounted", provider.ID)
		case "attendance.wecom.ruleGroups":
			if provider.ID != "attendance.sync.ruleGroups" {
				t.Fatalf("WeCom groups should only be available under data sync, got %s", provider.ID)
			}
		}
	}
	if lists != 1 {
		t.Fatalf("want a single check-in rule list, got %d", lists)
	}
	want := map[string]string{
		"/new": "save", "/:id/edit": "save", "/:id/view": "get",
		"/:id/revisions": "revisions", "/:id/revisions/:revision": "get",
	}
	const prefix = "/attendance/settings/checkin"
	foundSettings := false
	for _, page := range app.Pages {
		if page.ID == "attendance.settings" {
			foundSettings = true
			settings, err := json.Marshal(page)
			if err != nil {
				t.Fatal(err)
			}
			for _, key := range []string{"attendance.rules.checkins", "attendance.rules.holidays", "attendance:tabs.sync", "attendanceEditor:create"} {
				if bytes.Count(settings, []byte(key)) != 1 {
					t.Errorf("expected one %s in settings", key)
				}
			}
			for _, key := range []string{"attendance.policy.", "attendanceEditor:list", "attendance:helpTabs.rules"} {
				if bytes.Contains(settings, []byte(key)) {
					t.Errorf("stale rule control %s in settings", key)
				}
			}
		}
		path, ok := strings.CutPrefix(page.Route, prefix)
		if !ok {
			continue
		}
		grant := want[path]
		if grant == "" || page.Permission != "attendance.checkinRule."+grant {
			t.Fatalf("unexpected route %q or permission %q", path, page.Permission)
		}
		delete(want, path)
		record, err := json.Marshal(page)
		if err != nil {
			t.Fatal(err)
		}
		spec := string(record)
		back := "attendance.settings"
		if path == "/:id/revisions/:revision" {
			back = "attendance.checkinRules.revisions"
		}
		if !strings.Contains(spec, `"target":"`+back+`"`) {
			t.Errorf("%s should return to %s", path, back)
		}
		if strings.Contains(spec, "wecom") || strings.Contains(spec, "attendance.policy.save") {
			t.Fatalf("external write in %s", path)
		}
		count := 0
		if grant == "save" {
			count = 1
		}
		if strings.Count(spec, "attendance.checkinRule.save@") != count {
			t.Fatalf("unexpected writers for %s", path)
		}
		if (grant == "save" || grant == "get") && strings.Count(spec, "attendance-rule-section") != 5 {
			t.Fatalf("incomplete editor for %s", path)
		}
	}
	if !foundSettings || len(want) != 0 {
		t.Fatalf("missing check-in routes %v", want)
	}
}
