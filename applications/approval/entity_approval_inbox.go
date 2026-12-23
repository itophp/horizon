package approval

import "horizon/foundation/kernel/capability/contracts"

func inboxEntity() contracts.Entity {
	return contracts.Entity{Name: "approval_inbox", Domain: "approval", Table: "approval_inbox", Key: "id", Description: "Verified channel event pending synchronization.",
		Attributes: []contracts.Attribute{
			{Name: "id", Kind: contracts.AttributeSystem, Type: contracts.TypeInteger, Required: true},
			{Name: "tenantId", Kind: contracts.AttributeSystem, Type: contracts.TypeString, Required: true},
			{Name: "connectionKey", Kind: contracts.AttributeSystem, Type: contracts.TypeString, Required: true},
			{Name: "eventKey", Kind: contracts.AttributeSystem, Type: contracts.TypeString, Required: true},
			{Name: "payload", Kind: contracts.AttributeSystem, Type: contracts.TypeJSON, Required: true, Shape: "object", Sensitive: true},
			{Name: "processedAt", Kind: contracts.AttributeSystem, Type: contracts.TypeTimestamp, Nullable: true},
			{Name: "createdAt", Kind: contracts.AttributeSystem, Type: contracts.TypeTimestamp, Required: true},
		},
	}
}
