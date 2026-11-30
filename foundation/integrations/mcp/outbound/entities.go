package outbound

import "horizon/foundation/kernel/capability/contracts"

func Entities() []contracts.Entity {
	return []contracts.Entity{connectionEntity(), revisionEntity(), grantEntity()}
}
