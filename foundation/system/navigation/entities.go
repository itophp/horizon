package navigation

import "horizon/foundation/kernel/capability/contracts"

// Entities lists persisted navigation settings and personal usage counters.
func Entities() []contracts.Entity {
	return []contracts.Entity{menuOrderEntity(), menuPlacementEntity(), menuVisitEntity(), homeLayoutEntity()}
}
