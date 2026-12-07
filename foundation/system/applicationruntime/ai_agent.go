package applicationruntime

import (
	"context"
	"encoding/json"
	"slices"

	"github.com/cloudwego/eino/components/tool"
	"github.com/cloudwego/eino/components/tool/utils"

	"horizon/foundation/ai/configuration"
	ar "horizon/foundation/kernel/applicationruntime"
	"horizon/foundation/kernel/capability/contracts"
	"horizon/foundation/kernel/capability/gateway"
)

func (m *Module) resolveComponentAgent(ctx context.Context, slot, ref string) (*configuration.Agent, error) {
	if slot == "" && ref == "" {
		return nil, nil
	}
	if m.ResolveAgent == nil {
		return nil, contracts.Problem("unavailable")
	}
	agent, found, err := m.ResolveAgent(ctx, slot, ref)
	if err != nil {
		return nil, err
	}
	if found {
		return &agent, nil
	}
	if ref != "" {
		return nil, contracts.Problem("not_found")
	}
	return nil, nil
}

func agentConfiguration(digest string, agent *configuration.Agent) string {
	if agent == nil {
		return digest
	}
	return digest + ":" + agent.Ref()
}

func relatedAIFields(record map[string]any, fields []string) ([]map[string]any, *ar.AICoverage, error) {
	items, ok := record["items"].([]any)
	total, valid := record["total"].(float64)
	if !ok || !valid || len(items) > 20 || total < float64(len(items)) {
		return nil, nil, contracts.Invalid("runtime_related_page", "items", "")
	}
	rows := make([]map[string]any, 0, len(items))
	for _, item := range items {
		row, ok := item.(map[string]any)
		if !ok {
			return nil, nil, contracts.Invalid("type", "items[]", "object")
		}
		rows = append(rows, aiFields(row, fields))
	}
	return rows, &ar.AICoverage{Analyzed: len(rows), Total: int(total)}, nil
}

func (m *Module) componentReadTool(app ar.ApplicationV2, binding ar.DataSpec, id any, source ar.AIDataInput, agent configuration.Agent, coverage **ar.AICoverage) (tool.BaseTool, error) {
	for _, provider := range app.Providers {
		if provider.ID != binding.Provider {
			continue
		}
		ref := provider.Capability.Name + "@" + provider.Capability.Version
		definition, ok := m.Definitions[ref]
		if !ok || !configuration.ManagedToolAllowed(definition) || (!agent.AllTools && !slices.Contains(agent.Tools, ref)) {
			return nil, contracts.Problem("forbidden")
		}
		// The model can choose to read the component's related records, but
		// the provider inputs and output fields belong to the published scene.
		return utils.InferTool(definition.ToolName(), "Read the configured related records for this component action.", func(ctx context.Context, _ *struct{}) (string, error) {
			record, err := m.readAIProvider(gateway.WithModelContext(ctx), app, binding, id, true)
			if err != nil {
				return "", err
			}
			rows, count, err := relatedAIFields(record, source.Fields)
			if err != nil {
				return "", err
			}
			raw, err := json.Marshal(map[string]any{"items": rows, "coverage": count})
			if err != nil {
				return "", contracts.Invalid("runtime_encoding", "relatedRecords", "")
			}
			if len(raw) > 12*1024 {
				return "", contracts.Invalid("maxBytes", "relatedRecords", "12288")
			}
			*coverage = count
			return string(raw), nil
		})
	}
	return nil, contracts.Invalid("runtime_provider_missing", "provider", "")
}
