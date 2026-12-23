package approval

import "horizon/foundation/kernel/capability/contracts"

func publicationEntity() contracts.Entity {
	return contracts.Entity{Name: "approval_publication", Domain: "approval", Table: "approval_publications", Key: "id", Description: "One publication attempt for a configured target.",
		Attributes: []contracts.Attribute{
			{Name: "id", Kind: contracts.AttributeSystem, Type: contracts.TypeInteger, Required: true},
			{Name: "tenantId", Kind: contracts.AttributeSystem, Type: contracts.TypeString, Required: true},
			{Name: "versionId", Kind: contracts.AttributeReference, Type: contracts.TypeReference, Required: true},
			{Name: "connectionKey", Kind: contracts.AttributeSystem, Type: contracts.TypeString, Required: true},
			{Name: "configRevision", Kind: contracts.AttributeSystem, Type: contracts.TypeInteger, Required: true},
			{Name: "requestId", Kind: contracts.AttributeSystem, Type: contracts.TypeString, Required: true},
			{Name: "result", Kind: contracts.AttributeSystem, Type: contracts.TypeJSON, Required: true, Shape: "object", Sensitive: true},
			{Name: "createdAt", Kind: contracts.AttributeSystem, Type: contracts.TypeTimestamp, Required: true},
		},
		Relations: []contracts.Relation{
			{Name: "version", Target: "approval_template_version", Kind: "one", Via: "version_id", Required: true},
		},
	}
}
