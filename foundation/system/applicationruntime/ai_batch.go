package applicationruntime

import (
	"context"
	"maps"
	"strings"

	"github.com/cloudwego/eino/components/tool"
	"horizon/foundation/ai/configuration"
	ar "horizon/foundation/kernel/applicationruntime"
	"horizon/foundation/kernel/capability/contracts"
)

const columnBatchLimit = 20

// Each component run owns the authorized record set and all tool observations.
// Tool execution is sequential in the component ADK runner.
type componentRun struct {
	agent    *configuration.Agent
	ids      []int64
	records  map[int64]any
	tools    map[int64][]string
	coverage map[int64]*ar.AICoverage
	batch    bool
}

func newComponentRun(in contracts.Input) (*componentRun, error) {
	single, one := in["recordId"]
	ids, many := in["recordIds"].([]any)
	if one == many {
		return nil, contracts.Invalid("runtime_ai_records", "recordIds", "")
	}
	if one {
		ids = []any{single}
	}
	run := &componentRun{records: map[int64]any{}, tools: map[int64][]string{}, coverage: map[int64]*ar.AICoverage{}, batch: many}
	for _, v := range ids {
		id := aiInteger(contracts.Input{"id": v}, "id")
		if id <= 0 {
			return nil, contracts.Invalid("minimum", "recordId", "1")
		}
		if _, ok := run.records[id]; ok {
			return nil, contracts.Invalid("duplicate", "recordIds", "")
		}
		run.ids = append(run.ids, id)
		run.records[id] = v
	}
	return run, nil
}

func (m *Module) relatedTools(ctx context.Context, app ar.ApplicationV2, bindings map[string]ar.DataSpec, run *componentRun, sources []ar.AIDataInput) ([]tool.BaseTool, error) {
	var available []tool.BaseTool
	for _, source := range sources {
		bound, err := m.componentReadTool(ctx, app, bindings[source.Source], run, source)
		if err != nil {
			return nil, err
		}
		available = append(available, bound)
	}
	return available, nil
}

func addFieldDefinitions(data map[string]any, fields []string, definitions map[string]string) {
	selected := map[string]string{}
	for _, key := range fields {
		if description := definitions[key]; description != "" {
			selected[key] = description
		}
	}
	if len(selected) > 0 {
		data["fieldDefinitions"] = selected
	}
}

func columnIO(properties map[string]*contracts.Schema, single *contracts.Schema) *contracts.Schema {
	properties["recordIds"] = contracts.Array(contracts.Int(1, 1<<53-1), 1, columnBatchLimit)
	single.Properties["agentRef"] = contracts.Str(1, 100)
	single.Properties["tools"] = contracts.Array(contracts.Str(1, 200), 0, 100)
	row := maps.Clone(single.Properties)
	row["recordId"] = contracts.Int(1, 1<<53-1)
	row["status"] = contracts.Enum("succeeded", "insufficient")
	row["reason"] = contracts.Str(1, 1200)
	batch := contracts.Object(map[string]*contracts.Schema{"results": contracts.Array(contracts.Object(row, "recordId", "status", "agentRef"), 1, columnBatchLimit)}, "results")
	return &contracts.Schema{AnyOf: []*contracts.Schema{single, batch}}
}

func (run *componentRun) annotate(id int64, item map[string]any) {
	item["agentRef"] = run.agent.Ref()
	if tools := run.tools[id]; len(tools) > 0 {
		item["tools"] = tools
	}
	if count := run.coverage[id]; count != nil {
		item["coverage"] = map[string]any{"analyzed": count.Analyzed, "total": count.Total}
	}
}

func (m *Module) runAnalysis(ctx context.Context, run *componentRun, prompt, locale string, data map[string]any, row *contracts.Schema, available []tool.BaseTool) (contracts.Output, error) {
	schema := row
	if run.batch {
		props := maps.Clone(row.Properties)
		props["recordId"] = contracts.Int(1, 1<<53-1)
		props["status"] = contracts.Enum("succeeded", "insufficient")
		props["reason"] = contracts.Str(1, 1200)
		schema = contracts.Object(map[string]*contracts.Schema{"results": contracts.Array(contracts.Object(props, "recordId", "status"), len(run.ids), len(run.ids))}, "results")
		prompt += "\nAnalyze these records together. Return exactly one result per input recordId. For succeeded include " + strings.Join(row.Required, ", ") + ". For insufficient return only recordId, status and reason. Keep evidence specific to its record."
	}
	result, err := m.generateAIWithAgent(ctx, prompt, locale, data, schema, nil, run.agent, available)
	if err != nil {
		return contracts.Output{}, err
	}
	if run.batch {
		seen := map[int64]bool{}
		for _, raw := range result["results"].([]any) {
			item := raw.(map[string]any)
			id := aiInteger(item, "recordId")
			if _, ok := run.records[id]; !ok || seen[id] {
				return contracts.Output{}, contracts.Invalid("runtime_ai_records", "results.recordId", "")
			}
			seen[id] = true
			if item["status"] == "insufficient" {
				reason, _ := item["reason"].(string)
				if len(item) != 3 || strings.TrimSpace(reason) == "" {
					return contracts.Output{}, contracts.Invalid("runtime_analysis_output", "results.reason", "")
				}
			} else {
				value := maps.Clone(item)
				delete(value, "recordId")
				delete(value, "status")
				if err := row.Validate(value); err != nil {
					return contracts.Output{}, err
				}
				if err := checkAnalysisText(value); err != nil {
					return contracts.Output{}, err
				}
			}
			run.annotate(id, item)
		}
	} else {
		if err := checkAnalysisText(result); err != nil {
			return contracts.Output{}, err
		}
		if row.Properties["summary"] != nil {
			result["status"] = "succeeded"
		}
		run.annotate(run.ids[0], result)
	}
	return contracts.Output{Data: result, Summary: "Runtime analysis completed"}, nil
}

func checkAnalysisText(item map[string]any) error {
	for _, key := range []string{"value", "summary"} {
		if text, ok := item[key].(string); ok && strings.TrimSpace(text) == "" {
			return contracts.Invalid("required", "result."+key, "")
		}
	}
	return nil
}
