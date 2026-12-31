package hr

import (
	"slices"
	"testing"

	ar "horizon/foundation/kernel/applicationruntime"
	"horizon/foundation/system/navigation"
)

func TestPersonnelMenuPositions(t *testing.T) {
	var contributor navigation.PositionContributor = Plugin{}
	positions := contributor.MenuPositions()
	used := map[string]bool{}
	for _, app := range []ar.ApplicationV2{runtimeApplicationV140(), RuntimeApplication()} {
		for _, item := range app.Protocol.Navigation {
			key := app.ID + "/" + item.PageID
			pos, ok := positions[key]
			if !ok || pos.Workspace != "applications" || pos.Domain != "hr" || pos.Group == "" || pos.GroupLabel.ZhCN == "" || pos.GroupLabel.En == "" {
				t.Errorf("missing HR menu placement for %s in %s", key, app.Version)
			}
			used[key] = true
		}
	}
	for key := range positions {
		if !used[key] {
			t.Errorf("unknown HR menu key %s", key)
		}
	}
}

func TestPersonnelMenuKeepsPages(t *testing.T) {
	previous, current := runtimeApplicationV140().Protocol, RuntimeApplication().Protocol
	for _, id := range []string{capacityPage, payTypePage, jobPayTypePage, payerPage, payPlanPage, salaryPage,
		performancePage, performanceTemplatePage, reviewsPage, servicePage, selfPage} {
		if !slices.ContainsFunc(previous.Navigation, func(item ar.Navigation) bool { return item.PageID == id }) {
			t.Errorf("missing previous menu entry for %s", id)
		}
		page := slices.IndexFunc(previous.Pages, func(p ar.PageV3) bool { return p.ID == id })
		if page < 0 || !slices.ContainsFunc(current.Pages, func(p ar.PageV3) bool {
			return p.ID == id && p.Route == previous.Pages[page].Route && p.Permission == previous.Pages[page].Permission
		}) {
			t.Errorf("expected %s to keep its route and permission", id)
		}
	}
	var got []string
	for _, item := range current.Navigation {
		got = append(got, item.PageID)
	}
	want := []string{"hr.dashboard", homePage, "hr.staff", temporaryPage, wecomPage, "hr.departure", agreementPage, jobPage, gradePage, reportPage, reminderPage}
	if !slices.Equal(got, want) {
		t.Errorf("HR menu = %v, want %v", got, want)
	}
}
