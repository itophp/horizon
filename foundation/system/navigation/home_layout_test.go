package navigation

import (
	"slices"
	"testing"

	genidentity "horizon/foundation/gen/identity"
	"horizon/foundation/kernel/capability/contracts"
	"horizon/foundation/system/identity"
)

func TestHomeLayoutUsesRecommendationsOnlyBeforeFirstSave(t *testing.T) {
	widgets := []HomeWidget{
		{Key: "optional", Version: "1", Sizes: []string{"half"}, DefaultSize: "half"},
		{Key: "first", Version: "2", Order: 1, Sizes: []string{"half", "full"}, DefaultSize: "full"},
		{Key: "second", Version: "1", Order: 2, Sizes: []string{"half"}, DefaultSize: "half"},
	}
	state := homeState{widgets: widgets, byKey: indexWidgets(widgets)}
	first := HomeSlot{Key: "first", Version: "2", Size: "full"}
	second := HomeSlot{Key: "second", Version: "1", Size: "half"}
	want := []HomeSlot{first, second}
	if got := state.layout(); !slices.Equal(got.Items, want) || !slices.Equal(got.Defaults, want) {
		t.Fatalf("initial layout = %+v", got)
	}
	state.rowVersion = 1
	if got := state.layout(); got.Items == nil || len(got.Items) != 0 || !slices.Equal(got.Defaults, want) {
		t.Fatalf("saved empty layout must remain empty: %+v", got)
	}
	old := HomeSlot{Key: first.Key, Version: "1", Size: "half"}
	hidden := HomeSlot{Key: "hidden", Version: "1", Size: "half"}
	optional := HomeSlot{Key: "optional", Version: "1", Size: "half"}
	state.stored = []HomeSlot{second, hidden, old}
	if got := state.layout(); !slices.Equal(got.Items, []HomeSlot{second}) {
		t.Fatalf("stale version or hidden widget leaked: %+v", got)
	}
	if got, err := state.merge([]HomeSlot{optional}); err != nil || !slices.Equal(got, []HomeSlot{optional, hidden, old}) {
		t.Fatalf("editing an unrelated widget discarded hidden preferences: %v, %v", got, err)
	}
	if got, err := state.merge([]HomeSlot{first, optional}); err != nil || !slices.Equal(got, []HomeSlot{first, hidden, optional}) {
		t.Fatalf("explicit version upgrade retained stale widget: %v, %v", got, err)
	}
}

func TestHomeLayoutRequiresCurrentBrowserIdentity(t *testing.T) {
	for _, d := range []contracts.Definition{homeReadDefinition(), homeSaveDefinition(), homeProposalDefinition(), homeWidgetDefinition()} {
		if d.Authority() != "" || !slices.Equal(d.AllowedOrigins, []contracts.Origin{contracts.OriginHumanUI, contracts.OriginAgent}) ||
			!slices.Contains(d.Tags, contracts.TagSessionRequired) || !slices.Contains(d.Tags, contracts.OrganizationScopedTag) {
			t.Fatalf("%s has unexpected home access policy", d.Name)
		}
	}
	save := homeSaveDefinition()
	for _, field := range []string{"tenantId", "accountId", "identityBindingId", "actingOrganizationId", "portal", "widgets"} {
		if err := save.Input.Validate(contracts.Input{"revision": "r", "items": []any{}, field: "forged"}); err == nil {
			t.Fatalf("accepted forged %s", field)
		}
	}
	if !save.Idempotency.Required {
		t.Fatal("layout save requires idempotency")
	}
	ctx := identity.WithPrincipal(t.Context(), &identity.Principal{TenantID: "a", Account: &genidentity.AccountRecord{ID: 1}})
	m := New(nil)
	if _, err := m.readHome(ctx, nil); contracts.Code(err) != "unauthenticated" {
		t.Fatalf("read accepted a principal without a browser session: %v", err)
	}
	if _, err := m.saveHome(ctx, nil, nil); contracts.Code(err) != "unauthenticated" {
		t.Fatalf("write accepted a principal without a browser session: %v", err)
	}
}
