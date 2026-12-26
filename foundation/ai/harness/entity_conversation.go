package harness

import "horizon/foundation/kernel/capability/contracts"

func Entities() []contracts.Entity {
	return []contracts.Entity{{
		Name: "ai_conversation", Domain: "ai", Table: "ai_conversations", Key: "id",
		Description: "An account's conversation title, archive and deletion state in the AI workbench.",
		Attributes: []contracts.Attribute{
			{Name: "id", Kind: contracts.AttributeSystem, Type: contracts.TypeInteger, Required: true},
			{Name: "accountId", Kind: contracts.AttributeSystem, Type: contracts.TypeInteger, Required: true},
			{Name: "sessionId", Kind: contracts.AttributeSystem, Type: contracts.TypeString, Required: true},
			{Name: "title", Kind: contracts.AttributeBusiness, Type: contracts.TypeString},
			{Name: "archivedAt", Kind: contracts.AttributeSystem, Type: contracts.TypeTimestamp},
			{Name: "deletedAt", Kind: contracts.AttributeSystem, Type: contracts.TypeTimestamp},
		},
	}, taskTurnEntity(), taskWaitEntity(), jobEntity(), teamEntity()}
}
