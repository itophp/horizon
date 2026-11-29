package applicationruntime

import (
	"testing"

	gen "horizon/foundation/gen/identity"
	ar "horizon/foundation/kernel/applicationruntime"
	"horizon/foundation/kernel/capability/contracts"
)

func TestSettingsDefinitionRequiresBothPermanentGrants(t *testing.T) {
	app := ar.ApplicationV2{ID: "system-settings", Source: "builtin:system-settings", Permission: ar.AuthenticatedPermission}
	module := &Module{Applications: []ar.ApplicationV2{app}}
	for _, tc := range []struct {
		permissions []string
		want        bool
	}{
		{nil, false},
		{[]string{"application.runtime.definition.list"}, false},
		{[]string{"settings.workspace.read"}, false},
		{[]string{"application.runtime.definition.list", "settings.workspace.read"}, true},
	} {
		var grants []*gen.PermissionGrant
		for _, permission := range tc.permissions {
			grants = append(grants, &gen.PermissionGrant{Permission: permission, Effect: "allow", Scope: "ALL"})
		}
		p := permissionPrincipal(t, &gen.AccountRecord{ID: 1}, "tenant", grants,
			contracts.Definition{Name: "application.runtime.definition.list", Version: "1.0.0", Permission: "application.runtime.installation.list"},
			contracts.Definition{Name: "application.runtime.definition.publish", Version: "1.0.0", Permission: "application.runtime.definition.publish"},
			contracts.Definition{Name: "settings.workspace.read", Version: "1.0.0", Permission: "settings.workspace.read"})
		if got := module.canManageSettingsDefinition(p, app, "application.runtime.definition.list"); got != tc.want {
			t.Errorf("grants %v: want authorization %t, got %t", tc.permissions, tc.want, got)
		}
		if module.canManageSettingsDefinition(p, app, "application.runtime.definition.publish") {
			t.Errorf("grants %v must not authorize publishing", tc.permissions)
		}
	}
}
