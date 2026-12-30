package navigation

import (
	"slices"
	"testing"

	genidentity "horizon/foundation/gen/identity"
	"horizon/foundation/kernel/capability/contracts"
	"horizon/foundation/system/identity"
)

func TestMenuShortcutsUseVisibleRecommendationsAndCatalogOrder(t *testing.T) {
	items := []MenuItem{
		{Key: "a"}, {Key: "b", Position: &MenuPosition{Recommended: true}}, {Key: "c"}, {Key: "d"},
		{Key: "e"}, {Key: "a"}, {Key: "f"}, {Key: "g"}, {Key: "h"}, {Key: "i", Position: &MenuPosition{Recommended: true}},
	}
	m := New(nil)
	for _, tc := range []struct {
		items []MenuItem
		want  []string
	}{
		{nil, []string{}},
		{items[:3], []string{"b", "a", "c"}},
		{items, []string{"b", "i", "a", "c", "d", "e", "f", "g"}},
	} {
		got, err := m.shortcuts(t.Context(), nil, tc.items)
		if err != nil || got == nil || !slices.Equal(got, tc.want) {
			t.Fatalf("shortcuts = %v, want %v, err = %v", got, tc.want, err)
		}
	}
}

func TestMenuVisitOnlyAcceptsSignedInBrowserAndKey(t *testing.T) {
	d := menuVisitDefinition()
	if d.Authority() != "" || !slices.Equal(d.AllowedOrigins, []contracts.Origin{contracts.OriginHumanUI, contracts.OriginAgent}) ||
		!slices.Contains(d.Tags, contracts.TagSessionRequired) || !d.Idempotency.Required {
		t.Fatalf("unexpected browser activation policy: %+v", d)
	}
	for _, field := range []string{"tenantId", "accountId", "identityBindingId", "portal", "route", "count"} {
		if err := d.Input.Validate(contracts.Input{"key": "sample/list", field: "forged"}); err == nil {
			t.Fatalf("browser could provide %s", field)
		}
	}
	p := &identity.Principal{TenantID: "a", Account: &genidentity.AccountRecord{ID: 1}}
	if _, err := New(nil).visitMenu(identity.WithPrincipal(t.Context(), p), nil, contracts.Input{"key": "sample/list"}); contracts.Code(err) != "unauthenticated" {
		t.Fatalf("accepted a principal without a browser session: %v", err)
	}
}
