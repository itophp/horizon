package applicationruntime

import (
	"context"
	"maps"
	"slices"
	"strings"

	"horizon/foundation/ai/usage"
	"horizon/foundation/kernel/capability/contracts"
	"horizon/foundation/kernel/capability/gateway"
	"horizon/foundation/system/identity"
	"horizon/internal/repository/dbgen"
)

const columnDraftPrompt = `Draft one AI table column configuration from sourceText. Do not evaluate a row.
Write a short column name and a reusable prompt for the Agent that will evaluate each row later.
Refer only to supplied fields and their definitions. Do not invent field names or record values.
Use output "text" for a short answer and omit labels. For classification use output "label" and provide distinct single-line labels.
If there is no usable column request, return an empty object.`

func (m *Module) suggestTableColumn(ctx context.Context, in contracts.Input) (contracts.Output, error) {
	p, err := identity.Current(ctx)
	if err != nil {
		return contracts.Output{}, err
	}
	if p.Account.ID <= 0 || !p.Can(aiPermission) {
		return contracts.Output{}, contracts.Problem("forbidden")
	}
	if m.Pool == nil {
		return contracts.Output{}, contracts.Problem("unavailable")
	}
	target, err := m.tableColumnTarget(ctx, dbgen.New(m.Pool), p, in)
	if err != nil {
		return contracts.Output{}, err
	}
	data := map[string]any{"sourceText": in["sourceText"]}
	if ai := target.policy.AI; ai != nil {
		if !target.canGenerate(p) {
			return contracts.Output{}, contracts.Problem("forbidden")
		}
		data["fields"] = ai.Fields
		addFieldDefinitions(data, ai.Fields, ai.FieldDefinitions)
	} else {
		data["fields"] = slices.Sorted(maps.Keys(target.policy.Formula))
	}
	agent, err := m.resolveComponentAgent(ctx, "", "", "form-assistant")
	if err != nil {
		return contracts.Output{}, err
	}
	const scene = "ai-column-settings"
	ctx = usage.WithAttribution(ctx, usage.Attribution{Origin: "component", Scene: target.app.ID + "/" + target.key.PageID + "/" + target.key.ComponentID + "/" + scene})
	gateway.ObserveAIComponent(ctx, gateway.AIComponent{
		ApplicationID: target.app.ID, PageID: target.key.PageID, ComponentID: in["componentId"].(string),
		Kind: "form", SceneID: scene, ConfigurationVersion: agentConfiguration(target.app.DefinitionDigest, agent),
	})
	fields := tableColumnSchema().Properties
	draft := contracts.Object(map[string]*contracts.Schema{
		"name": fields["name"], "output": contracts.Enum("text", "label"), "prompt": fields["prompt"], "labels": fields["labels"],
	}, "name", "output", "prompt")
	schema := &contracts.Schema{Type: "object", AnyOf: []*contracts.Schema{draft, contracts.Object(nil)}}
	result, err := m.generateAIWithAgent(ctx, columnDraftPrompt, aiLocale(in), data, schema, nil, agent, nil)
	if err != nil {
		return contracts.Output{}, err
	}
	suggestions := []any{}
	if len(result) != 0 {
		var column dynamicTableColumn
		if err := contracts.Bind(result, &column); err != nil {
			return contracts.Output{}, err
		}
		if strings.TrimSpace(column.Name) == "" {
			return contracts.Output{}, contracts.Invalid("runtime_column_identity", "columns.name", "")
		}
		if err := checkAIColumn(column, target.policy); err != nil {
			return contracts.Output{}, err
		}
		for _, field := range []string{"name", "output", "prompt"} {
			suggestions = append(suggestions, map[string]any{"field": field, "value": result[field]})
		}
		if column.Output == "label" {
			suggestions = append(suggestions, map[string]any{"field": "labels", "value": strings.Join(column.Labels, "\n")})
		}
	}
	return contracts.Output{Data: map[string]any{"suggestions": suggestions}}, nil
}
