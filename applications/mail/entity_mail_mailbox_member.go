package mail

import "horizon/foundation/kernel/capability/contracts"

func mailboxMemberEntity() contracts.Entity {
	return contracts.Entity{
		Name: "mail_mailbox_member", Domain: "mail", Table: "mail_mailbox_members", Key: "id",
		Description: "The mailbox actions granted to one account on a tenant-owned mailbox.",
		Attributes: []contracts.Attribute{
			{Name: "id", Kind: contracts.AttributeSystem, Type: contracts.TypeInteger, Required: true},
			{Name: "tenantId", Kind: contracts.AttributeSystem, Type: contracts.TypeString, Required: true},
			{Name: "accountId", Kind: contracts.AttributeReference, Type: contracts.TypeReference, Required: true},
			{Name: "mailboxId", Kind: contracts.AttributeReference, Type: contracts.TypeReference, Required: true},
			{Name: "canRead", Kind: contracts.AttributeBusiness, Type: contracts.TypeBoolean, Required: true},
			{Name: "canSend", Kind: contracts.AttributeBusiness, Type: contracts.TypeBoolean, Required: true},
			{Name: "canDownload", Kind: contracts.AttributeBusiness, Type: contracts.TypeBoolean, Required: true},
			{Name: "canReadSent", Kind: contracts.AttributeBusiness, Type: contracts.TypeBoolean, Required: true},
		},
		Relations: []contracts.Relation{
			{Name: "mailbox", Target: "mail_mailbox", Kind: "one", Via: "mailbox_id", Required: true},
			{Name: "account", Target: "account", Kind: "one", Via: "account_id", Required: true},
		},
	}
}
