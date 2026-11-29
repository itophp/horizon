package applicationruntime

import (
	"testing"

	gen "horizon/foundation/gen/identity"
	"horizon/foundation/kernel/capability/contracts"
	"horizon/foundation/system/identity"
)

// permissionPrincipal builds a principal whose grants are capability names.
// The identity service derives the permission points from the given definitions,
// exactly as it does from the deployed registry at startup.
func permissionPrincipal(t *testing.T, account *gen.AccountRecord, tenant string, grants []*gen.PermissionGrant, definitions ...contracts.Definition) *identity.Principal {
	t.Helper()
	service := identity.New(nil, false)
	service.BindCapabilityDefinitions(definitions)
	principal, err := service.NewPrincipal(account, tenant, grants)
	if err != nil {
		t.Fatal(err)
	}
	return principal
}
