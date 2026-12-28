package identityapp

import "horizon/foundation/system/navigation"

func (Plugin) MenuPositions() map[string]navigation.MenuPosition {
	group := navigation.SystemDomain().Group("identity", "组织与权限", "Organization & access", 10, false)
	return map[string]navigation.MenuPosition{
		"accounts/accounts.console":           group,
		"organizations/organizations.console": group,
		"permissions/permissions.console":     group,
	}
}
