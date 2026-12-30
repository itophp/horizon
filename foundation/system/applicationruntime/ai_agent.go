package applicationruntime

import (
	"context"
	"encoding/json"
	"slices"
	"strings"

	"github.com/cloudwego/eino/components/tool"
	"github.com/cloudwego/eino/components/tool/utils"

	"horizon/foundation/ai/configuration"
	ar "horizon/foundation/kernel/applicationruntime"
	"horizon/foundation/kernel/capability/contracts"
	"horizon/foundation/kernel/capability/gateway"
)

func (m *Module) resolveComponentAgent(ctx context.Context, slot, ref, scene string) (*configuration.Agent, error) {
	if slot == "" && ref == "" {
		slot = "component:" + scene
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
	return nil, contracts.Problem("ai_agent_unbound")
}

func agentConfiguration(digest string, agent *configuration.Agent) string {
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

func (m *Module) componentReadTool(ctx context.Context, app ar.ApplicationV2, binding ar.DataSpec, run *componentRun, source ar.AIDataInput) (tool.BaseTool, error) {
	for _, provider := range app.Providers {
		if provider.ID != binding.Provider {
			continue
		}
		ref := provider.Capability.Name + "@" + provider.Capability.Version
		if !run.agent.AllTools && !slices.Contains(run.agent.Tools, ref) {
			return nil, contracts.Problem("forbidden")
		}
		if m.AgentTools == nil {
			return nil, contracts.Problem("unavailable")
		}
		allowed, err := m.AgentTools(ctx, []string{ref})
		if err != nil {
			return nil, err
		}
		if len(allowed) != 1 || !allowed[0].ReadOnly || !configuration.ManagedToolAllowed(allowed[0]) {
			return nil, contracts.Problem("forbidden")
		}
		name := allowed[0].ToolName()
		fields := strings.Join(source.Fields, ", ")
		read := func(ctx context.Context, recordID int64) (string, error) {
			id, ok := run.records[recordID]
			if !ok {
				return "", contracts.Invalid("runtime_ai_tool_record", "recordId", "")
			}
			record, err := m.readAIProvider(gateway.WithModelContext(ctx), app, binding, id, true)
			if err != nil {
				return "", err
			}
			rows, count, err := relatedAIFields(record, source.Fields)
			if err != nil {
				return "", err
			}
			data := map[string]any{"items": rows, "coverage": count}
			addFieldDefinitions(data, source.Fields, source.FieldDefinitions)
			raw, err := json.Marshal(data)
			if err != nil {
				return "", contracts.Invalid("runtime_encoding", "relatedRecords", "")
			}
			if len(raw) > 12*1024 {
				return "", contracts.Invalid("maxBytes", "relatedRecords", "12288")
			}
			run.coverage[recordID] = count
			if !slices.Contains(run.tools[recordID], ref) {
				run.tools[recordID] = append(run.tools[recordID], ref)
			}
			return string(raw), nil
		}
		// Only batch runs let the Agent choose among the authorized records.
		if !run.batch {
			return utils.InferTool(name, "Read "+source.Source+" for the current record. No arguments. Fields: "+fields, func(ctx context.Context, _ struct{}) (string, error) {
				return read(ctx, run.ids[0])
			})
		}
		return utils.InferTool(name, "Read "+source.Source+" for one recordId from the supplied records. Fields: "+fields, func(ctx context.Context, input struct {
			RecordID int64 `json:"recordId"`
		}) (string, error) {
			return read(ctx, input.RecordID)
		})
	}
	return nil, contracts.Invalid("runtime_provider_missing", "provider", "")
}
