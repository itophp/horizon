package identity

import "horizon/foundation/kernel/capability/contracts"

func subaccountEntity() contracts.Entity {
	return contracts.Entity{
		Name: subaccountEntityName, Domain: "identity", Table: "iam_subaccounts", Key: "id",
		Description: "A tenant account's independently scoped API identity.",
		Attributes: []contracts.Attribute{
			{Name: "id", Kind: contracts.AttributeSystem, Type: contracts.TypeUUID, Required: true},
			{Name: "tenantId", Kind: contracts.AttributeReference, Type: contracts.TypeReference, Required: true},
			{Name: "accountId", Kind: contracts.AttributeReference, Type: contracts.TypeReference, Required: true},
			{Name: "principalId", Kind: contracts.AttributeReference, Type: contracts.TypeReference, Required: true},
			{Name: "membershipId", Kind: contracts.AttributeReference, Type: contracts.TypeReference, Required: true},
			{Name: "name", Kind: contracts.AttributeBusiness, Type: contracts.TypeString, Required: true},
			{Name: "mode", Kind: contracts.AttributeBusiness, Type: contracts.TypeEnum, Required: true, Enum: []string{"inherit", "selected"}},
			{Name: "capabilities", Kind: contracts.AttributeBusiness, Type: contracts.TypeJSON, Shape: "array", Required: true},
			{Name: "status", Kind: contracts.AttributeState, Type: contracts.TypeEnum, Required: true, Enum: []string{"active", "disabled"}},
			{Name: "createdAt", Kind: contracts.AttributeSystem, Type: contracts.TypeTimestamp, Required: true},
		},
		Relations: []contracts.Relation{
			{Name: "account", Target: "account", Kind: "one", Via: "account_id", Required: true},
			{Name: "principal", Target: "security_principal", Kind: "one", Via: "principal_id", Required: true},
			{Name: "membership", Target: "tenant_membership", Kind: "one", Via: "membership_id", Required: true},
		},
		States: []contracts.State{{Name: "active"}, {Name: "disabled"}},
		Transitions: []contracts.Transition{
			{To: "active", Capability: "identity.subaccount.create"},
			{From: []string{"active"}, To: "disabled", Capability: "identity.subaccount.setStatus"},
			{From: []string{"disabled"}, To: "active", Capability: "identity.subaccount.setStatus"},
		},
	}
}
