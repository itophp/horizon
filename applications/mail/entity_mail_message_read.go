package mail

import "horizon/foundation/kernel/capability/contracts"

func messageReadEntity() contracts.Entity {
	return contracts.Entity{
		Name: "mail_message_read", Domain: "mail", Table: "mail_message_reads", Key: "id",
		Description: "A single reader's local read receipt for one shared message.",
		Attributes: []contracts.Attribute{
			{Name: "id", Kind: contracts.AttributeSystem, Type: contracts.TypeInteger, Required: true},
			{Name: "tenantId", Kind: contracts.AttributeSystem, Type: contracts.TypeString, Required: true},
			{Name: "accountId", Kind: contracts.AttributeReference, Type: contracts.TypeReference, Required: true},
			{Name: "messageId", Kind: contracts.AttributeReference, Type: contracts.TypeReference, Required: true},
			{Name: "readAt", Kind: contracts.AttributeSystem, Type: contracts.TypeTimestamp, Required: true},
		},
		Relations: []contracts.Relation{
			{Name: "message", Target: "mail_message", Kind: "one", Via: "message_id", Required: true},
			{Name: "account", Target: "account", Kind: "one", Via: "account_id", Required: true},
		},
	}
}
