package identityapp

import (
	"testing"

	ar "horizon/foundation/kernel/applicationruntime"
)

func TestIdentityConsolesDoNotExposeWecomReview(t *testing.T) {
	for _, app := range []*ar.ApplicationV3{AccountsRuntimeApplication().Protocol, OrganizationsRuntimeApplication().Protocol} {
		heading := app.Pages[0].Root.Layout.Children[0].Layout.Children[0].Component
		actions, _ := heading.Props["actions"].([]map[string]any)
		for _, action := range actions {
			if action["labelKey"] == "wecom:sync" || action["permission"] == readSnapshot {
				t.Errorf("unexpected WeCom sync link on %s", app.ID)
			}
		}
		for _, page := range app.Pages {
			if page.Route == "/accounts/wecom" || page.Permission == readSnapshot {
				t.Errorf("unexpected WeCom review page on %s", app.ID)
			}
		}
		for _, provider := range app.Providers {
			if provider.Capability.Name == readSnapshot {
				t.Errorf("unexpected WeCom snapshot provider on %s", app.ID)
			}
		}
	}
}
