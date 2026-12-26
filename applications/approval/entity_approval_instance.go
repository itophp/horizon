package approval

import "horizon/foundation/kernel/capability/contracts"

func instanceEntity() contracts.Entity {
	return contracts.Entity{Name: "approval_instance", Domain: "approval", Table: "approval_instances", Key: "id", Description: "Application snapshot, external receipt, verified participation and first observations for the recipient inbox.",
		Attributes: []contracts.Attribute{
			{Name: "id", Kind: contracts.AttributeSystem, Type: contracts.TypeString, Required: true},
			{Name: "tenantId", Kind: contracts.AttributeSystem, Type: contracts.TypeString, Required: true},
			{Name: "applicantId", Kind: contracts.AttributeReference, Type: contracts.TypeReference, Required: true},
			{Name: "versionId", Kind: contracts.AttributeReference, Type: contracts.TypeReference, Required: true},
			{Name: "connectionKey", Kind: contracts.AttributeSystem, Type: contracts.TypeString, Required: true},
			{Name: "externalNo", Kind: contracts.AttributeSystem, Type: contracts.TypeString, Nullable: true},
			{Name: "snapshot", Kind: contracts.AttributeSystem, Type: contracts.TypeJSON, Required: true, Shape: "object", Sensitive: true},
			{Name: "createdAt", Kind: contracts.AttributeSystem, Type: contracts.TypeTimestamp, Required: true},
		},
		Relations: []contracts.Relation{
			{Name: "applicant", Target: "account", Kind: "one", Via: "applicant_id", Required: true},
			{Name: "version", Target: "approval_template_version", Kind: "one", Via: "version_id", Required: true},
		},
	}
}
