package harness

import "horizon/foundation/kernel/capability/contracts"

const branchEntity = "ai_agent_branch"

func teamEntity() contracts.Entity {
	return contracts.Entity{
		Name: branchEntity, Domain: "ai", Table: "ai_agent_branches", Key: "id",
		Description: "A specialist's bounded assignment within a single authorized AI run.",
		Attributes: []contracts.Attribute{
			{Name: "id", Kind: contracts.AttributeSystem, Type: contracts.TypeInteger, Required: true},
			{Name: "runId", Kind: contracts.AttributeSystem, Type: contracts.TypeInteger, Required: true},
			{Name: "agentRef", Kind: contracts.AttributeSystem, Type: contracts.TypeString, Required: true},
			{Name: "model", Kind: contracts.AttributeSystem, Type: contracts.TypeString, Required: true},
			{Name: "status", Kind: contracts.AttributeState, Type: contracts.TypeEnum, Required: true, Enum: []string{StatusRunning, StatusCompleted, StatusAwaitingApproval, StatusFailed, StatusCancelled}},
			{Name: "summary", Kind: contracts.AttributeSystem, Type: contracts.TypeString, Required: true},
			{Name: "errorCode", Kind: contracts.AttributeSystem, Type: contracts.TypeString, Required: true},
			{Name: "promptTokens", Kind: contracts.AttributeSystem, Type: contracts.TypeInteger, Required: true},
			{Name: "completionTokens", Kind: contracts.AttributeSystem, Type: contracts.TypeInteger, Required: true},
			{Name: "toolCalls", Kind: contracts.AttributeSystem, Type: contracts.TypeInteger, Required: true},
			{Name: "writeStarted", Kind: contracts.AttributeSystem, Type: contracts.TypeBoolean, Required: true},
			{Name: "limitations", Kind: contracts.AttributeSystem, Type: contracts.TypeJSON, Shape: "array", Required: true},
			{Name: "invocationIds", Kind: contracts.AttributeSystem, Type: contracts.TypeJSON, Shape: "array", Required: true},
			{Name: "createdAt", Kind: contracts.AttributeSystem, Type: contracts.TypeTimestamp, Required: true},
			{Name: "finishedAt", Kind: contracts.AttributeSystem, Type: contracts.TypeTimestamp, Nullable: true},
		},
		States: []contracts.State{{Name: StatusRunning}, {Name: StatusCompleted, Terminal: true}, {Name: StatusAwaitingApproval, Terminal: true}, {Name: StatusFailed, Terminal: true}, {Name: StatusCancelled, Terminal: true}},
		Transitions: []contracts.Transition{
			{To: StatusRunning},
			{From: []string{StatusRunning}, To: StatusCompleted},
			{From: []string{StatusRunning}, To: StatusAwaitingApproval},
			{From: []string{StatusRunning}, To: StatusFailed},
			{From: []string{StatusRunning}, To: StatusCancelled, Capability: "ai.team.cancel"},
			{From: []string{StatusRunning}, To: StatusCancelled},
		},
	}
}
