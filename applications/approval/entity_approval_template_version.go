package approval

import "horizon/foundation/kernel/capability/contracts"

func templateVersionEntity() contracts.Entity {
	return contracts.Entity{Name: "approval_template_version", Domain: "approval", Table: "approval_template_versions", Key: "id", Description: "Immutable design snapshot for a template version.",
		Attributes: []contracts.Attribute{
			{Name: "id", Kind: contracts.AttributeSystem, Type: contracts.TypeInteger, Required: true},
			{Name: "tenantId", Kind: contracts.AttributeSystem, Type: contracts.TypeString, Required: true},
			{Name: "templateId", Kind: contracts.AttributeReference, Type: contracts.TypeReference, Required: true},
			{Name: "version", Kind: contracts.AttributeSystem, Type: contracts.TypeInteger, Required: true},
			{Name: "design", Kind: contracts.AttributeBusiness, Type: contracts.TypeJSON, Required: true, Shape: "object", Sensitive: true},
			{Name: "createdAt", Kind: contracts.AttributeSystem, Type: contracts.TypeTimestamp, Required: true},
		},
		Relations: []contracts.Relation{
			{Name: "template", Target: "approval_template", Kind: "one", Via: "template_id", Required: true},
		},
	}
}
