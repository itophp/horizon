package triggers

import "horizon/foundation/kernel/capability/contracts"

func Entities() []contracts.Entity {
	return []contracts.Entity{{
		Name: "ai_trigger_execution", Domain: "ai", Table: "ai_trigger_executions", Key: "id", Description: "One source-pinned execution per tenant, policy and event. Only its bound run can settle it.",
		Attributes: []contracts.Attribute{
			{Name: "tenantId", Kind: contracts.AttributeSystem, Type: contracts.TypeString, Required: true},
			{Name: "policyId", Kind: contracts.AttributeSystem, Type: contracts.TypeString, Required: true},
			{Name: "eventId", Kind: contracts.AttributeSystem, Type: contracts.TypeString, Required: true},
			{Name: "errorCode", Kind: contracts.AttributeSystem, Type: contracts.TypeString, Required: true},
			{Name: "policyTenant", Kind: contracts.AttributeSystem, Type: contracts.TypeString, Required: true},
			{Name: "policyDigest", Kind: contracts.AttributeSystem, Type: contracts.TypeString, Required: true},
			{Name: "agentRef", Kind: contracts.AttributeSystem, Type: contracts.TypeString, Required: true},
			{Name: "agentDigest", Kind: contracts.AttributeSystem, Type: contracts.TypeString, Required: true},
			{Name: "reviewReason", Kind: contracts.AttributeSystem, Type: contracts.TypeString, Required: true},
			{Name: "id", Kind: contracts.AttributeSystem, Type: contracts.TypeInteger, Required: true},
			{Name: "policyVersion", Kind: contracts.AttributeSystem, Type: contracts.TypeInteger, Required: true},
			{Name: "runId", Kind: contracts.AttributeSystem, Type: contracts.TypeInteger, Nullable: true},
			{Name: "deliveryProtocol", Kind: contracts.AttributeSystem, Type: contracts.TypeInteger, Required: true},
			{Name: "leaseEpoch", Kind: contracts.AttributeSystem, Type: contracts.TypeInteger, Required: true},
			{Name: "attempts", Kind: contracts.AttributeSystem, Type: contracts.TypeInteger, Required: true},
			{Name: "dispositionRevision", Kind: contracts.AttributeSystem, Type: contracts.TypeInteger, Required: true},
			{Name: "createdAt", Kind: contracts.AttributeSystem, Type: contracts.TypeTimestamp, Required: true},
			{Name: "startedAt", Kind: contracts.AttributeSystem, Type: contracts.TypeTimestamp, Nullable: true},
			{Name: "finishedAt", Kind: contracts.AttributeSystem, Type: contracts.TypeTimestamp, Nullable: true},
			{Name: "leaseUntil", Kind: contracts.AttributeSystem, Type: contracts.TypeTimestamp, Nullable: true},
			{Name: "availableAt", Kind: contracts.AttributeSystem, Type: contracts.TypeTimestamp, Required: true},
			{Name: "agentMode", Kind: contracts.AttributeSystem, Type: contracts.TypeEnum, Required: true, Enum: []string{"unclaimed", "native", "managed"}},
			{Name: "status", Kind: contracts.AttributeState, Type: contracts.TypeEnum, Required: true, Enum: []string{"queued", "running", "completed", "failed", "skipped"}}},
		States:      []contracts.State{{Name: "queued"}, {Name: "running"}, {Name: "completed", Terminal: true}, {Name: "failed", Terminal: true}, {Name: "skipped", Terminal: true}},
		Transitions: []contracts.Transition{{To: "queued"}, {To: "skipped"}, {From: []string{"queued"}, To: "running"}, {From: []string{"queued"}, To: "skipped"}, {From: []string{"queued", "running"}, To: "failed"}, {From: []string{"running"}, To: "completed"}},
	}}
}
