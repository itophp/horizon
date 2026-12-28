package assistant

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"horizon/foundation/kernel/capability/contracts"
	"io"
	"net/http"
	"strings"
	"time"

	"horizon/foundation/ai/configuration"
	"horizon/foundation/ai/usage"
	genassistant "horizon/foundation/gen/assistant"
	"horizon/foundation/kernel/capability/gateway"
	"horizon/foundation/system/governance"
	"horizon/foundation/system/identity"
	"strconv"
)

// Service resolves the deployment model configuration from the workspace AI configuration and
// forwards a single assistant turn using the selected model protocol.
// The credential never leaves the server and the browser cannot override it.
type Service struct {
	*governance.Core
	HTTP *http.Client
}

func New(c *governance.Core) *Service {
	return &Service{Core: c, HTTP: &http.Client{Timeout: 100 * time.Second}}
}

// Instruction keeps the model inside the page-tool contract: it may request tools,
// but the page executes them under its own permission checks.
const defaultInstructions = "You are the embedded assistant of this administration workspace. " +
	"Answer in the user's language. Use the provided page tools when the answer depends on the current page, " +
	"route, counts or navigation; never invent business records, identifiers or credentials. " +
	"Available tools only read page state or navigate within already authorised pages; " +
	"explain what you cannot do instead of guessing."

func apiError(err *error) {
	if *err != nil {
		problem := &genassistant.IAMProblem{Code: governance.Code(*err)}
		if issue := governance.PublicIssue(*err); issue != nil {
			problem.Issue = &genassistant.ValidationIssue{Reason: issue.Reason}
			if issue.Field != "" {
				problem.Issue.Field = &issue.Field
			}
			if issue.Constraint != "" {
				problem.Issue.Constraint = &issue.Constraint
			}
		}
		*err = problem
	}
}

func (s *Service) authorize(ctx context.Context) (*identity.Principal, error) {
	p, err := identity.Current(ctx)
	if err != nil {
		return nil, governance.Problem("unauthenticated")
	}
	if !p.Can("assistant:use") {
		return nil, governance.Problem("forbidden")
	}
	return p, nil
}

func (s *Service) Status(ctx context.Context, _ *genassistant.StatusPayload) (res *genassistant.AssistantStatus, err error) {
	defer apiError(&err)
	p, err := s.authorize(ctx)
	if err != nil {
		return nil, err
	}
	raw, err := s.AISetting(ctx, p, "assistant.enabled")
	if err != nil {
		return nil, err
	}
	enabled, err := governance.Bool(raw)
	if err != nil {
		return nil, err
	}
	agent, _, err := configuration.ResolveAgent(ctx, s.Core, p.TenantID, configuration.BrowserSlot, "")
	if contracts.Code(err) == "ai_agent_unbound" {
		// Keep the workspace switch independent from an explicitly unbound scene.
		return &genassistant.AssistantStatus{Enabled: enabled, Configured: false}, nil
	}
	if err != nil {
		return nil, err
	}
	cfg, err := s.ResolveAgentModel(ctx, p, governance.ModelWorkspace, agent.ModelProfile)
	if err != nil {
		return nil, err
	}
	return &genassistant.AssistantStatus{Enabled: enabled, Configured: cfg.Configured(), AgentEnabled: cfg.Enabled, Model: cfg.DisplayName}, nil
}

func (s *Service) workspace(ctx context.Context, p *identity.Principal) (governance.AIModel, bool, error) {
	cfg, err := s.ResolveAIModel(ctx, p, governance.ModelWorkspace)
	if err != nil {
		return cfg, false, err
	}
	raw, err := s.AISetting(ctx, p, "assistant.enabled")
	if err != nil {
		return cfg, false, err
	}
	enabled, err := governance.Bool(raw)
	return cfg, enabled, err
}

// ProposeHome uses the launcher's model without chat history, tools or workspace execution.
func (s *Service) ProposeHome(ctx context.Context, task, data string) (string, error) {
	p, err := s.authorize(ctx)
	if err != nil {
		return "", governance.PublicError(err)
	}
	cfg, enabled, err := s.workspace(ctx, p)
	if err != nil {
		return "", governance.PublicError(err)
	}
	if !enabled {
		return "", contracts.Problem("unavailable")
	}
	reply, err := s.complete(ctx, cfg, configuration.Agent{}, &genassistant.ChatPayload{Messages: []*genassistant.AssistantMessage{
		{Role: "system", Content: task}, {Role: "user", Content: data},
	}})
	if err != nil {
		return "", governance.PublicError(err)
	}
	if len(reply.ToolCalls) != 0 {
		return "", contracts.Problem("unavailable")
	}
	return reply.Content, nil
}

// Response protocol payloads. Only the fields this gateway actually needs are
// modelled; unknown fields from the provider are ignored.
type responseTool struct {
	Type        string `json:"type"`
	Name        string `json:"name"`
	Description string `json:"description"`
	Parameters  any    `json:"parameters,omitempty"`
}

type responseRequest struct {
	Model        string           `json:"model"`
	Input        []map[string]any `json:"input"`
	Instructions string           `json:"instructions,omitempty"`
	Tools        []responseTool   `json:"tools,omitempty"`
	Stream       bool             `json:"stream"`
}

type responseContentPart struct {
	Type string `json:"type"`
	Text string `json:"text"`
}

type responseOutputItem struct {
	Type      string                `json:"type"`
	Content   []responseContentPart `json:"content"`
	CallID    string                `json:"call_id"`
	ID        string                `json:"id"`
	Name      string                `json:"name"`
	Arguments string                `json:"arguments"`
}

type responseEnvelope struct {
	Model      string               `json:"model"`
	Output     []responseOutputItem `json:"output"`
	OutputText string               `json:"output_text"`
	Error      *struct {
		Message string `json:"message"`
		Type    string `json:"type"`
		Code    string `json:"code"`
	} `json:"error"`
}

func (s *Service) input(messages []*genassistant.AssistantMessage, instructions string) ([]map[string]any, string) {
	out := []map[string]any{}
	for _, message := range messages {
		if message == nil {
			continue
		}
		switch message.Role {
		case "system":
			if text := strings.TrimSpace(message.Content); text != "" {
				instructions = text
			}
		case "tool":
			if message.ToolCallID == nil || *message.ToolCallID == "" {
				continue
			}
			out = append(out, map[string]any{"type": "function_call_output", "call_id": *message.ToolCallID, "output": message.Content})
		case "assistant":
			for _, call := range message.ToolCalls {
				if call == nil {
					continue
				}
				out = append(out, map[string]any{"type": "function_call", "call_id": call.ID, "name": call.Name, "arguments": call.Arguments})
			}
			if text := strings.TrimSpace(message.Content); text != "" {
				out = append(out, map[string]any{"role": "assistant", "content": text})
			}
		default:
			out = append(out, map[string]any{"role": "user", "content": message.Content})
		}
	}
	return out, instructions
}

func (s *Service) reply(body responseEnvelope) *genassistant.AssistantReply {
	text := strings.TrimSpace(body.OutputText)
	parts := []string{}
	calls := []*genassistant.AssistantToolCall{}
	for _, item := range body.Output {
		switch item.Type {
		case "message":
			for _, part := range item.Content {
				if part.Type == "output_text" && part.Text != "" {
					parts = append(parts, part.Text)
				}
			}
		case "function_call":
			id := item.CallID
			if id == "" {
				id = item.ID
			}
			calls = append(calls, &genassistant.AssistantToolCall{ID: id, Name: item.Name, Arguments: item.Arguments})
		}
	}
	if text == "" {
		text = strings.TrimSpace(strings.Join(parts, "\n"))
	}
	return &genassistant.AssistantReply{Content: text, ToolCalls: calls, Model: body.Model}
}

func (s *Service) Chat(ctx context.Context, payload *genassistant.ChatPayload) (res *genassistant.AssistantReply, err error) {
	defer apiError(&err)
	p, err := s.authorize(ctx)
	if err != nil {
		return nil, err
	}
	profile, _, err := configuration.ResolveAgent(ctx, s.Core, p.TenantID, configuration.ChatSlot, "")
	if err != nil {
		return nil, err
	}
	cfg, err := s.ResolveAgentModel(ctx, p, governance.ModelAssistant, profile.ModelProfile)
	if err != nil {
		return nil, err
	}
	return s.complete(ctx, cfg, profile, payload)
}

func (s *Service) complete(ctx context.Context, cfg governance.AIModel, profile configuration.Agent, payload *genassistant.ChatPayload) (*genassistant.AssistantReply, error) {
	if !cfg.Enabled || !cfg.Configured() {
		return nil, governance.Problem("unavailable")
	}
	attr := usage.Attribution{Origin: "assistant", Scene: configuration.ChatSlot, AgentSource: "direct"}
	if profile.ID != "" {
		attr.Agent, attr.Version, attr.AgentSource = profile.ID, strconv.Itoa(profile.Version), "binding"
	}
	ctx = usage.WithRecorder(usage.WithAttribution(ctx, attr), s.Q)
	if cfg.Protocol == governance.ChatCompletions {
		return chatCompletion(ctx, cfg, payload, profile.Instruction)
	}
	input, instructions := s.input(payload.Messages, defaultInstructions)
	if len(input) == 0 {
		return nil, contracts.Invalid("assistant_messages_required", "messages", "")
	}
	request := responseRequest{Model: cfg.Name, Input: input, Instructions: chatInstructions(instructions, profile.Instruction), Stream: false}
	for _, tool := range payload.Tools {
		if tool == nil || tool.Name == "" {
			continue
		}
		request.Tools = append(request.Tools, responseTool{Type: "function", Name: tool.Name, Description: tool.Description, Parameters: tool.Parameters})
	}
	raw, err := json.Marshal(request)
	if err != nil {
		return nil, contracts.Invalid("assistant_request_encoding", "tools", "")
	}
	return s.send(ctx, cfg, raw)
}

// send performs one Response protocol call. It is separate from Chat so the
// translation can be verified without a database or session.
func (s *Service) send(ctx context.Context, cfg governance.AIModel, raw []byte) (*genassistant.AssistantReply, error) {
	endpoint := strings.TrimSuffix(cfg.BaseURL, "/") + "/responses"
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(raw))
	if err != nil {
		return nil, governance.Problem("unavailable")
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Authorization", "Bearer "+cfg.Token)
	client := s.HTTP
	if client == nil {
		client = &http.Client{Timeout: 100 * time.Second}
	}
	response, err := usage.Instrument(client, cfg.ProviderID, cfg.Name, gateway.AIModelConfiguration(cfg.ProviderID, cfg.Profile, cfg.Protocol, cfg.Name, cfg.BaseURL), ctx).Do(req)
	if err != nil {
		if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
			return nil, governance.Problem("unavailable")
		}
		return nil, governance.Problem("unavailable")
	}
	defer response.Body.Close()
	// Upstream error bodies are never forwarded: they can echo the prompt or credential.
	body, err := io.ReadAll(io.LimitReader(response.Body, 4<<20))
	if err != nil {
		return nil, governance.Problem("unavailable")
	}
	if response.StatusCode < 200 || response.StatusCode > 299 {
		return nil, governance.Problem("unavailable")
	}
	var envelope responseEnvelope
	if err = json.Unmarshal(body, &envelope); err != nil {
		return nil, governance.Problem("unavailable")
	}
	if envelope.Error != nil {
		return nil, governance.Problem("unavailable")
	}
	reply := s.reply(envelope)
	if reply.Model == "" {
		reply.Model = cfg.Name
	}
	return reply, nil
}
