package navigation

import "horizon/foundation/kernel/capability/contracts"

// Entities lists the menu management objects. Menu items themselves are never
// stored; only their ordering is.
func Entities() []contracts.Entity {
	return []contracts.Entity{menuOrderEntity()}
}
