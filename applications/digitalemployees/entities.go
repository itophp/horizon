package digitalemployees

import "horizon/foundation/kernel/capability/contracts"

// Entities describes digital employee trials, observations and task handling.
func Entities() []contracts.Entity {
	return []contracts.Entity{
		employeeMetadata(),
		dutyMetadata(),
		itemMetadata(),
		recordMetadata(),
		approvalMetadata(),
		receiptMetadata(),
		taskMetadata(),
		postMetadata(),
		runMetadata(),
		draftMetadata(),
	}
}
