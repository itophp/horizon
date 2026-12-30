package hr

import (
	"slices"
	"testing"

	ar "horizon/foundation/kernel/applicationruntime"
)

func TestWecomReviewEntryPoints(t *testing.T) {
	app := RuntimeApplication().Protocol
	if !slices.ContainsFunc(app.Navigation, func(item ar.Navigation) bool {
		return item.PageID == "hr.wecom" && item.LabelKey == "wecom:sync"
	}) || (Plugin{}).MenuPositions()["hr/hr.wecom"].Group != "people" {
		t.Fatal("missing WeCom sync in employee management")
	}
	findPage := func(id string) ar.PageV3 {
		t.Helper()
		for _, p := range app.Pages {
			if p.ID == id {
				return p
			}
		}
		t.Fatalf("missing page %s", id)
		return ar.PageV3{}
	}
	review := findPage("hr.wecom")
	if review.Route != "/hr/wecom" || review.Permission != "identity.wecomSync.read" {
		t.Fatal("missing HR review route or snapshot authority")
	}
	if !slices.ContainsFunc(app.Providers, func(provider ar.Provider) bool {
		return provider.ID == review.Root.Layout.Data[0].Provider && provider.Capability == ar.Ref("identity.wecomSync.read")
	}) {
		t.Fatal("missing snapshot provider")
	}

	commands := findPage("hr.staff").Root.Layout.Children[0].Layout.Children[1].Layout.Children
	if !slices.ContainsFunc(commands, func(node ar.Node) bool {
		button := node.Layout.Children[0].Component
		action, _ := button.Props["action"].(object)
		return action["permission"] == review.Permission && action["labelKey"] == review.TitleKey &&
			slices.ContainsFunc(button.Events, func(e ar.EventBinding) bool {
				return e.Action == "navigate" && e.Target == review.ID
			})
	}) {
		t.Fatal("missing authorized roster link to WeCom review")
	}
	heading := review.Root.Layout.Children[0].Layout.Children[0].Component
	if !slices.ContainsFunc(heading.Props["actions"].([]object), func(action object) bool {
		return action["href"] == "/hr/staff" && action["permission"] == rosterName
	}) {
		t.Fatal("missing authorized return to staff roster")
	}
	pull, confirm := false, false
	for _, ref := range ar.ProtocolPageCapabilityRefs(review) {
		switch ref.Name {
		case "identity.wecomSync.pull":
			pull = ref.Version == "1.0.0"
		case "identity.wecomSync.import":
			confirm = ref.Version == "1.0.0"
		case "identity.wecomSync.read":
		default:
			t.Fatalf("unexpected action in review page: %s", ref.Name)
		}
	}
	if !pull || !confirm {
		t.Fatal("missing separate sync or import action")
	}
}
