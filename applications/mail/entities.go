package mail

import "horizon/foundation/kernel/capability/contracts"

// Entities describes the external-mail tables for the schema checker.
func Entities() []contracts.Entity {
	return []contracts.Entity{
		mailboxEntity(),
		mailboxMemberEntity(),
		applicationBindingEntity(),
		applicationUploadEntity(),
		messageReadEntity(),
		credentialEntity(),
		channelEntity(),
		messageEntity(),
		messageRecipientEntity(),
		messageAttachmentEntity(),
		outboundDeliveryEntity(),
		inboxSyncEntity(),
	}
}
