package identity

import "horizon/foundation/kernel/capability/contracts"

func subaccountKeyEntity() contracts.Entity {
	return contracts.Entity{
		Name: subaccountKeyEntityName, Domain: "identity", Table: "iam_subaccount_keys", Key: "id",
		Description: "Registered Ed25519 public key used to authenticate one subaccount.",
		Attributes: []contracts.Attribute{
			{Name: "id", Kind: contracts.AttributeSystem, Type: contracts.TypeUUID, Required: true},
			{Name: "tenantId", Kind: contracts.AttributeReference, Type: contracts.TypeReference, Required: true},
			{Name: "subaccountId", Kind: contracts.AttributeReference, Type: contracts.TypeReference, Required: true},
			{Name: "source", Kind: contracts.AttributeBusiness, Type: contracts.TypeString, Required: true},
			{Name: "publicKey", Kind: contracts.AttributeBusiness, Type: contracts.TypeBytes, Required: true},
			{Name: "fingerprint", Kind: contracts.AttributeSystem, Type: contracts.TypeString, Required: true},
			{Name: "createdAt", Kind: contracts.AttributeSystem, Type: contracts.TypeTimestamp, Required: true},
			{Name: "expiresAt", Kind: contracts.AttributeBusiness, Type: contracts.TypeTimestamp, Nullable: true},
			{Name: "revokedAt", Kind: contracts.AttributeSystem, Type: contracts.TypeTimestamp, Nullable: true},
		},
		Relations: []contracts.Relation{{Name: "subaccount", Target: subaccountEntityName, Kind: "one", Via: "subaccount_id", Required: true}},
	}
}
