package mail

import "horizon/foundation/kernel/capability/contracts"

func applicationBindingEntity() contracts.Entity {
	return contracts.Entity{
		Name: "mail_application_binding", Domain: "mail", Table: "mail_application_bindings", Key: "id",
		Description: "Current mailbox selected by a trusted application for one purpose.",
		Attributes: []contracts.Attribute{
			{Name: "id", Kind: contracts.AttributeSystem, Type: contracts.TypeInteger, Required: true},
			{Name: "tenantId", Kind: contracts.AttributeSystem, Type: contracts.TypeString, Required: true},
			{Name: "ownerInstallation", Kind: contracts.AttributeSystem, Type: contracts.TypeString, Required: true},
			{Name: "purpose", Kind: contracts.AttributeBusiness, Type: contracts.TypeString, Required: true},
			{Name: "mailboxId", Kind: contracts.AttributeReference, Type: contracts.TypeReference, Required: true},
		},
		Relations: []contracts.Relation{{Name: "mailbox", Target: "mail_mailbox", Kind: "one", Via: "mailbox_id", Required: true}},
	}
}
