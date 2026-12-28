package harness

import "horizon/foundation/kernel/capability/contracts"

func jobEntity() contracts.Entity {
	return contracts.Entity{
		Name: jobName, Domain: "ai", Table: "ai_jobs", Key: "id",
		Description: "A read-only background team job tied to its owner's conversation and current attempt.",
		Attributes: []contracts.Attribute{
			{Name: "id", Kind: contracts.AttributeSystem, Type: contracts.TypeInteger, Required: true},
			{Name: "accountId", Kind: contracts.AttributeSystem, Type: contracts.TypeInteger, Required: true},
			{Name: "subjectId", Kind: contracts.AttributeSystem, Type: contracts.TypeString, Required: true},
			{Name: "departmentId", Kind: contracts.AttributeSystem, Type: contracts.TypeInteger, Required: true},
			{Name: "identityBindingId", Kind: contracts.AttributeSystem, Type: contracts.TypeUUID, Nullable: true},
			{Name: "organizationId", Kind: contracts.AttributeSystem, Type: contracts.TypeInteger, Required: true},
			{Name: "portal", Kind: contracts.AttributeSystem, Type: contracts.TypeString, Required: true},
			{Name: "causationId", Kind: contracts.AttributeSystem, Type: contracts.TypeString, Required: true},
			{Name: "agentName", Kind: contracts.AttributeSystem, Type: contracts.TypeString, Required: true},
			{Name: "runId", Kind: contracts.AttributeSystem, Type: contracts.TypeInteger, Required: true},
			{Name: "revision", Kind: contracts.AttributeSystem, Type: contracts.TypeInteger, Required: true},
			{Name: "attempts", Kind: contracts.AttributeSystem, Type: contracts.TypeInteger, Required: true},
			{Name: "leaseUntil", Kind: contracts.AttributeSystem, Type: contracts.TypeTimestamp, Nullable: true},
			{Name: "status", Kind: contracts.AttributeState, Type: contracts.TypeEnum, Required: true, Enum: []string{jobQueued, StatusRunning, StatusCompleted, StatusFailed, StatusCancelled}},
		},
		States: []contracts.State{{Name: jobQueued}, {Name: StatusRunning}, {Name: StatusCompleted, Terminal: true}, {Name: StatusFailed}, {Name: StatusCancelled, Terminal: true}},
		Transitions: []contracts.Transition{
			{To: jobQueued, Capability: jobStart},
			{From: []string{StatusFailed}, To: jobQueued, Capability: jobRetry},
			{From: []string{jobQueued, StatusRunning}, To: StatusRunning},
			{From: []string{jobQueued, StatusRunning}, To: StatusCancelled, Capability: jobCancel},
			{From: []string{StatusRunning}, To: StatusCompleted},
			{From: []string{StatusRunning}, To: StatusFailed},
		},
	}
}
