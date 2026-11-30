package outbound

import "horizon/foundation/kernel/capability/contracts"

func connectionEntity() contracts.Entity {
	return contracts.Entity{
		Name: entity, Domain: "mcp", Table: "mcp_connections", Key: "id",
		Description: "A platform template or tenant-scoped connection to an external MCP service.",
		Attributes: []contracts.Attribute{
			{Name: "id", Kind: contracts.AttributeSystem, Type: contracts.TypeInteger, Required: true},
			{Name: "ownerId", Kind: contracts.AttributeReference, Type: contracts.TypeReference, Nullable: true},
			{Name: "scope", Kind: contracts.AttributeBusiness, Type: contracts.TypeEnum, Required: true, Enum: []string{"personal", "organization", "global", "template"}},
			{Name: "name", Kind: contracts.AttributeBusiness, Type: contracts.TypeString, Required: true},
			{Name: "templateId", Kind: contracts.AttributeReference, Type: contracts.TypeReference, Nullable: true},
			{Name: "publishedRevision", Kind: contracts.AttributeSystem, Type: contracts.TypeInteger, Nullable: true},
			{Name: "draftRevision", Kind: contracts.AttributeSystem, Type: contracts.TypeInteger, Required: true},
			{Name: "generation", Kind: contracts.AttributeSystem, Type: contracts.TypeInteger, Required: true},
			{Name: "enabled", Kind: contracts.AttributeSystem, Type: contracts.TypeBoolean, Required: true},
			{Name: "credential", Kind: contracts.AttributeSystem, Type: contracts.TypeString, Required: true, Sensitive: true},
			{Name: "credentialOrigin", Kind: contracts.AttributeSystem, Type: contracts.TypeString, Required: true, Sensitive: true},
			{Name: "credentialVersion", Kind: contracts.AttributeSystem, Type: contracts.TypeInteger, Required: true},
		},
		Relations: []contracts.Relation{
			{Name: "owner", Target: "account", Kind: "one", Via: "owner_id"},
			{Name: "template", Target: entity, Kind: "one", Via: "template_id"},
		},
	}
}
