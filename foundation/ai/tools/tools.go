// Package tools adapts registered capabilities into Eino tools. The adapter is
// thin on purpose: every call goes through the capability gateway, so an agent
// gets exactly the same authorization, approval, idempotency, outbox and audit as
// a human clicking a button.
package tools

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"horizon/foundation/ai/usage"
	"horizon/foundation/kernel/capability/contracts"
	"horizon/foundation/kernel/capability/gateway"
	"horizon/foundation/system/governance"

	"github.com/cloudwego/eino/components/tool"
	"github.com/cloudwego/eino/compose"
	"github.com/cloudwego/eino/schema"
)

// maxResult bounds what one tool result may add to the model context.
const maxResult = 12000

// Adapter builds the tool set for one run.
type Adapter struct {
	Gateway *gateway.Gateway
	Task    gateway.TaskReference
	// RunRef gives a component its own causation and idempotency namespace.
	// A component run is not a workbench task and must never borrow its ID.
	RunRef  string
	TraceID string
	Depth   int
	Observe func(capability, status string)
	Allow   func(contracts.Definition) bool
	// CheckInput applies a server-computed continuation dependency before dispatch.
	CheckInput func(contracts.Definition, contracts.Input) bool
	Refs       []string
}

// Tools returns the capabilities the caller may use.
func (a *Adapter) Tools(ctx context.Context) ([]tool.BaseTool, error) {
	ctx = gateway.WithTaskReference(ctx, a.Task)
	load := a.Gateway.AgentDefinitions
	if a.Refs != nil {
		load = func(ctx context.Context) ([]contracts.Definition, error) {
			return a.Gateway.AgentDefinitionsFor(ctx, a.Refs)
		}
	}
	definitions, err := load(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]tool.BaseTool, 0, len(definitions))
	for _, definition := range definitions {
		if a.Allow != nil && !a.Allow(definition) {
			continue
		}
		out = append(out, &capabilityTool{definition: definition, adapter: a})
	}
	return out, nil
}

type capabilityTool struct {
	definition contracts.Definition
	adapter    *Adapter
}

// Definition provides the already-authorized local metadata for search.
func (t *capabilityTool) Definition() contracts.Definition { return t.definition }

func (t *capabilityTool) Info(context.Context) (*schema.ToolInfo, error) {
	document, err := t.definition.Input.ModelInput().Document()
	if err != nil {
		return nil, err
	}
	description := t.definition.Description
	if t.definition.Choice.Key != "" {
		description += " This result can be used for clarification. If multiple candidates match, use the invocationId to request a selection."
	}
	if len(t.definition.SecureInputFields) > 0 {
		description += " Supply the non-secret configuration to open a secure form in this conversation. The user enters credentials in that form."
	} else if t.definition.Input.HasConfidentialFields() || t.definition.Output.HasConfidentialFields() {
		description += " Complete any confidential exchange in the secure application form. Never ask for credentials or verification codes in chat."
	}
	return &schema.ToolInfo{
		Name:        t.definition.ToolName(),
		Desc:        description,
		ParamsOneOf: schema.NewParamsOneOfByJSONSchema(document),
	}, nil
}

// InvokableRun returns business failures as data so the model can explain them
// instead of aborting the whole turn.
func (t *capabilityTool) InvokableRun(ctx context.Context, argumentsInJSON string, _ ...tool.Option) (string, error) {
	observe := func(status string) {
		if t.adapter.Observe != nil {
			t.adapter.Observe(t.definition.Name, status)
		}
	}
	input := contracts.Input{}
	if argumentsInJSON != "" {
		if err := json.Unmarshal([]byte(argumentsInJSON), &input); err != nil {
			return envelope{OK: false, Status: "failed", ErrorCode: "invalid", Issue: &contracts.ValidationIssue{Reason: "type", Field: "input", Constraint: "JSON object"}}.String(), nil
		}
	}
	if t.adapter.CheckInput != nil && !t.adapter.CheckInput(t.definition, input) {
		observe("failed")
		return envelope{OK: false, Status: "failed", ErrorCode: "context_changed"}.String(), nil
	}
	ref := t.adapter.RunRef
	if ref == "" {
		ref = fmt.Sprintf("run:%d", t.adapter.Task.RunID)
	}
	key := ""
	if t.definition.Idempotency.Required {
		key = ref + ":" + t.definition.Name + ":" + contracts.Digest(input)
	}
	observe("running")
	if t.adapter.Task.RunID > 0 {
		ctx = gateway.WithTaskReference(ctx, t.adapter.Task)
	}
	receiptCtx := usage.CapabilityContext(ctx)
	started := time.Now()
	result, err := t.adapter.Gateway.Invoke(usage.WithoutExchangeRecording(ctx), gateway.Request{
		Name: t.definition.Name, Version: t.definition.Version, Input: input,
		IdempotencyKey: key, Origin: contracts.OriginAgent,
		CorrelationID: t.adapter.TraceID,
		CausationID:   ref,
		TriggerDepth:  t.adapter.Depth,
	})
	duration := time.Since(started)
	var out envelope
	if err != nil {
		out = envelope{Status: "failed", ErrorCode: governance.Code(err), Issue: governance.PublicIssue(err)}
	} else {
		out = envelope{
			OK: result.Status == contracts.StatusSucceeded, Status: string(result.Status),
			InvocationID: result.InvocationID, Data: result.Data, EventIDs: result.EventIDs,
			ErrorCode: result.ErrorCode, Issue: result.Issue, ApprovalID: result.ApprovalID,
			Replayed: result.Replayed, TraceID: result.TraceID,
		}
		if result.Status == contracts.StatusAwaitingApproval {
			out.ErrorCode = "approval_required"
			if len(t.definition.SecureInputFields) > 0 {
				out.ErrorCode = "secure_input_pending"
			}
		}
	}
	observe(out.Status)
	reply := out.String()
	// The model has a separate context limit. Preserve the authorized Gateway
	// result for the owner, including when the model only received a receipt.
	if t.definition.TransientResult || t.definition.Output.HasConfidentialFields() {
		out.Data = nil
	}
	projected, _ := json.Marshal(t.definition.Redact(input))
	output, _ := json.Marshal(out)
	usage.RecordCapability(receiptCtx, usage.CapabilityCall{
		Capability: t.definition.Name, Version: t.definition.Version, ToolCallID: compose.GetToolCallID(ctx),
		Status: out.Status, DurationMs: duration.Milliseconds(), Input: string(projected), Output: string(output),
		InvocationID: out.InvocationID, ErrorCode: out.ErrorCode, ApprovalID: out.ApprovalID,
	})
	return reply, nil
}

type envelope struct {
	Issue        *contracts.ValidationIssue `json:"issue,omitempty"`
	OK           bool                       `json:"ok"`
	Status       string                     `json:"status"`
	InvocationID string                     `json:"invocationId,omitempty"`
	TraceID      string                     `json:"traceId,omitempty"`
	Replayed     bool                       `json:"replayed,omitempty"`
	Data         any                        `json:"data,omitempty"`
	EventIDs     []string                   `json:"eventIds,omitempty"`
	ErrorCode    string                     `json:"errorCode,omitempty"`
	ApprovalID   int64                      `json:"approvalId,omitempty"`
}

func (e envelope) String() string {
	raw, err := json.Marshal(e)
	if err != nil {
		return `{"ok":false,"status":"failed","errorCode":"internal"}`
	}
	if len(raw) > maxResult {
		// The call has already executed. Keep its receipt so a caller does not
		// repeat a committed write merely because the model cannot fit its data.
		trimmed, _ := json.Marshal(envelope{OK: false, Status: e.Status, InvocationID: e.InvocationID,
			TraceID: e.TraceID, Replayed: e.Replayed, ApprovalID: e.ApprovalID, ErrorCode: "result_too_large"})
		return string(trimmed)
	}
	return string(raw)
}
