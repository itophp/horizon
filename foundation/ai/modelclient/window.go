package modelclient

import (
	"context"
	"encoding/json"
	"errors"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"

	"github.com/cloudwego/eino-ext/components/model/openai"
	"github.com/cloudwego/eino/components"
	"github.com/cloudwego/eino/components/model"
	"github.com/cloudwego/eino/schema"

	"horizon/foundation/ai/tools"
	"horizon/foundation/kernel/capability/contracts"
)

const maxContextTokens = 1_000_000

// Eino binds a new tool projection on each turn. Keep the learned window local
// to this model instance and its bindings, never shared across runs or tenants.
type windowChat struct {
	model.ToolCallingChatModel
	window *atomic.Int64
	bound  []*schema.ToolInfo
}

func (m *windowChat) GetType() string {
	name, _ := components.GetType(m.ToolCallingChatModel)
	return name
}

func (m *windowChat) IsCallbacksEnabled() bool {
	return components.IsCallbacksEnabled(m.ToolCallingChatModel)
}

func (m *windowChat) WithTools(in []*schema.ToolInfo) (model.ToolCallingChatModel, error) {
	bound, err := m.ToolCallingChatModel.WithTools(in)
	if err != nil {
		return nil, err
	}
	return &windowChat{ToolCallingChatModel: bound, window: m.window, bound: in}, nil
}

func (m *windowChat) Generate(ctx context.Context, in []*schema.Message, opts ...model.Option) (*schema.Message, error) {
	return withWindow(m, ctx, in, opts, m.ToolCallingChatModel.Generate)
}

func (m *windowChat) Stream(ctx context.Context, in []*schema.Message, opts ...model.Option) (*schema.StreamReader[*schema.Message], error) {
	return withWindow(m, ctx, in, opts, m.ToolCallingChatModel.Stream)
}

// OpenAI-compatible endpoints can expose a smaller limit only on rejection.
// Only a rejected prompt may be re-projected once. Never re-run an agent,
// replay a tool, retry an ambiguous transport failure or restart a stream.
var providerWindow = regexp.MustCompile(`(?i)(?:maximum context length|context window)(?: is| of|:)?\s*([0-9][0-9,]*)\s*tokens`)

func withWindow[T any](m *windowChat, ctx context.Context, in []*schema.Message, opts []model.Option,
	send func(context.Context, []*schema.Message, ...model.Option) (T, error)) (T, error) {
	var zero T
	options := model.GetCommonOptions(&model.Options{Tools: m.bound}, opts...)
	definitions, err := toolTokens(options.Tools)
	if err != nil {
		return zero, err
	}
	limit := int(m.window.Load())
	project := func() ([]*schema.Message, error) {
		// Explicit workflow generation budgets take precedence. For a model
		// default leave headroom without overriding the provider's output cap.
		output := min(8192, max(1, limit/8))
		if options.MaxTokens != nil && *options.MaxTokens > 0 {
			output = *options.MaxTokens
		}
		return fitMessages(in, definitions, output, limit)
	}
	messages, err := project()
	if err != nil {
		return zero, err
	}
	result, err := send(ctx, messages, opts...)
	var api *openai.APIError
	if !errors.As(err, &api) || api.HTTPStatusCode != 400 || ctx.Err() != nil {
		return result, err
	}
	match := providerWindow.FindStringSubmatch(api.Message)
	if match == nil {
		return result, err
	}
	smaller, parseErr := strconv.Atoi(strings.ReplaceAll(match[1], ",", ""))
	if parseErr != nil || smaller < 1 || smaller >= limit {
		return result, err
	}
	m.window.CompareAndSwap(int64(limit), int64(smaller))
	limit = int(m.window.Load())
	reduced, fitErr := project()
	if fitErr != nil {
		return zero, fitErr
	}
	if slices.EqualFunc(messages, reduced, func(a, b *schema.Message) bool {
		return a == b || a != nil && b != nil && a.Content == b.Content && a.ToolCallID == b.ToolCallID
	}) {
		return zero, contracts.Invalid("maxTokens", "messages", strconv.Itoa(limit))
	}
	return send(ctx, reduced, opts...)
}

// Estimate only the material sent to the provider. Like Eino's reduction
// middleware use four English characters per token, counting CJK, punctuation
// and numeric groups separately. Tokenizers differ, so prefer reported usage
// for a measured prefix when it is higher than the estimate.
func textTokens(text string) int {
	total, letters, digits := 0, 0, 0
	for _, r := range text {
		switch {
		case 'a' <= r && r <= 'z' || 'A' <= r && r <= 'Z':
			if letters%4 == 0 {
				total++
			}
			letters++
			digits = 0
		case '0' <= r && r <= '9':
			if digits%3 == 0 {
				total++
			}
			digits++
			letters = 0
		default:
			total++
			letters, digits = 0, 0
		}
	}
	return total
}

func toolTokens(in []*schema.ToolInfo) (int, error) {
	n := 0
	for _, info := range in {
		if info == nil {
			return 0, contracts.Invalid("tool_parameters_schema", "tools.parameters", "")
		}
		doc, err := info.ParamsOneOf.ToJSONSchema()
		if err != nil {
			return 0, err
		}
		raw, err := json.Marshal(doc)
		if err != nil {
			return 0, err
		}
		n += 16 + textTokens(info.Name) + textTokens(info.Desc) + textTokens(string(raw))
	}
	return n, nil
}

func messageTokens(m *schema.Message) int {
	n := 4 + textTokens(m.Name) + textTokens(m.Content) + textTokens(m.ReasoningContent) + textTokens(m.ToolCallID)
	for _, call := range m.ToolCalls {
		n += 12 + textTokens(call.ID) + textTokens(call.Function.Name) + textTokens(call.Function.Arguments)
	}
	for _, part := range m.UserInputMultiContent {
		if part.Image != nil {
			// Vision inputs are tokenized as images, not as base64 text.
			n += 4096
		}
		n += textTokens(part.Text)
	}
	return n
}

// Project only the outbound request. Leave Eino's state, checkpoints and tool
// call/result pairings intact. Drop settled conversation turns first, then
// replace older, successful capability payloads with their actual receipts.
func fitMessages(in []*schema.Message, definitions, output, limit int) ([]*schema.Message, error) {
	cost := make([]int, len(in))
	total := definitions
	lastSettled := -1
	for i, msg := range in {
		if msg == nil {
			continue
		}
		if msg.Role == schema.Assistant && msg.ResponseMeta != nil && msg.ResponseMeta.Usage != nil {
			total = max(total, msg.ResponseMeta.Usage.PromptTokens)
		}
		cost[i] = messageTokens(msg)
		total += cost[i]
		if msg.Role == schema.User && i > 0 && in[i-1] != nil &&
			in[i-1].Role == schema.Assistant && len(in[i-1].ToolCalls) == 0 {
			lastSettled = i - 1
		}
	}
	available := limit - output
	if total <= available {
		return in, nil
	}
	out := slices.Clone(in)
	for i, msg := range in {
		if i > lastSettled {
			break
		}
		if msg != nil && msg.Role != schema.System {
			out[i] = nil
			total -= cost[i]
		}
		if total <= available && msg != nil && msg.Role == schema.Assistant && len(msg.ToolCalls) == 0 &&
			in[i+1] != nil && in[i+1].Role == schema.User {
			break
		}
	}
	// A page can return arbitrary text, including a lookalike receipt. Only
	// the capability adapter owns this envelope. Keep opaque results intact
	// or fail explicitly if the remaining request still cannot fit.
	var external map[string]bool
	for i, msg := range out {
		if total <= available {
			break
		}
		if msg == nil {
			continue
		}
		if msg.Role == schema.Assistant {
			external = make(map[string]bool, len(msg.ToolCalls))
			for _, call := range msg.ToolCalls {
				external[call.ID] = externalResult(call.Function.Name)
			}
		}
		if msg.Role != schema.Tool || external[msg.ToolCallID] || externalResult(msg.ToolName) {
			continue
		}
		receipt, ok := tools.ContextReceipt(msg.Content)
		if !ok {
			continue
		}
		projected := *msg
		projected.Content = receipt
		if saved := cost[i] - messageTokens(&projected); saved > 0 {
			total -= saved
			out[i] = &projected
		}
	}
	if total > available {
		return nil, contracts.Invalid("maxTokens", "messages", strconv.Itoa(limit))
	}
	return slices.DeleteFunc(out, func(m *schema.Message) bool { return m == nil }), nil
}

func externalResult(tool string) bool {
	return strings.HasPrefix(tool, "webmcp_") || strings.HasPrefix(tool, "remote_")
}
