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
	m.GenerateAgent = func(ctx context.Context, actual configuration.Agent, _, data string, _ *attachment.Image, available []tool.BaseTool) (string, error) {
		agentCalls++
		if actual.Ref() != "blockers@4" || toolCalls != 0 || len(available) != 1 || strings.Contains(data, "private") {
			t.Fatalf("invalid scoped inputs: %s %s %d %d", actual.Ref(), data, toolCalls, len(available))
		}
		reply, err := available[0].(tool.InvokableTool).InvokableRun(ctx, `{"projectId":9000}`)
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
	agent.Tools = nil
	if _, err = m.analyzeAI(t.Context(), app, component, bindings, input); contracts.Code(err) != "forbidden" || agentCalls != 1 {
		t.Fatalf("missing whitelist did not block the run: %v", err)
	}
}
