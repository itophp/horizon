package identityapp

import (
	"testing"

	ar "horizon/foundation/kernel/applicationruntime"
)

func TestWecomSyncReviewEntryPoints(t *testing.T) {
	accounts := AccountsRuntimeApplication().Protocol
	organizations := OrganizationsRuntimeApplication().Protocol
	for app, tab := range map[*ar.ApplicationV3]string{accounts: "members", organizations: "departments"} {
		heading := app.Pages[0].Root.Layout.Children[0].Layout.Children[0].Component
		found := false
		for _, action := range heading.Props["actions"].([]map[string]any) {
			if action["href"] == reviewRoute+"?tab="+tab && action["permission"] == readSnapshot {
				found = true
			}
		}
		if !found {
			t.Fatal("missing review entry", app.ID)
		}
	}
	for _, page := range accounts.Pages {
		if page.Route != reviewRoute {
			continue
		}
		if page.Permission != readSnapshot {
			t.Fatal("missing read authority")
		}
		pull, confirm := false, false
		for _, ref := range ar.ProtocolPageCapabilityRefs(page) {
			switch ref.Name {
			case pullSnapshot:
				pull = ref.Version == "1.0.0"
			case importSnapshot:
				confirm = ref.Version == "1.0.0"
			case readSnapshot:
			default:
				t.Fatalf("unexpected action in review page: %s", ref.Name)
			}
		}
		if !pull || !confirm {
			t.Fatal("missing separate sync or import action")
		}
		return
	}
	t.Fatal("missing WeCom review page")
}
