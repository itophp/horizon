package mail

import "horizon/foundation/kernel/capability/contracts"

func applicationUploadEntity() contracts.Entity {
	return contracts.Entity{
		Name: "mail_application_upload", Domain: "mail", Table: "mail_application_uploads", Key: "fileId",
		Description: "A private outgoing attachment staged for an application mailbox.",
		Attributes: []contracts.Attribute{
			{Name: "tenantId", Kind: contracts.AttributeSystem, Type: contracts.TypeString, Required: true},
			{Name: "fileId", Kind: contracts.AttributeReference, Type: contracts.TypeReference, Required: true},
			{Name: "mailboxId", Kind: contracts.AttributeReference, Type: contracts.TypeReference, Required: true},
		},
		Relations: []contracts.Relation{
			{Name: "file", Target: "file", Kind: "one", Via: "file_id", Required: true},
			{Name: "mailbox", Target: "mail_mailbox", Kind: "one", Via: "mailbox_id", Required: true},
		},
	}
}
