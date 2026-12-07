package deployment

import (
	"testing"

	ar "horizon/foundation/kernel/applicationruntime"
	"horizon/foundation/runtime/app"
)

func TestDeploymentRequiresCurrentLayoutOnlyForNewSpatialComposition(t *testing.T) {
	var previous ar.ApplicationV2
	for _, source := range app.RuntimeContributions(Register(nil)) {
		if source.ID == "example-playground" && source.PluginVersion == "1.0.2" {
			previous = source
			break
		}
	}
	if previous.Protocol == nil {
		t.Fatal("missing retained example package")
	}
	next := ar.Canonical(previous)
	next.PluginVersion = "1.0.3"
	next.Protocol.Pages[0].TitleKey = "updated.label"
	if err := ValidatePageLayouts([]ar.ApplicationV2{next}); err != nil {
		t.Fatalf("unchanged layout in a new release: %v", err)
	}
	next.Protocol.Pages[0].Root.Layout.Props.Gap = "14px"
	if err := ValidatePageLayouts([]ar.ApplicationV2{next}); err == nil {
		t.Fatal("changed legacy layout accepted without opting in")
	}
	newApp := ar.Canonical(previous)
	newApp.ID = "new-application"
	if err := ValidatePageLayouts([]ar.ApplicationV2{newApp}); err == nil {
		t.Fatal("a new application inherited a historical exemption")
	}
	reusedVersion := ar.Canonical(next)
	reusedVersion.PluginVersion = previous.PluginVersion
	if err := ValidatePageLayouts([]ar.ApplicationV2{reusedVersion}); err == nil {
		t.Fatal("a retained release replaced its layout")
	}
	upgraded := ar.Canonical(previous)
	upgraded.PluginVersion = "1.1.0"
	upgraded.Protocol.Pages[0].LayoutVersion = ar.CurrentLayoutVersion
	downgrade := ar.Canonical(previous)
	downgrade.PluginVersion = "1.2.0"
	if err := ValidatePageLayouts([]ar.ApplicationV2{downgrade, upgraded}); err == nil {
		t.Fatal("a later release downgraded a strict page to the historical grammar")
	}
}
