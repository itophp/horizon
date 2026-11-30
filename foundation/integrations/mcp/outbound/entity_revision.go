package outbound

import "horizon/foundation/kernel/capability/contracts"

func revisionEntity() contracts.Entity {
	return contracts.Entity{
		Name: "mcp_connection_revision", Domain: "mcp", Table: "mcp_connection_revisions", Key: "id",
		Description: "A candidate or immutable published external MCP connection revision.",
		Attributes: []contracts.Attribute{
			{Name: "id", Kind: contracts.AttributeSystem, Type: contracts.TypeInteger, Required: true},
			{Name: "connectionId", Kind: contracts.AttributeReference, Type: contracts.TypeReference, Required: true},
			{Name: "revision", Kind: contracts.AttributeSystem, Type: contracts.TypeInteger, Required: true},
			{Name: "endpoint", Kind: contracts.AttributeBusiness, Type: contracts.TypeString, Required: true},
			{Name: "transport", Kind: contracts.AttributeBusiness, Type: contracts.TypeEnum, Required: true, Enum: []string{"streamable_http", "sse"}},
			{Name: "protocolPolicy", Kind: contracts.AttributeBusiness, Type: contracts.TypeEnum, Required: true, Enum: []string{"auto", "modern", "legacy"}},
			{Name: "protocolVersion", Kind: contracts.AttributeSystem, Type: contracts.TypeString, Required: true},
			{Name: "sessionMode", Kind: contracts.AttributeSystem, Type: contracts.TypeEnum, Required: true, Enum: []string{"unprobed", "stateful", "stateless"}},
			{Name: "manifest", Kind: contracts.AttributeSystem, Type: contracts.TypeJSON, Required: true, Shape: "array", Sensitive: true},
			{Name: "approved", Kind: contracts.AttributeSystem, Type: contracts.TypeJSON, Required: true, Shape: "array", Sensitive: true},
			{Name: "probeDigest", Kind: contracts.AttributeSystem, Type: contracts.TypeString, Required: true},
			{Name: "probeCredentialVersion", Kind: contracts.AttributeSystem, Type: contracts.TypeInteger, Required: true},
			{Name: "released", Kind: contracts.AttributeSystem, Type: contracts.TypeBoolean, Required: true},
			{Name: "templateRevision", Kind: contracts.AttributeSystem, Type: contracts.TypeInteger, Nullable: true},
		},
		Relations: []contracts.Relation{{Name: "connection", Target: entity, Kind: "one", Via: "connection_id", Required: true}},
	}
}
