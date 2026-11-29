package applicationruntime

import "horizon/foundation/kernel/capability/contracts"

func runtimeTableColumnRevisionEntity() contracts.Entity {
	return contracts.Entity{
		Name: "runtime_table_column_revision", Domain: "runtime",
		Table: "runtime_table_column_revisions", Key: "revision",
		Attributes: []contracts.Attribute{
			{Name: "tenantId", Kind: contracts.AttributeSystem, Type: contracts.TypeString, Required: true},
			{Name: "applicationId", Kind: contracts.AttributeSystem, Type: contracts.TypeString, Required: true},
			{Name: "pageId", Kind: contracts.AttributeSystem, Type: contracts.TypeString, Required: true},
			{Name: "componentId", Kind: contracts.AttributeSystem, Type: contracts.TypeString, Required: true},
			{Name: "ownerId", Kind: contracts.AttributeSystem, Type: contracts.TypeInteger, Required: true},
			{Name: "revision", Kind: contracts.AttributeSystem, Type: contracts.TypeInteger, Required: true},
			{Name: "configuration", Kind: contracts.AttributeSystem, Type: contracts.TypeJSON, Shape: "object", Required: true},
			{Name: "updatedBy", Kind: contracts.AttributeSystem, Type: contracts.TypeInteger, Required: true},
			{Name: "updatedAt", Kind: contracts.AttributeSystem, Type: contracts.TypeTimestamp, Required: true},
		},
	}
}
