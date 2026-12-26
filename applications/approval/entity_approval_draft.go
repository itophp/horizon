package approval

import "horizon/foundation/kernel/capability/contracts"

func draftEntity() contracts.Entity {
	return contracts.Entity{Name: "approval_draft", Domain: "approval", Table: "approval_drafts", Key: "id", Description: "Application draft with a pinned template version.",
		Attributes: []contracts.Attribute{
			{Name: "id", Kind: contracts.AttributeSystem, Type: contracts.TypeString, Required: true},
			{Name: "tenantId", Kind: contracts.AttributeSystem, Type: contracts.TypeString, Required: true},
			{Name: "ownerId", Kind: contracts.AttributeReference, Type: contracts.TypeReference, Required: true},
			{Name: "versionId", Kind: contracts.AttributeReference, Type: contracts.TypeReference, Required: true},
			{Name: "revision", Kind: contracts.AttributeSystem, Type: contracts.TypeInteger, Required: true},
			{Name: "formValues", Kind: contracts.AttributeBusiness, Type: contracts.TypeJSON, Required: true, Shape: "object", Sensitive: true},
			{Name: "approverSelection", Kind: contracts.AttributeBusiness, Type: contracts.TypeJSON, Shape: "object", Sensitive: true, Description: "Initiating department, applicant-selected approvers and additional copy recipients."},
			{Name: "createdAt", Kind: contracts.AttributeSystem, Type: contracts.TypeTimestamp, Required: true},
		},
		Relations: []contracts.Relation{
			{Name: "owner", Target: "account", Kind: "one", Via: "owner_id", Required: true},
			{Name: "version", Target: "approval_template_version", Kind: "one", Via: "version_id", Required: true},
		},
	}
}
