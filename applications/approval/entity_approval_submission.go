package approval

import "horizon/foundation/kernel/capability/contracts"

func submissionEntity() contracts.Entity {
	return contracts.Entity{Name: "approval_submission", Domain: "approval", Table: "approval_submissions", Key: "id", Description: "Submission intent and receipt, keyed by the originating request.",
		Attributes: []contracts.Attribute{
			{Name: "id", Kind: contracts.AttributeSystem, Type: contracts.TypeInteger, Required: true},
			{Name: "tenantId", Kind: contracts.AttributeSystem, Type: contracts.TypeString, Required: true},
			{Name: "instanceId", Kind: contracts.AttributeReference, Type: contracts.TypeReference, Required: true},
			{Name: "requestId", Kind: contracts.AttributeSystem, Type: contracts.TypeString, Required: true},
			{Name: "receipt", Kind: contracts.AttributeSystem, Type: contracts.TypeJSON, Required: true, Shape: "object", Sensitive: true},
			{Name: "createdAt", Kind: contracts.AttributeSystem, Type: contracts.TypeTimestamp, Required: true},
		},
		Relations: []contracts.Relation{
			{Name: "instance", Target: "approval_instance", Kind: "one", Via: "instance_id", Required: true},
		},
	}
}
