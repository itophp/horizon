package hr

import (
	"slices"
	"testing"

	ar "horizon/foundation/kernel/applicationruntime"
)

func TestOnboardingFiltersBelongToCasesTable(t *testing.T) {
	app := RuntimeApplication().Protocol
	workspace := false
	for _, page := range app.Pages {
		if page.Permission != listName {
			continue
		}
		workspace = workspace || page.ID == homePage
		table, bindings := ar.FindAIComponent(page.Root, "cases-table")
		launch, _ := ar.FindAIComponent(page.Root, launchKind)
		if table == nil || table.Props["listFilters"] == false || !slices.ContainsFunc(app.Providers, func(p ar.Provider) bool {
			return p.ID == bindings[table.Data].Provider && p.Capability.Name == listName && len(p.Filters) > 0
		}) {
			t.Errorf("%s: missing the onboarding table filters", page.ID)
			continue
		}
		if launch == nil || launch.Data != table.Data || launch.Props["listFilters"] != false {
			t.Errorf("%s: onboarding actions must read the registration template without a second filter bar", page.ID)
		}
	}
	if !workspace {
		t.Fatal("missing onboarding workspace")
	}
}
