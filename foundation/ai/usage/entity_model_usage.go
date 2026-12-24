package usage

import "horizon/foundation/kernel/capability/contracts"

func Entities() []contracts.Entity {
	system := func(name string, kind contracts.AttributeType, required bool) contracts.Attribute {
		return contracts.Attribute{Name: name, Kind: contracts.AttributeSystem, Type: kind, Required: required}
	}
	return []contracts.Entity{{
		Name: "ai_model_usage", Domain: "aiUsage", Table: "ai_model_usage", Key: "id",
		Description: "Metadata and provider-reported usage for one outbound AI model request.",
		Attributes: []contracts.Attribute{
			system("id", contracts.TypeUUID, true),
			system("accountId", contracts.TypeInteger, true), system("departmentId", contracts.TypeInteger, true),
			system("identityBindingId", contracts.TypeString, true), system("organizationId", contracts.TypeInteger, true), system("portal", contracts.TypeString, true),
			system("agent", contracts.TypeString, true), system("agentVersion", contracts.TypeString, true),
			system("agentSource", contracts.TypeString, true), system("purpose", contracts.TypeString, true),
			system("origin", contracts.TypeString, true), system("scene", contracts.TypeString, true),
			system("runRef", contracts.TypeString, true), system("sessionRef", contracts.TypeString, true), system("invocationId", contracts.TypeString, true),
			system("provider", contracts.TypeString, true), system("model", contracts.TypeString, true),
			system("modelConfiguration", contracts.TypeString, true), system("startedAt", contracts.TypeTimestamp, true),
			system("finishedAt", contracts.TypeTimestamp, false),
			{Name: "status", Kind: contracts.AttributeSystem, Type: contracts.TypeEnum, Required: true,
				Enum: []string{"running", "succeeded", "failed", "cancelled", "incomplete"}},
			system("inputTokens", contracts.TypeInteger, false), system("outputTokens", contracts.TypeInteger, false),
			system("totalTokens", contracts.TypeInteger, false), system("cachedTokens", contracts.TypeInteger, false),
			system("reasoningTokens", contracts.TypeInteger, false), system("httpStatus", contracts.TypeInteger, false),
		},
	}}
}
