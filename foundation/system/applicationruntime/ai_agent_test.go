package applicationruntime

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/cloudwego/eino/components/tool"

	"horizon/foundation/ai/attachment"
	"horizon/foundation/ai/configuration"
	ar "horizon/foundation/kernel/applicationruntime"
	"horizon/foundation/kernel/capability/contracts"
)

func TestRuntimeAIComponentAgentUsesOnlyRecordBoundToolAndFields(t *testing.T) {
	m, app := aiFixture(t)
	component, bindings := widgetAnalysisComponent(t)
	scenarios, err := ar.AIAnalyses(component)
	if err != nil {
		t.Fatal(err)
	}
	const slot = "component:widget.blockers"
	scenarios[0].Analysis.AgentSlot = slot
	component.Props["scenarios"] = scenarios
	const ref = "widget.task.list@1.0.0"
	def := m.Definitions[ref]
	def.Layer, def.Risk, def.Approval = contracts.LayerAtomic, contracts.RiskLow, contracts.ApprovalAuto
	m.Definitions[ref] = def
	agent := configuration.Agent{ID: "blockers", Version: 4, Tools: []string{ref}, MaxIterations: 5}
	m.ResolveAgent = func(_ context.Context, scope, pinned string) (configuration.Agent, bool, error) {
		if scope != slot || pinned != "" {
			t.Fatalf("untrusted scene binding: %q %q", scope, pinned)
		}
		return agent, true, nil
	}
	toolCalls := 0
	m.Invoke = func(_ context.Context, name, _ string, in contracts.Input, _ string) (*contracts.Result, error) {
		switch name {
		case "widget.get":
			return &contracts.Result{Status: contracts.StatusSucceeded, Data: map[string]any{"status": "active", "private": "omit"}}, nil
		case "widget.task.list":
			toolCalls++
			if in["projectId"] != 7 || in["page"] != 1 || in["pageSize"] != 20 {
				t.Fatalf("model changed read scope: %+v", in)
			}
			return &contracts.Result{Status: contracts.StatusSucceeded, Data: map[string]any{
				"items": []map[string]any{{"title": "Release", "status": "todo", "description": "private content"}}, "total": 23,
			}}, nil
		default:
			t.Fatalf("unexpected provider %q", name)
			return nil, nil
		}
	}
	agentCalls := 0
	m.GenerateAgent = func(ctx context.Context, actual configuration.Agent, _, data string, _ []attachment.Image, available []tool.BaseTool) (string, error) {
		agentCalls++
		if actual.Ref() != "blockers@4" || toolCalls != 0 || len(available) != 1 || strings.Contains(data, "private") {
			t.Fatalf("invalid scoped inputs: %s %s %d %d", actual.Ref(), data, toolCalls, len(available))
		}
		info, err := available[0].Info(ctx)
		if err != nil {
			t.Fatal(err)
		}
		params, err := info.ToJSONSchema()
		if err != nil || (params.Properties != nil && params.Properties.Len() != 0) {
			t.Fatalf("single-record tool must not request an ID: %+v %v", params, err)
		}
		reply, err := available[0].(tool.InvokableTool).InvokableRun(ctx, `{"projectId":9000,"recordId":9000}`)
		if err != nil || !strings.Contains(reply, "Release") || strings.Contains(reply, "private") {
			t.Fatalf("invalid tool projection: %s %v", reply, err)
		}
		return `{"summary":"Release is outstanding"}`, nil
	}
	input := contracts.Input{"sceneId": "widget-blockers", "recordId": 7}
	result, err := m.analyzeAI(t.Context(), app, component, bindings, input)
	if err != nil || toolCalls != 1 || agentCalls != 1 {
		t.Fatal(result, err, toolCalls, agentCalls)
	}
	payload, _ := json.Marshal(result.Data)
	if !strings.Contains(string(payload), `"coverage":{"analyzed":1,"total":23}`) {
		t.Fatal(string(payload))
	}
	m.AgentTools = func(context.Context, []string) ([]contracts.Definition, error) { return nil, nil }
	if _, err = m.analyzeAI(t.Context(), app, component, bindings, input); contracts.Code(err) != "forbidden" || agentCalls != 1 {
		t.Fatalf("revocation did not block the run: %v", err)
	}
	m.AgentTools = func(context.Context, []string) ([]contracts.Definition, error) {
		return []contracts.Definition{def}, nil
	}
	agent.Tools = nil
	if _, err = m.analyzeAI(t.Context(), app, component, bindings, input); contracts.Code(err) != "forbidden" || agentCalls != 1 {
		t.Fatalf("missing whitelist did not block the run: %v", err)
	}
}

func TestColumnAgentBatchScopeAndResultContract(t *testing.T) {
	m, app := aiFixture(t)
	component, bindings := widgetAnalysisComponent(t)
	scenes, err := ar.AIAnalyses(component)
	if err != nil {
		t.Fatal(err)
	}
	scene := scenes[0].Analysis
	component.Kind = "table-panel"
	component.Props = map[string]any{"columns": []any{map[string]any{"name": "risk", "labelKey": "risk", "display": "ai", "analysis": scene}}}
	input := contracts.Input{"sceneId": "risk", "recordIds": []any{7, 9}}
	calls, reads, lookups := 0, 0, 0
	m.ResolveAgent = func(_ context.Context, slot, ref string) (configuration.Agent, bool, error) {
		if slot != "component:table-column" || ref != "" {
			t.Fatalf("unexpected binding %s %s", slot, ref)
		}
		return configuration.Agent{ID: "batch", Version: 1, Tools: []string{"widget.task.list@1.0.0"}}, true, nil
	}
	m.Invoke = func(_ context.Context, name, _ string, in contracts.Input, _ string) (*contracts.Result, error) {
		switch name {
		case "widget.get":
			reads++
			return &contracts.Result{Status: contracts.StatusSucceeded, Data: map[string]any{"status": "active", "private": "redacted"}}, nil
		case "widget.task.list":
			lookups++
			if in["projectId"] != 9 {
				t.Fatalf("wrong scope %v", in)
			}
			return &contracts.Result{Status: contracts.StatusSucceeded, Data: map[string]any{"items": []any{}, "total": 0}}, nil
		}
		t.Fatal(name)
		return nil, nil
	}
	reply := `{"results":[{"recordId":9,"status":"succeeded","summary":"ok","label":"low"},{"recordId":7,"status":"insufficient","reason":"Missing date"}]}`
	m.GenerateAgent = func(ctx context.Context, _ configuration.Agent, _, data string, _ []attachment.Image, tools []tool.BaseTool) (string, error) {
		calls++
		if strings.Contains(data, "redacted") || strings.Count(data, "recordId") != 2 || len(tools) != 1 {
			t.Fatal(data, tools)
		}
		tool := tools[0].(tool.InvokableTool)
		info, err := tool.Info(ctx)
		if err != nil {
			t.Fatal(err)
		}
		params, err := info.ToJSONSchema()
		if err != nil || len(params.Required) != 1 || params.Required[0] != "recordId" {
			t.Fatalf("batch tool must require recordId: %+v %v", params, err)
		}
		before := lookups
		for _, args := range []string{`{}`, `{"recordId":77}`} {
			_, err := tool.InvokableRun(ctx, args)
			issue := contracts.IssueOf(err)
			if contracts.Code(err) != "invalid" || issue == nil || issue.Reason != "runtime_ai_tool_record" || issue.Field != "recordId" || lookups != before {
				t.Fatalf("invalid batch record reached the provider or lost its reason: %v, lookups=%d", err, lookups)
			}
		}
		if _, err := tool.InvokableRun(ctx, `{"recordId":9}`); err != nil {
			t.Fatal(err)
		}
		return reply, nil
	}
	out, err := m.analyzeAI(t.Context(), app, component, bindings, input)
	if err != nil || reads != 2 || calls != 1 || lookups != 1 {
		t.Fatalf("out=%v err=%v reads=%d calls=%d lookups=%d", out, err, reads, calls, lookups)
	}
	data, _ := json.Marshal(out.Data)
	var decoded map[string]any
	if err = json.Unmarshal(data, &decoded); err != nil {
		t.Fatal(err)
	}
	if err = m.AIEntries()[0].Definition.Output.ValidateValue(decoded); err != nil {
		t.Fatal(err, string(data))
	}
	rows := decoded["results"].([]any)
	if rows[0].(map[string]any)["tools"] == nil || rows[1].(map[string]any)["tools"] != nil {
		t.Fatal("incorrect tool attribution")
	}
	for _, bad := range []string{strings.Replace(reply, `"recordId":7`, `"recordId":9`, 1), strings.Replace(reply, `"recordId":7`, `"recordId":99`, 1), `{"results":[]}`, strings.Replace(reply, `"label":"low"`, `"label":"other"`, 1)} {
		reply = bad
		if _, err = m.analyzeAI(t.Context(), app, component, bindings, input); err == nil {
			t.Fatal("accepted invalid result", reply)
		}
	}
	input["recordIds"] = []any{7, 7}
	before := calls
	if _, err = m.analyzeAI(t.Context(), app, component, bindings, input); err == nil || calls != before {
		t.Fatal("duplicate inputs reached agent")
	}
}

func TestUnboundSceneDoesNotGenerate(t *testing.T) {
	m, app := aiFixture(t)
	component, bindings := widgetAnalysisComponent(t)
	m.ResolveAgent = func(context.Context, string, string) (configuration.Agent, bool, error) {
		return configuration.Agent{}, false, nil
	}
	if _, err := m.analyzeAI(t.Context(), app, component, bindings, contracts.Input{"sceneId": "widget-blockers", "recordId": 7}); contracts.Code(err) != "ai_agent_unbound" {
		t.Fatal(err)
	}
}

func TestStoredAIColumnDropsPreviousFieldAndToolSelections(t *testing.T) {
	var config tableColumnConfig
	if err := json.Unmarshal([]byte(`{"hidden":[],"columns":[{"id":"state","name":"State","kind":"ai","output":"text","agentRef":"review@2","prompt":"Check","fields":["obsolete"],"related":["$retired"]}]}`), &config); err != nil {
		t.Fatal(err)
	}
	column := config.Columns[0]
	if _, err := checkedTableColumn(column, ar.TableColumnPolicy{}); err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(config)
	if err != nil || strings.Contains(string(raw), "fields") || strings.Contains(string(raw), "related") || column.AgentRef != "review@2" || column.Prompt != "Check" {
		t.Fatalf("unexpected column after loading historical revision: %s %v", raw, err)
	}
}
