package identityapp

import c "horizon/foundation/kernel/capability/contracts"

const snapshotEntity = "identity_wecom_snapshot"

func wecomSnapshotEntity() c.Entity {
	return c.Entity{Name: snapshotEntity, Domain: "identity", Table: "identity_wecom_snapshots", Key: "id",
		Description: "Latest complete WeCom directory for review before provisioning.",
		Attributes: []c.Attribute{
			{Name: "id", Kind: c.AttributeSystem, Type: c.TypeInteger, Required: true},
			{Name: "tenantId", Kind: c.AttributeSystem, Type: c.TypeString, Required: true},
			{Name: "corpKey", Kind: c.AttributeSystem, Type: c.TypeString, Required: true, Sensitive: true},
			{Name: "connectionKey", Kind: c.AttributeSystem, Type: c.TypeString, Required: true, Sensitive: true},
			{Name: "revision", Kind: c.AttributeSystem, Type: c.TypeInteger, Required: true},
			{Name: "directory", Kind: c.AttributeBusiness, Type: c.TypeJSON, Shape: "object", Required: true, Sensitive: true},
			{Name: "syncedAt", Kind: c.AttributeSystem, Type: c.TypeTimestamp, Required: true},
		}}
}
