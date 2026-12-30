package transport

import (
	"context"
	"encoding/json"
	assistantservice "horizon/foundation/ai/assistant"
	"horizon/foundation/ai/harness"
	genassistant "horizon/foundation/gen/assistant"
	"horizon/foundation/kernel/capability/contracts"
	"horizon/foundation/kernel/capability/gateway"
	"horizon/foundation/system/governance"
)

// assistantAdapter exposes the in-page chat gateway, the capability driven agent
// and knowledge management through one generated service interface.
type assistantAdapter struct {
	*assistantservice.Service
	agent   *harness.Service
	gateway *gateway.Gateway
}

func newAssistant(service *assistantservice.Service, agent *harness.Service, dispatcher *gateway.Gateway) *assistantAdapter {
	return &assistantAdapter{Service: service, agent: agent, gateway: dispatcher}
}

func problem(err error) error {
	if err == nil {
		return nil
	}
	return &genassistant.IAMProblem{Code: aiErrorCode(err), Issue: (*genassistant.ValidationIssue)(issueProjection(governance.PublicIssue(err)))}
}

func (a *assistantAdapter) Agent(ctx context.Context, payload *genassistant.AgentPayload) (*genassistant.AssistantAgentReply, error) {
	if payload.SessionID != nil || payload.RunID != nil || payload.Tools != nil {
		value := func(p *string) string {
			if p != nil {
				return *p
			}
			return ""
		}
		in := harness.BrowserTurn{Question: payload.Question, SessionID: value(payload.SessionID), Token: value(payload.ResumeToken), CallID: value(payload.ToolCallID), Result: value(payload.ToolResult)}
		if payload.Page != nil {
			in.Page.ApplicationID = valueString(payload.Page.ApplicationID)
			in.Page.PageID = valueString(payload.Page.PageID)
			in.Page.MetadataVersion = valueString(payload.Page.MetadataVersion)
			in.Page.Route = valueString(payload.Page.Route)
			in.Page.Entity = valueString(payload.Page.Entity)
			if payload.Page.EntityID != nil {
				in.Page.EntityID = *payload.Page.EntityID
			}
			in.Page.Selection = payload.Page.Selection
		}
		if payload.RunID != nil {
			in.RunID = *payload.RunID
		}
		for _, t := range payload.Tools {
			if t == nil {
				return nil, problem(contracts.Invalid("type", "tools[]", "object"))
			}
			parameters, err := json.Marshal(t.Parameters)
			if err != nil {
				return nil, problem(contracts.Invalid("format", "tools[].parameters", "JSON"))
			}
			in.Tools = append(in.Tools, harness.BrowserTool{Name: t.Name, Description: t.Description, Parameters: parameters})
		}
		reply, err := a.agent.AskBrowser(ctx, in)
		if err != nil {
			return nil, problem(err)
		}
		out := &genassistant.AssistantAgentReply{Content: reply.Content, Tools: reply.Tools, ApprovalIds: reply.ApprovalIDs, Model: reply.Model, Mode: reply.Mode, RunID: &reply.RunID}
		if reply.Call != nil {
			out.ResumeToken = &reply.Token
			out.PageCall = &genassistant.AssistantToolCall{ID: reply.Call.ID, Name: reply.Call.Name, Arguments: reply.Call.Arguments}
		}
		return out, nil
	}
	reply, err := a.agent.Ask(ctx, payload.Question)
	if err != nil {
		return nil, problem(err)
	}
	return &genassistant.AssistantAgentReply{Content: reply.Content, Tools: reply.Tools, ApprovalIds: reply.ApprovalIDs, Model: reply.Model, Mode: reply.Mode}, nil
}

func (a *assistantAdapter) Workflow(ctx context.Context, payload *genassistant.WorkflowPayload) (*genassistant.AssistantAgentReply, error) {
	reply, err := a.agent.Answer(ctx, payload.Question)
	if err != nil {
		return nil, problem(err)
	}
	return &genassistant.AssistantAgentReply{Content: reply.Content, Tools: reply.Tools, Model: reply.Model, Mode: reply.Mode}, nil
}

func (a *assistantAdapter) Knowledge(ctx context.Context, _ *genassistant.KnowledgePayload) ([]*genassistant.KnowledgeDocument, error) {
	var rows []*genassistant.KnowledgeDocument
	err := a.invokeKnowledge(ctx, "knowledge.list", contracts.Input{}, "", &rows)
	return rows, err
}

func (a *assistantAdapter) Ingest(ctx context.Context, payload *genassistant.IngestPayload) (*genassistant.KnowledgeIngested, error) {
	// Clients predating Idempotency-Key submit a distinct request each time.
	key, _ := ctx.Value(requestCorrelationKey{}).(string)
	if payload.IdempotencyKey != nil {
		key = *payload.IdempotencyKey
	}
	var created genassistant.KnowledgeIngested
	if err := a.invokeKnowledge(ctx, "knowledge.create", contracts.Input{"title": payload.Title, "content": payload.Content}, key, &created); err != nil {
		return nil, err
	}
	return &created, nil
}

func (a *assistantAdapter) invokeKnowledge(ctx context.Context, name string, input contracts.Input, key string, dst any) error {
	correlation, _ := ctx.Value(requestCorrelationKey{}).(string)
	result, err := a.gateway.Invoke(ctx, gateway.Request{
		Name: name, Version: "1.0.0", Input: input, Origin: contracts.OriginHumanUI,
		IdempotencyKey: key, CorrelationID: correlation,
	})
	if err != nil {
		return problem(err)
	}
	if result.Status == contracts.StatusFailed || result.Status == contracts.StatusCancelled {
		return problem(result.Problem())
	}
	if result.Status != contracts.StatusSucceeded {
		return problem(contracts.Problem("unavailable"))
	}
	// Replay returns the same JSON projection as a fresh typed result.
	raw, err := json.Marshal(result.Data)
	if err != nil {
		return problem(err)
	}
	if err := json.Unmarshal(raw, dst); err != nil {
		return problem(err)
	}
	return nil
}
