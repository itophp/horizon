package eventhub

import "horizon/foundation/kernel/capability/contracts"

func Entities() []contracts.Entity {
	return []contracts.Entity{{
		Name: "cap_event", Domain: "capability", Table: "cap_events", Key: "eventId", Description: "A published event with an explicit delivery protocol.",
		Attributes: []contracts.Attribute{
			{Name: "tenantId", Kind: contracts.AttributeSystem, Type: contracts.TypeString, Required: true},
			{Name: "eventId", Kind: contracts.AttributeSystem, Type: contracts.TypeString, Required: true},
			{Name: "eventType", Kind: contracts.AttributeSystem, Type: contracts.TypeString, Required: true},
			{Name: "aggregateType", Kind: contracts.AttributeSystem, Type: contracts.TypeString, Required: true},
			{Name: "aggregateId", Kind: contracts.AttributeSystem, Type: contracts.TypeString, Required: true},
			{Name: "invocationId", Kind: contracts.AttributeSystem, Type: contracts.TypeString, Required: true},
			{Name: "correlationId", Kind: contracts.AttributeSystem, Type: contracts.TypeString, Required: true},
			{Name: "causationId", Kind: contracts.AttributeSystem, Type: contracts.TypeString, Required: true},
			{Name: "id", Kind: contracts.AttributeSystem, Type: contracts.TypeInteger, Required: true},
			{Name: "accountId", Kind: contracts.AttributeSystem, Type: contracts.TypeInteger, Required: true},
			{Name: "triggerDepth", Kind: contracts.AttributeSystem, Type: contracts.TypeInteger, Required: true},
			{Name: "deliveryProtocol", Kind: contracts.AttributeSystem, Type: contracts.TypeInteger, Required: true},
			{Name: "createdAt", Kind: contracts.AttributeSystem, Type: contracts.TypeTimestamp, Required: true},
			{Name: "identityBindingId", Kind: contracts.AttributeSystem, Type: contracts.TypeUUID, Nullable: true, Sensitive: true},
			{Name: "payload", Kind: contracts.AttributeSystem, Type: contracts.TypeJSON, Required: true, Shape: "object", Sensitive: true},
		},
	}, {
		Name: "cap_event_delivery", Domain: "capability", Table: "cap_event_deliveries", Key: "eventId", Description: "A repeat-safe consumer's delivery, unique by tenant, event and consumer.",
		Attributes: []contracts.Attribute{
			{Name: "tenantId", Kind: contracts.AttributeSystem, Type: contracts.TypeString, Required: true},
			{Name: "eventId", Kind: contracts.AttributeSystem, Type: contracts.TypeString, Required: true},
			{Name: "consumerKey", Kind: contracts.AttributeSystem, Type: contracts.TypeString, Required: true},
			{Name: "lastErrorCode", Kind: contracts.AttributeSystem, Type: contracts.TypeString, Required: true},
			{Name: "consumerVersion", Kind: contracts.AttributeSystem, Type: contracts.TypeInteger, Required: true},
			{Name: "attempts", Kind: contracts.AttributeSystem, Type: contracts.TypeInteger, Required: true},
			{Name: "leaseEpoch", Kind: contracts.AttributeSystem, Type: contracts.TypeInteger, Required: true},
			{Name: "availableAt", Kind: contracts.AttributeSystem, Type: contracts.TypeTimestamp, Required: true},
			{Name: "leaseUntil", Kind: contracts.AttributeSystem, Type: contracts.TypeTimestamp, Nullable: true},
			{Name: "finishedAt", Kind: contracts.AttributeSystem, Type: contracts.TypeTimestamp, Nullable: true},
			{Name: "status", Kind: contracts.AttributeState, Type: contracts.TypeEnum, Required: true, Enum: []string{"pending", "leased", "retry", "completed", "quarantined"}}},
		States:      []contracts.State{{Name: "pending"}, {Name: "leased"}, {Name: "retry"}, {Name: "completed", Terminal: true}, {Name: "quarantined", Terminal: true}},
		Transitions: []contracts.Transition{{To: "pending"}, {From: []string{"pending", "retry", "leased"}, To: "leased"}, {From: []string{"leased"}, To: "retry"}, {From: []string{"leased"}, To: "completed"}, {From: []string{"leased"}, To: "quarantined"}},
	}}
}
