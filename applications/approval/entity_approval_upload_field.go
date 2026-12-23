package approval

import "horizon/foundation/kernel/capability/contracts"

func uploadFieldEntity() contracts.Entity {
	return contracts.Entity{Name: "approval_upload_field", Domain: "approval", Table: "approval_upload_fields", Key: "id", Description: "Published form and field selected when uploading a private approval file.",
		Attributes: []contracts.Attribute{
			{Name: "id", Kind: contracts.AttributeSystem, Type: contracts.TypeInteger, Required: true},
			{Name: "tenantId", Kind: contracts.AttributeSystem, Type: contracts.TypeString, Required: true},
			{Name: "fileId", Kind: contracts.AttributeReference, Type: contracts.TypeReference, Required: true},
			{Name: "versionId", Kind: contracts.AttributeReference, Type: contracts.TypeReference, Required: true},
			{Name: "fieldKey", Kind: contracts.AttributeSystem, Type: contracts.TypeString, Required: true},
		},
		Relations: []contracts.Relation{
			{Name: "file", Target: "file", Kind: "one", Via: "file_id", Required: true},
			{Name: "version", Target: "approval_template_version", Kind: "one", Via: "version_id", Required: true},
		},
	}
}
