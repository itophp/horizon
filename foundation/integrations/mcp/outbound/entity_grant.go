package outbound

import "horizon/foundation/kernel/capability/contracts"

func grantEntity() contracts.Entity {
	return contracts.Entity{
		Name: "mcp_connection_grant", Domain: "mcp", Table: "mcp_connection_grants", Key: "id",
		Description: "An account's authorization to use a tenant-owned external MCP connection.",
		Attributes: []contracts.Attribute{
			{Name: "id", Kind: contracts.AttributeSystem, Type: contracts.TypeInteger, Required: true},
			{Name: "connectionId", Kind: contracts.AttributeReference, Type: contracts.TypeReference, Required: true},
			{Name: "accountId", Kind: contracts.AttributeReference, Type: contracts.TypeReference, Required: true},
		},
		Relations: []contracts.Relation{
			{Name: "connection", Target: entity, Kind: "one", Via: "connection_id", Required: true},
			{Name: "account", Target: "account", Kind: "one", Via: "account_id", Required: true},
		},
	}
}
