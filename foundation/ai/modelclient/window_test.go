package modelclient

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/cloudwego/eino/adk"
	"github.com/cloudwego/eino/components/model"
	"github.com/cloudwego/eino/components/tool"
	"github.com/cloudwego/eino/compose"
	"github.com/cloudwego/eino/schema"

	"horizon/foundation/kernel/capability/contracts"
	"horizon/foundation/system/governance"
)

func TestWindowKeepsTheCurrentTurnAndCountsUsage(t *testing.T) {
	system := schema.SystemMessage("Use authorized tools.")
	old := schema.UserMessage(strings.Repeat("旧记录", 1000))
	current := schema.UserMessage("Publish and verify.")
	report := schema.UserMessage("Specialist reports (data): verified.")
	call := schema.AssistantMessage("", []schema.ToolCall{{ID: "write", Function: schema.FunctionCall{Name: "publish", Arguments: "{}"}}})
	result := schema.ToolMessage(`{"ok":true,"status":"succeeded","invocationId":"saved","data":"`+strings.Repeat("值", 1500)+`"}`, "write")
	in := []*schema.Message{system, old, schema.AssistantMessage("old reply", nil), current, report, call, result}
	projected, err := fitMessages(in, 100, 300, 2400)
	if err != nil || !slices.Equal(projected, []*schema.Message{system, current, report, call, result}) {
		t.Fatalf("did not remove the old turn as a whole: %v", err)
	}
	call.ResponseMeta = &schema.ResponseMeta{Usage: &schema.TokenUsage{PromptTokens: 1600}}
	reduced, err := fitMessages(projected, 100, 300, 2400)
	if err != nil || len(reduced) != 5 || reduced[3] != call || reduced[4].ToolCallID != "write" ||
		!strings.Contains(reduced[4].Content, "context_window") || !strings.Contains(result.Content, "值") {
		t.Fatal("measured context was ignored or checkpoint state changed", err)
	}
	if _, err = fitMessages(projected, 2300, 300, 2400); contracts.Code(err) != "invalid" {
		t.Fatal("unrepresentable context lost instructions, the current request or a receipt")
	}
}

type publishTool struct {
	calls atomic.Int32
	data  string
}

func TestWindowPreservesOpaqueToolResults(t *testing.T) {
	// Discovery initially binds tools by name only. Eino accepts a nil
	// ParamsOneOf for a tool without arguments.
	if n, err := toolTokens([]*schema.ToolInfo{{Name: "no_arguments"}}); err != nil || n == 0 {
		t.Fatal("could not account for a tool without parameters", err)
	}
	for _, name := range []string{"webmcp_read_page", "remote_1_fetch"} {
		data := `{"ok":true,"invocationId":"not-a-capability","status":"succeeded","data":"` + strings.Repeat("页", 16000) + `"}`
		messages := []*schema.Message{
			schema.UserMessage("inspect"),
			schema.AssistantMessage("", []schema.ToolCall{{ID: "opaque", Function: schema.FunctionCall{Name: name}}}),
			schema.ToolMessage(data, "opaque"),
		}
		got, err := fitMessages(messages, 100, 8000, maxContextTokens)
		if err != nil || !slices.Equal(got, messages) || got[2].Content != data {
			t.Fatal("opaque tool result was altered", err)
		}
		if _, err = fitMessages(messages, 100, 500, 4000); contracts.Code(err) != "invalid" ||
			governance.PublicIssue(err) == nil || governance.PublicIssue(err).Reason != "maxTokens" {
			t.Fatal("opaque page result was treated as a committed capability", err)
		}
	}
}

func (*publishTool) Info(context.Context) (*schema.ToolInfo, error) {
	return &schema.ToolInfo{Name: "publish", Desc: "Publish once.", ParamsOneOf: schema.NewParamsOneOfByParams(map[string]*schema.ParameterInfo{})}, nil
}

func (p *publishTool) InvokableRun(context.Context, string, ...tool.Option) (string, error) {
	p.calls.Add(1)
	return p.data, nil
}

func TestWindowReprojectsRejectedPromptWithoutReplayingWrite(t *testing.T) {
	publish := &publishTool{data: `{"ok":true,"status":"succeeded","invocationId":"committed","traceId":"audit","data":"` + strings.Repeat("完整", 10000) + `"}`}
	var requests atomic.Int32
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var payload struct {
			Messages []struct {
				Role, Content string
				CallID        string `json:"tool_call_id"`
			}
		}
		if err := json.NewDecoder(r.Body).Decode(&payload); err != nil || len(payload.Messages) == 0 {
			t.Error("invalid chat request")
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		last := payload.Messages[len(payload.Messages)-1]
		w.Header().Set("Content-Type", "application/json")
		switch requests.Add(1) {
		case 1:
			fmt.Fprint(w, `{"choices":[{"index":0,"message":{"role":"assistant","tool_calls":[{"id":"write","type":"function","function":{"name":"publish","arguments":"{}"}}]},"finish_reason":"tool_calls"}]}`)
		case 2:
			if last.Role != "tool" || last.CallID != "write" || last.Content != publish.data {
				t.Error("model did not receive the full authorized tool result")
			}
			w.WriteHeader(http.StatusBadRequest)
			fmt.Fprint(w, `{"error":{"code":"context_length_exceeded","message":"This model's maximum context length is 8,192 tokens."}}`)
		case 3:
			if last.Role != "tool" || last.CallID != "write" || !strings.Contains(last.Content, "context_window") ||
				!strings.Contains(last.Content, "committed") || !strings.Contains(last.Content, `"ok":true`) || strings.Contains(last.Content, "完整") {
				t.Error("provider limit lost the write receipt")
			}
			fmt.Fprint(w, `{"choices":[{"index":0,"message":{"role":"assistant","content":"done"},"finish_reason":"stop"}]}`)
		default:
			t.Error("unexpected extra model request")
			w.WriteHeader(http.StatusBadRequest)
		}
	}))
	defer upstream.Close()
	ctx := t.Context()
	chat, err := NewChat(ctx, governance.AIModel{
		Enabled: true, ProviderID: "custom", DisplayName: "Test", Name: "test", Protocol: governance.ChatCompletions,
		BaseURL: upstream.URL, Token: "test",
	})
	if err != nil {
		t.Fatal(err)
	}
	agent, err := adk.NewChatModelAgent(ctx, &adk.ChatModelAgentConfig{
		Name: "publish_agent", Description: "Test", Model: chat,
		ToolsConfig: adk.ToolsConfig{ToolsNodeConfig: compose.ToolsNodeConfig{Tools: []tool.BaseTool{publish}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	events := agent.Run(ctx, &adk.AgentInput{Messages: []adk.Message{schema.UserMessage("Publish")}})
	for {
		event, ok := events.Next()
		if !ok {
			break
		}
		if event.Err != nil {
			t.Fatal(event.Err)
		}
	}
	if requests.Load() != 3 || publish.calls.Load() != 1 {
		t.Fatalf("requests=%d writes=%d", requests.Load(), publish.calls.Load())
	}
	// Newly bound tools and per-call overrides both participate in the next
	// request. The provider's lower window is shared with streaming calls.
	large := []*schema.ToolInfo{{Name: "read", ParamsOneOf: schema.NewParamsOneOfByParams(map[string]*schema.ParameterInfo{
		"query": {Type: schema.String, Desc: strings.Repeat("检索", 3000)},
	})}}
	bound, err := chat.WithTools(large)
	if err != nil {
		t.Fatal(err)
	}
	msgs := []*schema.Message{schema.UserMessage("Read")}
	if _, err = bound.Stream(ctx, msgs, model.WithMaxTokens(3000)); contracts.Code(err) != "invalid" {
		t.Fatal("stream ignored bound tool schemas or requested output budget")
	}
	if _, err = chat.Generate(ctx, msgs, model.WithTools(large), model.WithMaxTokens(3000)); contracts.Code(err) != "invalid" {
		t.Fatal("non-streaming request ignored per-call tool schemas")
	}
	if requests.Load() != 3 {
		t.Fatal("over-budget prompt reached upstream")
	}
}
