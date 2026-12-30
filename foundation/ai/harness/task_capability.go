package harness

import (
	"context"
	"errors"
	"strconv"

	"github.com/jackc/pgx/v5"

	"horizon/foundation/kernel/capability/contracts"
	"horizon/foundation/kernel/capability/gateway"
	"horizon/foundation/kernel/capability/registry"
	"horizon/foundation/system/governance"
	"horizon/foundation/system/identity"
	"horizon/internal/repository/dbgen"
)

// TaskModule binds the declaration catalog and dispatcher once at startup.
// Task receipts never supply authority to a subsequent run.
type TaskModule struct {
	Service *Service
	Core    *governance.Core
	Catalog *registry.Registry
	Gateway *gateway.Gateway
}

const (
	taskVersion   = "1.0.0"
	taskTurn      = "ai_task_turn"
	taskWait      = "ai_task_wait"
	taskRequest   = "ai.task.request"
	taskChoose    = "ai.task.choose"
	taskRecord    = "ai.task.selection.record"
	taskCancel    = "ai.task.cancel"
	deviceSignOut = "device_sign_out"
	accessReview  = "access_review"
	clarification = "clarification"
)

func taskID() *contracts.Schema { return contracts.Int(1, 1<<53-1) }

func taskSchema() *contracts.Schema {
	choice := contracts.Object(map[string]*contracts.Schema{"id": taskID(), "label": contracts.Text(), "hint": contracts.Text()}, "id", "label")
	source := contracts.Object(map[string]*contracts.Schema{
		"kind": contracts.Text(), "status": contracts.Text(), "expiresAt": contracts.Text(),
		"approvalId": taskID(), "workflowRunId": taskID(), "invocationId": contracts.Text(), "capability": contracts.Text(),
		"decision": contracts.Text(), "errorCode": contracts.Text(), "ref": contracts.Str(36, 36),
		"revision": taskID(), "resourceRef": contracts.Text(), "proofId": contracts.Text(),
		"choices": {Type: "array", Items: choice}, "choiceId": taskID(),
		"canAct": {Type: "boolean"},
	}, "kind", "status", "canAct")
	return contracts.Object(map[string]*contracts.Schema{
		"rootRunId": taskID(), "runId": taskID(), "parentRunId": taskID(), "childRunId": taskID(),
		"revision": taskID(), "status": contracts.Text(), "runStatus": contracts.Text(),
		"createdAt": contracts.Text(), "sessionId": contracts.Text(), "errorCode": contracts.Text(),
		"canCancel": {Type: "boolean"}, "items": {Type: "array", Items: source},
	}, "rootRunId", "runId", "revision", "status", "runStatus", "createdAt", "canCancel", "items")
}

func (m *TaskModule) Entries() []registry.Entry {
	id, ref := taskID(), contracts.Str(36, 36)
	read := func(name, title, desc string, input, output *contracts.Schema, handler contracts.Executor) registry.Entry {
		return registry.Entry{Definition: contracts.Definition{
			Name: name, Version: taskVersion, Title: title, Description: desc, Domain: "ai", Entity: taskTurn, Authorization: contracts.AuthorizationAuthenticated,
			Entities: []string{taskTurn, taskWait}, Layer: contracts.LayerAtomic, Executor: "go:" + name,
			ReadOnly: true, TransientResult: true, Risk: contracts.RiskLow, Approval: contracts.ApprovalAuto,
			AllowedOrigins: []contracts.Origin{contracts.OriginHumanUI, contracts.OriginAgent},
			Tags:           []string{contracts.OrganizationScopedTag, contracts.TagAssistantRequired}, Input: input, Output: output,
		}, Handler: contracts.Handler{Execute: handler}}
	}
	list := read("ai.task.list", "List my pending and settled tasks",
		"List my AI handoffs and approvals in the current identity. Return to the signed-in workbench to act.",
		contracts.Object(map[string]*contracts.Schema{"beforeId": id, "limit": contracts.Int(1, 50)}),
		contracts.Object(map[string]*contracts.Schema{"items": {Type: "array", Items: taskSchema()}, "nextBeforeId": id}, "items"), m.list)
	list.Definition.Discovery = contracts.Discovery{Keywords: []string{"我的待办", "任务进度", "等待我处理", "人工交接"}}
	get := read("ai.task.get", "Get my task progress",
		"Read one task by runId. Only the interactive owner can view choices and handoff details.",
		contracts.Object(map[string]*contracts.Schema{"runId": id, "ref": ref}), taskSchema(), m.detail)
	get.Definition.Layer = contracts.LayerOrchestration
	get.Definition.Discovery = contracts.Discovery{Keywords: []string{"查看任务", "任务详情", "待办详情", "审批进度", "执行回执"}}
	write := func(name, title, desc, event string, origins []contracts.Origin, input *contracts.Schema, handler contracts.Handler) registry.Entry {
		return registry.Entry{Definition: contracts.Definition{
			Name: name, Version: taskVersion, Title: title, Description: desc, Domain: "ai", Entity: taskWait, Authorization: contracts.AuthorizationAuthenticated,
			Entities: []string{taskWait, taskTurn}, Layer: contracts.LayerAtomic, Executor: "go:" + name,
			Risk: contracts.RiskMedium, Approval: contracts.ApprovalAuto, Effect: contracts.EffectIrreversible,
			AllowedOrigins: origins, Tags: []string{contracts.TagSessionRequired, contracts.OrganizationScopedTag, contracts.TagAssistantRequired},
			Idempotency: contracts.Idempotency{Required: true, Scope: "tenant+account+key"},
			Input:       input, Output: contracts.Object(map[string]*contracts.Schema{
				"runId": id, "status": contracts.Text(), "revision": id, "expiresAt": contracts.Text(),
			}, "runId", "status", "revision"), SuccessEvents: []string{event},
		}, Handler: handler}
	}
	request := write(taskRequest, "Ask the task owner to act",
		"Pause for a user selection from an eligible search (sourceInvocationId), device sign-out (deviceId), or access review (reviewId). Use exactly one reference from an earlier result. Never include secrets or guesses. Stop dependent actions and direct the user to their signed-in workbench.",
		"ai.task.requested", []contracts.Origin{contracts.OriginAgent}, contracts.Object(map[string]*contracts.Schema{
			"kind":               {Type: "string", Enum: []string{clarification, deviceSignOut, accessReview}},
			"sourceInvocationId": contracts.Str(1, 128), "deviceId": ref, "reviewId": id,
		}, "kind"), contracts.Handler{ExecuteTx: m.request})
	request.Definition.Discovery = contracts.Discovery{Keywords: []string{"选择同名成员", "参数澄清", "人工交接", "退出设备", "访问复核", "本人办理", "请我选择", "确认邀请对象", "选择同名候选人", "需要本人确认"}}
	request.Definition.Tags = append(request.Definition.Tags, contracts.TagInteractionProtocol)
	chooseInput := contracts.Object(map[string]*contracts.Schema{"runId": id, "ref": ref, "revision": id, "choiceId": id}, "runId", "ref", "revision", "choiceId")
	choose := write(taskChoose, "Choose a task option", "Check the current candidates and submit one selection.",
		"ai.task.choice.submitted", []contracts.Origin{contracts.OriginHumanUI}, chooseInput, contracts.Handler{Execute: m.choose})
	choose.Definition.Layer = contracts.LayerOrchestration
	choose.Definition.Tags = append(choose.Definition.Tags, contracts.TagInteractionProtocol)
	record := write(taskRecord, "Record a verified choice", "Record one server-validated selection in its original task.",
		"ai.task.choice.recorded", []contracts.Origin{contracts.OriginCapability}, chooseInput, contracts.Handler{ExecuteTx: m.record})
	record.Definition.Authorization = ""
	record.Definition.Tags = append(record.Definition.Tags, "internal-only", "parent:"+taskChoose+"@"+taskVersion)
	cancel := write(taskCancel, "Cancel my remaining steps", "Stop the continuation and withdraw only undecided approvals. Completed operations are retained.",
		"ai.task.cancelled", []contracts.Origin{contracts.OriginHumanUI, contracts.OriginAgent}, contracts.Object(map[string]*contracts.Schema{"runId": id, "revision": id}, "runId", "revision"), contracts.Handler{ExecuteTx: m.cancel})
	cancel.Definition.Entity = taskTurn
	cancel.Definition.Entities = []string{taskTurn, taskWait}
	entries := []registry.Entry{list, get, request, choose, record, cancel}
	entries = append(entries, m.jobEntries()...)
	return append(entries, m.teamEntries()...)
}

func taskOwner(ctx context.Context) (*identity.Principal, error) {
	p, err := workbenchPrincipal(ctx)
	if err != nil {
		return nil, err
	}
	if p.SubjectID == "" || p.MachineCredentialID() != "" || p.AgentDelegationID() != "" {
		return nil, contracts.Problem("forbidden")
	}
	return p, nil
}

func interactiveTaskOwner(ctx context.Context) (*identity.Principal, error) {
	p, err := taskOwner(ctx)
	if err != nil {
		return nil, err
	}
	if p.TokenHash == "" {
		return nil, contracts.Problem("forbidden")
	}
	return p, nil
}

func taskHuman(ctx context.Context, p *identity.Principal) bool {
	inv, ok := gateway.CurrentInvocation(ctx)
	return ok && inv.Origin == contracts.OriginHumanUI && p.TokenHash != ""
}

func taskLock(p *identity.Principal, id int64) dbgen.AILockTaskParams {
	return dbgen.AILockTaskParams{TenantID: p.TenantID, AccountID: p.Account.ID, DepartmentID: p.Account.DepartmentID,
		SubjectID: p.SubjectID, BindingID: p.IdentityBindingID, OrganizationID: p.ActingOrganization.OrganizationID, Portal: p.ActingOrganization.Portal, RunID: id}
}

func taskError(err error) error {
	if errors.Is(err, pgx.ErrNoRows) {
		return contracts.Problem("not_found")
	}
	return err
}

func taskResult(runID, revision int64, status, event string) contracts.Output {
	return contracts.Output{Data: map[string]any{"runId": runID, "revision": revision, "status": status},
		Events: []contracts.Event{{Type: event, AggregateType: taskTurn, AggregateID: strconv.FormatInt(runID, 10)}}}
}
