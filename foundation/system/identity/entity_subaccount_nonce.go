package identity

import "horizon/foundation/kernel/capability/contracts"

func subaccountNonceEntity() contracts.Entity {
	return contracts.Entity{
		Name: "iam_subaccount_nonce", Domain: "identity", Table: "iam_subaccount_nonces", Key: "nonce",
		Description: "Distributed signature replay marker. A nonce is unique within its registered public key.",
		Attributes: []contracts.Attribute{
			{Name: "keyId", Kind: contracts.AttributeReference, Type: contracts.TypeReference, Required: true},
			{Name: "nonce", Kind: contracts.AttributeSystem, Type: contracts.TypeString, Required: true},
			{Name: "expiresAt", Kind: contracts.AttributeSystem, Type: contracts.TypeTimestamp, Required: true},
		},
		Relations: []contracts.Relation{{Name: "key", Target: subaccountKeyEntityName, Kind: "one", Via: "key_id", Required: true}},
	}
}
