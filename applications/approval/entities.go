package approval

import "horizon/foundation/kernel/capability/contracts"

func Entities() []contracts.Entity {
	return []contracts.Entity{templateEntity(),
		templateVersionEntity(),
		publicationEntity(),
		draftEntity(),
		previewEntity(),
		instanceEntity(),
		submissionEntity(),
		attachmentEntity(),
		uploadFieldEntity(),
		inboxEntity()}
}
