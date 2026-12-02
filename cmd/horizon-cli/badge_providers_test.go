package main

import (
	ar "horizon/foundation/kernel/applicationruntime"
	"horizon/foundation/kernel/capability/contracts"
	"strings"
	"testing"
)

func TestCheckBadgeProviderOrigins(t *testing.T) {
	app := ar.ApplicationV2{ID: "test", Version: "2.0.0", Protocol: &ar.ApplicationV3{
		Providers: []ar.Provider{{ID: "test.badge", Capability: ar.Ref("test.count")}},
		Navigation: []ar.Navigation{
			{PageID: "test.settings"},
			{PageID: "test.list", Badge: &ar.NavigationBadge{Provider: "test.badge"}},
		},
	}}
	items := []item{{Definition: app}}
	for _, tc := range []struct {
		name    string
		origins []contracts.Origin
		wantErr bool
	}{
		{name: "default authenticated origins"},
		{name: "explicit browser and Agent", origins: []contracts.Origin{contracts.OriginHumanUI, contracts.OriginAgent}},
		{name: "browser only", origins: []contracts.Origin{contracts.OriginHumanUI}, wantErr: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			defs := []contracts.Definition{{Name: "test.count", Version: "1.0.0", AllowedOrigins: tc.origins}}
			err := checkBadgeProviderOrigins(items, defs)
			if tc.wantErr {
				if err == nil || !strings.Contains(err.Error(), "test@2.0.0 navigation test.list: badge provider test.badge") || !strings.Contains(err.Error(), "test.count@1.0.0") {
					t.Fatalf("expected a diagnostic identifying the badge and capability, got %v", err)
				}
			} else if err != nil {
				t.Fatal(err)
			}
		})
	}
}
