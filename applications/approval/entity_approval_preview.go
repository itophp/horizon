package approval

import c "horizon/foundation/kernel/capability/contracts"

func previewEntity() c.Entity {
	return c.Entity{Name: "approval_preview", Domain: "approval", Table: "approval_previews", Key: "id", Description: "Applicant-scoped snapshot of a resolved approval path and its inputs.",
		Attributes: []c.Attribute{
			{Name: "id", Kind: c.AttributeSystem, Type: c.TypeString, Required: true},
			{Name: "tenantId", Kind: c.AttributeSystem, Type: c.TypeString, Required: true},
			{Name: "draftId", Kind: c.AttributeReference, Type: c.TypeReference, Required: true},
			{Name: "revision", Kind: c.AttributeSystem, Type: c.TypeInteger, Required: true},
			{Name: "departmentId", Kind: c.AttributeReference, Type: c.TypeReference, Required: true},
			{Name: "digest", Kind: c.AttributeSystem, Type: c.TypeString, Required: true, Sensitive: true},
			{Name: "preview", Kind: c.AttributeBusiness, Type: c.TypeJSON, Shape: "object", Required: true, Sensitive: true},
			{Name: "createdAt", Kind: c.AttributeSystem, Type: c.TypeTimestamp, Required: true},
		}, Relations: []c.Relation{
			{Name: "draft", Target: "approval_draft", Via: "draft_id", Kind: "one", Required: true},
			{Name: "department", Target: "department", Via: "department_id", Kind: "one", Required: true},
		}}
}
