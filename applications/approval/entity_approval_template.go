package approval

import "horizon/foundation/kernel/capability/contracts"

func templateEntity() contracts.Entity {
	return contracts.Entity{Name: "approval_template", Domain: "approval", Table: "approval_templates", Key: "id", Description: "Tenant approval template with its original creator and current design revision.",
		Attributes: []contracts.Attribute{
			{Name: "id", Kind: contracts.AttributeSystem, Type: contracts.TypeInteger, Required: true},
			{Name: "tenantId", Kind: contracts.AttributeSystem, Type: contracts.TypeString, Required: true},
			{Name: "ownerId", Kind: contracts.AttributeReference, Type: contracts.TypeReference, Required: true},
			{Name: "templateCode", Kind: contracts.AttributeBusiness, Type: contracts.TypeString, Required: true},
			{Name: "title", Kind: contracts.AttributeBusiness, Type: contracts.TypeString, Required: true},
			{Name: "revision", Kind: contracts.AttributeSystem, Type: contracts.TypeInteger, Required: true},
			{Name: "design", Kind: contracts.AttributeBusiness, Type: contracts.TypeJSON, Required: true, Shape: "object", Sensitive: true},
			{Name: "createdAt", Kind: contracts.AttributeSystem, Type: contracts.TypeTimestamp, Required: true},
		},
		Relations: []contracts.Relation{
			{Name: "owner", Target: "account", Kind: "one", Via: "owner_id", Required: true},
		},
	}
}
