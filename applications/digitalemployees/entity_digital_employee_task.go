package digitalemployees

import (
	"slices"

	"horizon/foundation/kernel/capability/contracts"
)

func taskMetadata() contracts.Entity {
	return contracts.Entity{
		Name:        taskEntity,
		Domain:      "digitalEmployees",
		Table:       "digital_employee_tasks",
		Description: "Trial task for one observation or a follow-up assigned to another duty.",
		Key:         "id",
		Attributes: []contracts.Attribute{
			{Name: "id", Kind: contracts.AttributeSystem, Type: contracts.TypeInteger, Required: true},
			{Name: "tenantId", Kind: contracts.AttributeSystem, Type: contracts.TypeString, Required: true},
			{Name: "itemId", Kind: contracts.AttributeReference, Type: contracts.TypeReference, Required: true},
			{Name: "dutyId", Kind: contracts.AttributeReference, Type: contracts.TypeReference, Required: true},
			{Name: "eventKey", Kind: contracts.AttributeSystem, Type: contracts.TypeString, Required: true},
			{Name: "sample", Kind: contracts.AttributeSystem, Type: contracts.TypeString, Required: true},
			{Name: "part", Kind: contracts.AttributeSystem, Type: contracts.TypeInteger, Required: true},
			{Name: "kind", Kind: contracts.AttributeSystem, Type: contracts.TypeEnum, Required: true, Enum: slices.Clone(taskKinds)},
			{Name: "state", Kind: contracts.AttributeState, Type: contracts.TypeEnum, Required: true, Enum: slices.Clone(taskStates)},
			{Name: "revision", Kind: contracts.AttributeSystem, Type: contracts.TypeInteger, Required: true},
			{Name: "ownerId", Kind: contracts.AttributeSystem, Type: contracts.TypeInteger, Nullable: true},
			{Name: "approvalId", Kind: contracts.AttributeReference, Type: contracts.TypeReference, Nullable: true},
			{Name: "parentId", Kind: contracts.AttributeReference, Type: contracts.TypeReference, Nullable: true},
			{Name: "receiptId", Kind: contracts.AttributeReference, Type: contracts.TypeReference, Nullable: true},
			{Name: "note", Kind: contracts.AttributeBusiness, Type: contracts.TypeString, Required: true},
			{Name: "createdAt", Kind: contracts.AttributeSystem, Type: contracts.TypeTimestamp, WithTimezone: true, Required: true},
		},
		Relations: []contracts.Relation{
			{Name: "item", Target: itemEntity, Kind: "one", Via: "item_id", Required: true},
			{Name: "duty", Target: dutyEntity, Kind: "one", Via: "duty_id", Required: true},
			{Name: "approval", Target: approvalEntity, Kind: "one", Via: "approval_id"},
			{Name: "parent", Target: taskEntity, Kind: "one", Via: "parent_id"},
			{Name: "children", Target: taskEntity, Kind: "many", Via: "digital_employee_tasks"},
			{Name: "receipt", Target: receiptEntity, Kind: "one", Via: "receipt_id"},
		},
		States: []contracts.State{
			{Name: "open"}, {Name: "held"}, {Name: "waiting"},
			{Name: "done", Terminal: true}, {Name: "declined", Terminal: true}, {Name: "superseded", Terminal: true},
		},
		Transitions: []contracts.Transition{
			// Replacement tasks retain the owner's hold on the same part.
			{To: "open", Capability: prefix + "signal.receive"},
			{To: "held", Capability: prefix + "signal.receive"},
			{From: []string{"open", "held", "waiting"}, To: "superseded", Capability: prefix + "signal.receive"},
			{From: []string{"open"}, To: "held", Capability: prefix + "task.take"},
			{From: []string{"held"}, To: "open", Capability: prefix + "task.release"},
			{From: []string{"open", "held"}, To: "done", Capability: prefix + "task.file"},
			{From: []string{"open"}, To: "done", Capability: autoFile},
			{From: []string{"open", "held"}, To: "done", Capability: prefix + "task.complete"},
			{From: []string{"open", "held"}, To: "declined", Capability: prefix + "task.decline"},
			// Forwarding creates a child and suspends its parent. Either child
			// outcome restores the parent according to its retained owner.
			{To: "open", Capability: prefix + "task.forward"},
			{From: []string{"open", "held"}, To: "waiting", Capability: prefix + "task.forward"},
			{From: []string{"waiting"}, To: "open", Capability: prefix + "task.complete"},
			{From: []string{"waiting"}, To: "held", Capability: prefix + "task.complete"},
			{From: []string{"waiting"}, To: "open", Capability: prefix + "task.decline"},
			{From: []string{"waiting"}, To: "held", Capability: prefix + "task.decline"},
		},
	}
}
