package orchestration

import (
	"context"
	"horizon/foundation/kernel/capability/contracts"
	"horizon/foundation/kernel/capability/registry"
	runtime "horizon/foundation/kernel/workflow"
)

type Module struct{ Engine *runtime.Engine }

func (m *Module) Entries() []registry.Entry {
	object := func() *contracts.Schema { return &contracts.Schema{Type: "object", AdditionalProperties: true} }
	id := contracts.Object(map[string]*contracts.Schema{"runId": {Type: "integer", Minimum: ptr(1)}}, "runId")
	definition := func(name, permission string, read bool, input *contracts.Schema) contracts.Definition {
		d := contracts.Definition{Layer: contracts.LayerOrchestration, Kind: contracts.KindService, Name: "orchestration.workflow." + name, Version: "1.0.0", Title: "Workflow " + name, Description: "Execute a versioned workflow operation for the current account.", Domain: "orchestration", Entity: "orchestration_checkpoint", Permission: permission, Risk: contracts.RiskLow, Approval: contracts.ApprovalAuto, ReadOnly: read, Executor: "go:orchestration." + name, Input: input, Output: object(), Loggable: []string{"flow", "version", "runId"}}
		d.Discovery.Keywords = []string{"工作流"}
		if !read {
			d.Risk = contracts.RiskHigh
			d.Approval = contracts.ApprovalConfirm
			d.Idempotency = contracts.Idempotency{Required: true, Scope: "tenant+operation+key"}
		}
		return d
	}
	list := definition("list", "orchestration:read", true, contracts.Object(nil))
	list.Discovery.Keywords = append(list.Discovery.Keywords, "运行记录", "运行历史")
	start := definition("run", "orchestration:run", false, contracts.Object(map[string]*contracts.Schema{"flow": {Type: "string"}, "version": {Type: "string"}, "input": object()}, "flow", "version", "input"))
	start.SuccessEvents = []string{"orchestration.workflow.accepted"}
	cancel := definition("cancel", "orchestration:cancel", false, id)
	cancel.SuccessEvents = []string{"orchestration.workflow.cancelled"}
	get := definition("get", "orchestration:read", true, id)
	get.Output.Properties = map[string]*contracts.Schema{
		"issue": contracts.ValidationIssueSchema(),
	}
	// Diagram is a pure read of the compiled Eino graph. It exposes structure
	// only, so it stays low risk and needs no approval.
	diagram := definition("diagram", "orchestration:read", true, contracts.Object(map[string]*contracts.Schema{"flow": {Type: "string"}, "version": {Type: "string"}}, "flow", "version"))
	diagram.Title = "Workflow diagram"
	diagram.Description = "Read the compiled node and dependency structure of a versioned workflow."
	return []registry.Entry{
		{Definition: start, Handler: contracts.Handler{ExecuteTx: m.Engine.StartTx, ActivationSources: m.Engine.ActivationSources}},
		{Definition: cancel, Handler: contracts.Handler{ExecuteTx: m.Engine.CancelTx}},
		{Definition: get, Handler: contracts.Handler{Execute: m.Engine.Query}},
		{Definition: diagram, Handler: contracts.Handler{Execute: m.Engine.Describe}},
		{Definition: list, Handler: contracts.Handler{Execute: func(ctx context.Context, in contracts.Input) (contracts.Output, error) {
			return contracts.Output{Data: map[string]any{"workflows": m.Engine.Definitions()}}, nil
		}}},
	}
}
func ptr(v float64) *float64 { return &v }
