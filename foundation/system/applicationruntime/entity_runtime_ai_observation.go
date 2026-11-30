package applicationruntime

import "horizon/foundation/kernel/capability/contracts"

func runtimeAIObservationEntity() contracts.Entity {
	return contracts.Entity{
		Name: aiObservationEntity, Domain: "runtime", Table: "runtime_ai_observations", Key: "invocationId",
		Attributes: []contracts.Attribute{
			{Name: "tenantId", Kind: contracts.AttributeSystem, Type: contracts.TypeString, Required: true},
			{Name: "invocationId", Kind: contracts.AttributeReference, Type: contracts.TypeString, Required: true},
			{Name: "applicationId", Kind: contracts.AttributeSystem, Type: contracts.TypeString, Required: true},
			{Name: "pageId", Kind: contracts.AttributeSystem, Type: contracts.TypeString, Required: true},
			{Name: "componentId", Kind: contracts.AttributeSystem, Type: contracts.TypeString, Required: true},
			{Name: "componentKind", Kind: contracts.AttributeSystem, Type: contracts.TypeEnum, Enum: []string{"form", "detail", "column"}, Required: true},
			{Name: "sceneId", Kind: contracts.AttributeSystem, Type: contracts.TypeString, Required: true},
			{Name: "configurationVersion", Kind: contracts.AttributeSystem, Type: contracts.TypeString, Required: true},
			{Name: "phase", Kind: contracts.AttributeSystem, Type: contracts.TypeString, Required: true},
			{Name: "outcome", Kind: contracts.AttributeSystem, Type: contracts.TypeString, Required: true},
			{Name: "model", Kind: contracts.AttributeSystem, Type: contracts.TypeString, Required: true},
			{Name: "modelConfiguration", Kind: contracts.AttributeSystem, Type: contracts.TypeString, Required: true},
			{Name: "modelDurationMs", Kind: contracts.AttributeSystem, Type: contracts.TypeInteger, Required: true},
			{Name: "promptTokens", Kind: contracts.AttributeSystem, Type: contracts.TypeInteger},
			{Name: "completionTokens", Kind: contracts.AttributeSystem, Type: contracts.TypeInteger},
			{Name: "submitCapability", Kind: contracts.AttributeSystem, Type: contracts.TypeString, Required: true},
			{Name: "submitVersion", Kind: contracts.AttributeSystem, Type: contracts.TypeString, Required: true},
			{Name: "suggestedFields", Kind: contracts.AttributeSystem, Type: contracts.TypeString, Required: true},
			{Name: "feedback", Kind: contracts.AttributeBusiness, Type: contracts.TypeJSON, Shape: "object", Required: true},
		},
	}
}
