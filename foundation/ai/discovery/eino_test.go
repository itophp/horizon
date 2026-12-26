package discovery

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/cloudwego/eino/adk"
	"github.com/cloudwego/eino/components/model"
	"github.com/cloudwego/eino/components/tool"
	"github.com/cloudwego/eino/compose"
	"github.com/cloudwego/eino/schema"
)

type script struct{ turn int }

func (s *script) WithTools([]*schema.ToolInfo) (model.ToolCallingChatModel, error) { return s, nil }
func (s *script) Generate(_ context.Context, msgs []*schema.Message, opts ...model.Option) (*schema.Message, error) {
	s.turn++
	active := map[string]bool{}
	for _, info := range model.GetCommonOptions(&model.Options{}, opts...).Tools {
		if info.ParamsOneOf == nil {
			return nil, fmt.Errorf("dispatch stub leaked to model: %s", info.Name)
		}
		active[info.Name] = true
	}
	const target = "record_read018"
	if !active[searchName] || active[target] != (s.turn > 1) || active["record_read019"] {
		return nil, fmt.Errorf("turn %d: wrong model projection %v", s.turn, active)
	}
	results := map[string]string{}
	for _, m := range msgs {
		if m.Role == schema.System && strings.Contains(m.Content, "record_read") {
			return nil, fmt.Errorf("system prompt enumerated tools")
		}
		if m.Role == schema.Tool {
			results[m.ToolCallID] = m.Content
		}
	}
	call := func(id, name, args string) schema.ToolCall {
		return schema.ToolCall{ID: id, Type: "function", Function: schema.FunctionCall{Name: name, Arguments: args}}
	}
	switch s.turn {
	case 1:
		return schema.AssistantMessage("", []schema.ToolCall{
			call("find", searchName, `{"query":"record.read018@1.0.0"}`),
			call("guessed", target, "{}"),
			call("absent", "not_a_real_tool", "{}"),
		}), nil
	case 2:
		if results["guessed"] != notLoaded || results["absent"] != notLoaded || !strings.Contains(results["find"], target) {
			return nil, fmt.Errorf("wrong same-turn results: %v", results)
		}
		return schema.AssistantMessage("", []schema.ToolCall{call("loaded", target, "{}")}), nil
	case 3:
		if results["loaded"] != `{"ok":true}` {
			return nil, fmt.Errorf("missing authorized execution: %v", results)
		}
		return schema.AssistantMessage("done", nil), nil
	default:
		return nil, fmt.Errorf("unexpected turn")
	}
}
func (s *script) Stream(ctx context.Context, msgs []*schema.Message, opts ...model.Option) (*schema.StreamReader[*schema.Message], error) {
	message, err := s.Generate(ctx, msgs, opts...)
	if err != nil {
		return nil, err
	}
	return schema.StreamReaderFromArray([]*schema.Message{message}), nil
}

func TestEinoControlsBothProjectionAndExecution(t *testing.T) {
	for _, stream := range []bool{false, true} {
		t.Run(fmt.Sprintf("stream=%t", stream), func(t *testing.T) {
			ctx := t.Context()
			chat := &script{}
			all := catalog(23)
			cfg := &adk.ChatModelAgentConfig{Name: "test_agent", Description: "Test discovery", Model: chat, ToolsConfig: adk.ToolsConfig{ToolsNodeConfig: compose.ToolsNodeConfig{Tools: all}}}
			if err := Configure(ctx, cfg, Options{}); err != nil {
				t.Fatal(err)
			}
			agent, err := adk.NewChatModelAgent(ctx, cfg)
			if err != nil {
				t.Fatal(err)
			}
			it := agent.Run(ctx, &adk.AgentInput{Messages: []adk.Message{schema.UserMessage("help")}, EnableStreaming: stream})
			for {
				event, ok := it.Next()
				if !ok {
					break
				}
				if event.Err != nil {
					t.Fatal(event.Err)
				}
				if event.Output != nil && event.Output.MessageOutput != nil {
					if _, err := event.Output.MessageOutput.GetMessage(); err != nil {
						t.Fatal(err)
					}
				}
			}
			if chat.turn != 3 || all[18].(*counted).calls.Load() != 1 {
				t.Fatalf("turns=%d executions=%d", chat.turn, all[18].(*counted).calls.Load())
			}
		})
	}
}

type waitScript struct{ turn int }

func (s *waitScript) WithTools([]*schema.ToolInfo) (model.ToolCallingChatModel, error) { return s, nil }
func (s *waitScript) Generate(_ context.Context, msgs []*schema.Message, _ ...model.Option) (*schema.Message, error) {
	s.turn++
	call := func(id, name string) schema.ToolCall {
		return schema.ToolCall{ID: id, Type: "function", Function: schema.FunctionCall{Name: name, Arguments: "{}"}}
	}
	switch s.turn {
	case 1:
		return schema.AssistantMessage("", []schema.ToolCall{call("race", "record_write"), call("ask", "record_ask")}), nil
	case 2:
		return schema.AssistantMessage("", []schema.ToolCall{call("later", "record_write"), call("view", "record_view")}), nil
	case 3:
		got := map[string]string{}
		for _, msg := range msgs {
			if msg.Role == schema.Tool {
				got[msg.ToolCallID] = msg.Content
			}
		}
		if !strings.Contains(got["race"], "task_waiting") || !strings.Contains(got["later"], "task_waiting") || got["ask"] != `{"ok":true}` || got["view"] != `{"ok":true}` {
			return nil, fmt.Errorf("unexpected dispatch: %v", got)
		}
		return schema.AssistantMessage("waiting", nil), nil
	default:
		return nil, fmt.Errorf("unexpected additional round")
	}
}
func (s *waitScript) Stream(ctx context.Context, msgs []*schema.Message, opts ...model.Option) (*schema.StreamReader[*schema.Message], error) {
	m, err := s.Generate(ctx, msgs, opts...)
	if err != nil {
		return nil, err
	}
	return schema.StreamReaderFromArray([]*schema.Message{m}), nil
}

func TestOwnerDecisionBlocksConcurrentAndLaterWrites(t *testing.T) {
	for _, stream := range []bool{false, true} {
		t.Run(fmt.Sprintf("stream=%t", stream), func(t *testing.T) {
			ask := &counted{d: capability("record.ask", "record", false, "选择")}
			write := &counted{d: capability("record.write", "record", false, "提交")}
			read := &counted{d: capability("record.view", "record", true, "查看")}
			chat := &waitScript{}
			cfg := &adk.ChatModelAgentConfig{Name: "decision_test", Description: "Test a wait", Model: chat, ToolsConfig: adk.ToolsConfig{ToolsNodeConfig: compose.ToolsNodeConfig{Tools: []tool.BaseTool{ask, write, read}}}}
			if err := Configure(t.Context(), cfg, Options{WaitForOwner: ask.d.Key()}); err != nil {
				t.Fatal(err)
			}
			agent, err := adk.NewChatModelAgent(t.Context(), cfg)
			if err != nil {
				t.Fatal(err)
			}
			it := agent.Run(t.Context(), &adk.AgentInput{Messages: []adk.Message{schema.UserMessage("pick")}, EnableStreaming: stream})
			for {
				e, ok := it.Next()
				if !ok {
					break
				}
				if e.Err != nil {
					t.Fatal(e.Err)
				}
				if e.Output != nil && e.Output.MessageOutput != nil {
					if _, err = e.Output.MessageOutput.GetMessage(); err != nil {
						t.Fatal(err)
					}
				}
			}
			if chat.turn != 3 || write.calls.Load() != 0 || ask.calls.Load() != 1 || read.calls.Load() != 1 {
				t.Fatal("a write could race the decision")
			}
		})
	}
}
