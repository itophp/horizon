package approval

import "horizon/foundation/kernel/capability/contracts"

func attachmentEntity() contracts.Entity {
	return contracts.Entity{Name: "approval_attachment", Domain: "approval", Table: "approval_attachments", Key: "id", Description: "Private file reference and source within the approval.",
		Attributes: []contracts.Attribute{
			{Name: "id", Kind: contracts.AttributeSystem, Type: contracts.TypeInteger, Required: true},
			{Name: "tenantId", Kind: contracts.AttributeSystem, Type: contracts.TypeString, Required: true},
			{Name: "instanceId", Kind: contracts.AttributeReference, Type: contracts.TypeReference, Required: true},
			{Name: "sourceRef", Kind: contracts.AttributeSystem, Type: contracts.TypeString, Required: true},
			{Name: "fileId", Kind: contracts.AttributeReference, Type: contracts.TypeReference, Required: true},
			{Name: "createdAt", Kind: contracts.AttributeSystem, Type: contracts.TypeTimestamp, Required: true},
		},
		Relations: []contracts.Relation{
			{Name: "instance", Target: "approval_instance", Kind: "one", Via: "instance_id", Required: true},
			{Name: "file", Target: "file", Kind: "one", Via: "file_id", Required: true},
		},
	}
}
