package digitalemployees

import "horizon/foundation/kernel/capability/contracts"

// Entities describes digital employee posts, executions and drafts.
func Entities() []contracts.Entity {
	return []contracts.Entity{
		postMetadata(),
		runMetadata(),
		draftMetadata(),
	}
}
