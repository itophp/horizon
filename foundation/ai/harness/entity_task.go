package harness

import "horizon/foundation/kernel/capability/contracts"

func taskTurnEntity() contracts.Entity {
	return contracts.Entity{
		Name: taskTurn, Domain: "ai", Table: "ai_task_turns", Key: "runId", Description: "Execution ownership and continuation state for a signed-in workbench run.",
		Attributes: []contracts.Attribute{
			{Name: "runId", Kind: contracts.AttributeSystem, Type: contracts.TypeInteger, Required: true},
			{Name: "rootRunId", Kind: contracts.AttributeSystem, Type: contracts.TypeInteger, Required: true},
			{Name: "parentRunId", Kind: contracts.AttributeSystem, Type: contracts.TypeInteger, Nullable: true},
			{Name: "subjectId", Kind: contracts.AttributeSystem, Type: contracts.TypeString, Required: true},
			{Name: "organizationId", Kind: contracts.AttributeSystem, Type: contracts.TypeInteger, Required: true},
			{Name: "portal", Kind: contracts.AttributeSystem, Type: contracts.TypeString, Required: true},
			{Name: "revision", Kind: contracts.AttributeSystem, Type: contracts.TypeInteger, Required: true},
			{Name: "leaseUntil", Kind: contracts.AttributeSystem, Type: contracts.TypeTimestamp, Nullable: true},
			{Name: "attempts", Kind: contracts.AttributeSystem, Type: contracts.TypeInteger, Required: true},
			{Name: "errorCode", Kind: contracts.AttributeSystem, Type: contracts.TypeString, Required: true},
			{Name: "status", Kind: contracts.AttributeState, Type: contracts.TypeEnum, Required: true, Enum: []string{"running", "waiting", "resumed", "settled", "cancelled", "expired", "blocked", "needs_review"}},
		}, States: []contracts.State{
			{Name: "running"},
			{Name: "waiting"},
			{Name: "resumed", Terminal: true},
			{Name: "settled", Terminal: true},
			{Name: "cancelled", Terminal: true},
			{Name: "expired", Terminal: true},
			{Name: "blocked", Terminal: true},
			{Name: "needs_review", Terminal: true},
		}, Transitions: []contracts.Transition{
			{To: "running"},
			{From: []string{"running"}, To: "waiting"},
			{From: []string{"running"}, To: "settled"},
			{From: []string{"running", "waiting"}, To: "blocked"},
			{From: []string{"waiting"}, To: "resumed"},
			{From: []string{"waiting"}, To: "cancelled", Capability: taskCancel},
			{From: []string{"waiting"}, To: "expired"},
			{From: []string{"running", "waiting"}, To: "needs_review"},
		},
	}
}

func taskWaitEntity() contracts.Entity {
	return contracts.Entity{
		Name: taskWait, Domain: "ai", Table: "ai_task_waits", Key: "ref", Description: "An expiring task decision linked to its original request and authoritative result.",
		Attributes: []contracts.Attribute{
			{Name: "ref", Kind: contracts.AttributeSystem, Type: contracts.TypeUUID, Required: true},
			{Name: "runId", Kind: contracts.AttributeSystem, Type: contracts.TypeInteger, Required: true},
			{Name: "kind", Kind: contracts.AttributeSystem, Type: contracts.TypeEnum, Required: true, Enum: []string{clarification, deviceSignOut, accessReview}},
			{Name: "sourceInvocation", Kind: contracts.AttributeSystem, Type: contracts.TypeString, Required: true},
			{Name: "resourceRef", Kind: contracts.AttributeSystem, Type: contracts.TypeString, Required: true},
			{Name: "capability", Kind: contracts.AttributeSystem, Type: contracts.TypeString, Required: true},
			{Name: "capabilityVersion", Kind: contracts.AttributeSystem, Type: contracts.TypeString, Required: true},
			{Name: "revision", Kind: contracts.AttributeSystem, Type: contracts.TypeInteger, Required: true},
			{Name: "choiceId", Kind: contracts.AttributeSystem, Type: contracts.TypeInteger, Nullable: true},
			{Name: "proofInvocation", Kind: contracts.AttributeSystem, Type: contracts.TypeString, Nullable: true},
			{Name: "expiresAt", Kind: contracts.AttributeSystem, Type: contracts.TypeTimestamp, Required: true},
			{Name: "status", Kind: contracts.AttributeState, Type: contracts.TypeEnum, Required: true, Enum: []string{"waiting", "resolved", "expired", "cancelled"}},
		}, States: []contracts.State{
			{Name: "waiting"},
			{Name: "resolved", Terminal: true},
			{Name: "expired", Terminal: true},
			{Name: "cancelled", Terminal: true},
		}, Transitions: []contracts.Transition{
			{To: "waiting", Capability: taskRequest},
			{From: []string{"waiting"}, To: "resolved", Capability: taskRecord},
			{From: []string{"waiting"}, To: "resolved"},
			{From: []string{"waiting"}, To: "expired"},
			{From: []string{"waiting"}, To: "cancelled", Capability: taskCancel},
		},
	}
}
